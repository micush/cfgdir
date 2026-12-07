package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// a pretend grid master
type fakeGrid struct {
	srv       *httptest.Server
	archive   []byte
	completed atomic.Int32
	downloads atomic.Int32
}

func newFakeGrid(t *testing.T) *fakeGrid {
	g := &fakeGrid{}
	g.archive = append([]byte{0x1f, 0x8b, 8, 0}, bytes.Repeat([]byte("DB"), 3<<19)...) // a bit over 3 MiB
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if u, p, ok := r.BasicAuth(); !ok || u != "backup" || p != "pw" {
				http.Error(w, `{"Error":"AdmConProtoError: Authorization Required"}`, http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/wapi/v1.0/", auth(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"requested_version":"1.0","supported_versions":["1.0","2.9","2.12.1","2.10"]}`)
	}))
	mux.HandleFunc("/wapi/v2.12.1/fileop", auth(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("_function") {
		case "getgriddata":
			// the appliance names itself by an address the client cannot reach: only the path counts
			fmt.Fprint(w, `{"token":"TOK","url":"https://unreachable.internal/http_direct_file_io/req_1/database.bak"}`)
		case "downloadcomplete":
			var in struct{ Token string }
			json.NewDecoder(r.Body).Decode(&in)
			if in.Token == "TOK" {
				g.completed.Add(1)
			}
			fmt.Fprint(w, `{}`)
		}
	}))
	mux.HandleFunc("/http_direct_file_io/req_1/database.bak", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/force-download" {
			http.Error(w, "not a file request", http.StatusBadRequest)
			return
		}
		g.downloads.Add(1)
		w.Header().Set("Content-Encoding", "gzip") // must not be unpacked on the way
		w.Write(g.archive)
	}))
	mux.HandleFunc("/wapi/v2.12.1/", auth(func(w http.ResponseWriter, r *http.Request) {
		typ := strings.TrimPrefix(r.URL.Path, "/wapi/v2.12.1/")
		q := r.URL.Query()
		if q.Get("_paging") != "1" || q.Get("_return_as_object") != "1" {
			http.Error(w, "paging expected", http.StatusBadRequest)
			return
		}
		switch typ {
		case "grid":
			fmt.Fprint(w, `{"result":[{"_ref":"grid/b25lLmNsdXN0ZXIkMA:Infoblox","name":"Infoblox","service_status":"WORKING"}]}`)
		case "network":
			if q.Get("_page_id") == "" {
				fmt.Fprint(w, `{"next_page_id":"P2","result":[{"_ref":"network/b:10.2.0.0/16/default","network":"10.2.0.0/16","big":12345678901234567}]}`)
			} else {
				fmt.Fprint(w, `{"result":[{"_ref":"network/a:10.1.0.0/16/default","network":"10.1.0.0/16"}]}`)
			}
		case "record:a":
			fmt.Fprint(w, `{"result":[{"_ref":"record:a/x:www.example.com/default","name":"www.example.com","ipv4addr":"192.0.2.10"}]}`)
		case "record:srv":
			http.Error(w, `{"Error":"unknown object type"}`, http.StatusBadRequest)
		case "zone_auth":
			http.Error(w, `{"Error":"permission denied"}`, http.StatusForbidden)
		default:
			fmt.Fprint(w, `{"result":[]}`)
		}
	}))
	g.srv = httptest.NewTLSServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGrid) device() Device {
	h, p, _ := strings.Cut(strings.TrimPrefix(g.srv.URL, "https://"), ":")
	port, _ := strconv.Atoi(p)
	return Device{Name: "gm1", Platform: "infoblox", Address: h, Port: port, Credential: "ib"}
}

func (g *fakeGrid) collector() *Collector {
	c := NewCollector("")
	c.HTTP = func(bool) *http.Client { cl := *g.srv.Client(); return &cl }
	return c
}

func TestInfobloxExport(t *testing.T) {
	g := newFakeGrid(t)
	out, err := g.collector().Collect(context.Background(), g.device(), Cred{Username: "backup", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"WAPI v2.12.1", "### grid\n", `"name":"Infoblox"`, "### record:srv - not available (HTTP 400)", "### zone_auth - not available (HTTP 403)", `"ipv4addr":"192.0.2.10"`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in\n%s", want, s)
		}
	}
	// both pages, in order of _ref, and a large number written as it came
	a, b := strings.Index(s, "10.1.0.0/16"), strings.Index(s, "10.2.0.0/16")
	if a < 0 || b < 0 || a > b || !strings.Contains(s, "12345678901234567") {
		t.Fatalf("paging or order:\n%s", s)
	}
	// the same again gives the same text, so a version is not stored twice
	out2, _ := g.collector().Collect(context.Background(), g.device(), Cred{Username: "backup", Password: "pw"})
	if !bytes.Equal(out, out2) {
		t.Fatal("the export is not repeatable")
	}
	d := g.device()
	d.NoRecords = true
	if o, _ := g.collector().Collect(context.Background(), d, Cred{Username: "backup", Password: "pw"}); strings.Contains(string(o), "record:a") {
		t.Fatal("the records were left in")
	}
	if _, err := g.collector().Collect(context.Background(), g.device(), Cred{Username: "backup", Password: "wrong"}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("a wrong password: %v", err)
	}
	if _, err := g.collector().Collect(context.Background(), g.device(), Cred{Token: "x"}); err == nil {
		t.Fatal("a token only was accepted")
	}
}

func TestHighestVersion(t *testing.T) {
	if v := highestVersion([]string{"1.0", "2.9", "2.12.1", "2.10", "2.12"}); v != "2.12.1" {
		t.Fatal(v)
	}
}

func TestInfobloxArchiveStoredAndSealed(t *testing.T) {
	g := newFakeGrid(t)
	root, state := t.TempDir(), t.TempDir()
	a := nodeOn(root, state)
	a.SetCollector(g.collector())
	st, _ := a.Store()
	st.SaveCreds(map[string]Cred{"ib": {Username: "backup", Password: "pw"}})
	d := g.device()
	st.SaveSettings(Settings{Manual: []Device{d}})

	// the scheduled run takes a text version and, the device never having had one, an archive
	if sum, err := a.RunMine(context.Background()); err != nil {
		t.Fatalf("%s %v", sum, err)
	}
	as := st.Archives("gm1")
	if len(as) != 1 || g.completed.Load() != 1 {
		t.Fatalf("archives %+v, completed %d", as, g.completed.Load())
	}
	rc, err := st.OpenArchive("gm1", as[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if !bytes.Equal(got, g.archive) {
		t.Fatal("the archive is not what the grid sent")
	}
	// not due again at once: nothing more is downloaded
	a.RunMine(context.Background())
	if g.downloads.Load() != 1 {
		t.Fatalf("downloaded %d times", g.downloads.Load())
	}
	if !st.ArchiveDue("gm1", 7*24*time.Hour, time.Now().Add(8*24*time.Hour)) || st.ArchiveDue("gm1", 7*24*time.Hour, time.Now()) {
		t.Fatal("due-ness")
	}
	// Back up takes an archive too, due or not, in the background
	set0, _ := st.LoadSettings()
	set0.ArchiveDays = 1
	st.SaveSettings(set0)
	for _, x := range st.Archives("gm1") { // make the newest look old
		os.Rename(root+"/gm1/archive/"+x.ID+".tar.gz", root+"/gm1/archive/2020-01-01-000000"+".tar.gz")
	}
	a.RunNow(context.Background(), []string{"gm1"})
	for end := time.Now().Add(10 * time.Second); a.Archiving("gm1") && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if a.Archiving("gm1") || g.downloads.Load() != 2 {
		t.Fatalf("Back up took no archive: %d downloads", g.downloads.Load())
	}
	set0.ArchiveDays = 0
	st.SaveSettings(set0)
	as[0].ID = "2020-01-01-000000"

	// a passphrase and encryption at rest: the archive is sealed on disk, still read as it was, and the sealed file is not the archive
	if err := a.SetPassphrase("", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetEncrypt(true); err != nil {
		t.Fatal(err)
	}
	st, _ = a.Store()
	raw := readFileT(t, root+"/gm1/archive/"+as[0].ID+".tar.gz")
	if !IsSealedStream(raw) || bytes.Contains(raw, []byte("DBDBDBDB")) {
		t.Fatal("the archive is not sealed")
	}
	readArchive := func() []byte {
		rc, err := st.OpenArchive("gm1", as[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if !bytes.Equal(readArchive(), g.archive) {
		t.Fatal("sealed archive reads differently")
	}
	// a new passphrase seals it again, and it still reads
	if err := a.SetPassphrase("correct horse battery", "another long passphrase"); err != nil {
		t.Fatal(err)
	}
	st, _ = a.Store()
	if !bytes.Equal(readArchive(), g.archive) {
		t.Fatal("after the passphrase changed")
	}
	// a new archive while encryption is on is sealed too
	time.Sleep(1100 * time.Millisecond) // archives are named to the second
	g.archive = append(g.archive, "more"...)
	if err := a.ArchiveNow("gm1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return !a.Archiving("gm1") })
	if n := len(st.Archives("gm1")); n != 3 {
		t.Fatalf("%d archives", n)
	}
	for _, x := range st.Archives("gm1") {
		if !IsSealedStream(readFileT(t, root+"/gm1/archive/"+x.ID+".tar.gz")[:9]) {
			t.Fatalf("%s is plain", x.ID)
		}
	}
	// off: plain again
	if _, err := a.SetEncrypt(false); err != nil {
		t.Fatal(err)
	}
	for _, x := range st.Archives("gm1") {
		if IsSealedStream(readFileT(t, root+"/gm1/archive/"+x.ID+".tar.gz")[:9]) {
			t.Fatalf("%s is still sealed", x.ID)
		}
	}
	// kept: only the newest ArchiveKeep
	set, _ := st.LoadSettings()
	if set.archiveKeep() != 4 || set.archiveEvery() != 7*24*time.Hour {
		t.Fatalf("%+v", set)
	}
	if (Settings{ArchiveDays: -1}).archiveEvery() != 0 {
		t.Fatal("never")
	}
}

func TestInfobloxArchiveFailures(t *testing.T) {
	g := newFakeGrid(t)
	g.archive = []byte("<html>login</html>")
	a := nodeOn(t.TempDir(), t.TempDir())
	a.SetCollector(g.collector())
	st, _ := a.Store()
	st.SaveCreds(map[string]Cred{"ib": {Username: "backup", Password: "pw"}})
	st.SaveSettings(Settings{Manual: []Device{g.device()}})
	a.RunMine(context.Background())
	stt := st.GetStatus("gm1")
	if !stt.OK || stt.ArcErr == "" || len(st.Archives("gm1")) != 0 {
		t.Fatalf("a download that is not an archive was stored: %+v", stt)
	}
	if g.completed.Load() != 1 {
		t.Fatal("the appliance was not told the download was over")
	}
	h := a.DeviceHealth()
	if len(h) != 1 || !h[0].Bad || !strings.Contains(h[0].Err, "database archive") {
		t.Fatalf("%+v", h)
	}
	// a leftover temporary file is not an archive
	if len(st.Archives("gm1")) != 0 {
		t.Fatal("archives")
	}
}

func TestSealStream(t *testing.T) {
	s := NewSealerKeys([32]byte{1})
	other := NewSealerKeys([32]byte{2})
	for _, n := range []int{0, 1, streamChunk - 1, streamChunk, streamChunk + 1, 3*streamChunk + 5} {
		plain := make([]byte, n)
		rand.Read(plain)
		var buf bytes.Buffer
		if err := s.SealStream(&buf, bytes.NewReader(plain), "a/b"); err != nil {
			t.Fatal(err)
		}
		if !IsSealedStream(buf.Bytes()) {
			t.Fatal("magic")
		}
		r, err := s.OpenStream(bytes.NewReader(buf.Bytes()), "a/b")
		if err != nil {
			t.Fatalf("%d: %v", n, err)
		}
		got, err := io.ReadAll(r)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%d: %v", n, err)
		}
		if _, err := other.OpenStream(bytes.NewReader(buf.Bytes()), "a/b"); err == nil {
			t.Fatal("another key opened it")
		}
		if _, err := s.OpenStream(bytes.NewReader(buf.Bytes()), "a/c"); err == nil {
			t.Fatal("another name opened it")
		}
		// cut short at a chunk boundary or inside one: an error, never a short read that looks whole
		if n > streamChunk {
			for _, cut := range []int{buf.Len() - 1, buf.Len() - 20, 9 + 8 + 4 + streamChunk + 16} {
				r, err := s.OpenStream(bytes.NewReader(buf.Bytes()[:cut]), "a/b")
				if err == nil {
					if _, err = io.ReadAll(r); err == nil {
						t.Fatalf("a file cut at %d of %d read as whole", cut, buf.Len())
					}
				}
			}
		}
		// a flipped bit
		if n > 0 {
			bad := append([]byte{}, buf.Bytes()...)
			bad[len(bad)-3] ^= 1
			if r, err := s.OpenStream(bytes.NewReader(bad), "a/b"); err == nil {
				if _, err = io.ReadAll(r); err == nil {
					t.Fatal("a damaged file read")
				}
			}
		}
	}
}

func readFileT(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timed out")
}

// a pretend Technitium DNS Server
type fakeTech struct {
	srv        *httptest.Server
	backup     []byte
	logins     atomic.Int32
	logouts    atomic.Int32
	sawToken   atomic.Value
	failZone   string
	needDelete bool
}

func newFakeTech(t *testing.T) *fakeTech {
	g := &fakeTech{backup: append([]byte("PK\x03\x04"), bytes.Repeat([]byte("Z"), 2<<20)...)}
	mux := http.NewServeMux()
	j := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	guard := func(h func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.RawQuery != "" {
				j(w, map[string]any{"status": "error", "errorMessage": "this test server wants POST with the parameters in the body"})
				return
			}
			r.ParseForm()
			if tk := r.PostForm.Get("token"); tk != "API-TOKEN" && tk != "SESSION-TOKEN" {
				j(w, map[string]any{"status": "invalid-token", "errorMessage": "Invalid token or session expired."})
				return
			}
			g.sawToken.Store(r.PostForm.Get("token"))
			h(w, r)
		}
	}
	mux.HandleFunc("/api/user/login", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.PostForm.Get("user") != "admin" || r.PostForm.Get("pass") != "pw" {
			j(w, map[string]any{"status": "error", "errorMessage": "Invalid username or password for user: admin"})
			return
		}
		g.logins.Add(1)
		j(w, map[string]any{"status": "ok", "username": "admin", "token": "SESSION-TOKEN"})
	})
	mux.HandleFunc("/api/user/logout", guard(func(w http.ResponseWriter, r *http.Request) { g.logouts.Add(1); j(w, map[string]any{"status": "ok"}) }))
	mux.HandleFunc("/api/settings/get", guard(func(w http.ResponseWriter, r *http.Request) {
		j(w, map[string]any{"status": "ok", "response": map[string]any{"version": "14.3", "uptimestamp": "2026-12-01T00:00:00Z", "dnsServerDomain": "dns1.example.com",
			"tsigKeys": []any{map[string]any{"keyName": "k1", "sharedSecret": "TOPSECRET=="}}, "forwarders": []any{"9.9.9.9"}}})
	}))
	mux.HandleFunc("/api/zones/list", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.PostForm.Get("pageNumber") == "1" {
			j(w, map[string]any{"status": "ok", "response": map[string]any{"pageNumber": 1, "totalPages": 2, "zones": []any{
				map[string]any{"name": "example.com", "type": "Primary"}, map[string]any{"name": "b.test", "type": "Forwarder", "disabled": true}}}})
			return
		}
		j(w, map[string]any{"status": "ok", "response": map[string]any{"pageNumber": 2, "totalPages": 2, "zones": []any{map[string]any{"name": "a.test", "type": "Primary"}}}})
	}))
	mux.HandleFunc("/api/zones/export", guard(func(w http.ResponseWriter, r *http.Request) {
		z := r.PostForm.Get("zone")
		if z == g.failZone {
			j(w, map[string]any{"status": "error", "errorMessage": "zone cannot be exported"})
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintf(w, "$ORIGIN %s.\n@ 3600 IN SOA ns1 admin 1 900 300 604800 900\nwww 3600 IN A 192.0.2.7\n", z)
	}))
	mux.HandleFunc("/api/blocked/export", guard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "ads.example\n")
	}))
	mux.HandleFunc("/api/allowed/export", guard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "")
	}))
	mux.HandleFunc("/api/dhcp/scopes/list", guard(func(w http.ResponseWriter, r *http.Request) {
		j(w, map[string]any{"status": "ok", "response": map[string]any{"scopes": []any{map[string]any{"name": "Default", "enabled": true}}}})
	}))
	mux.HandleFunc("/api/dhcp/scopes/get", guard(func(w http.ResponseWriter, r *http.Request) {
		j(w, map[string]any{"status": "ok", "response": map[string]any{"name": r.PostForm.Get("name"), "startingAddress": "192.168.1.100"}})
	}))
	mux.HandleFunc("/api/apps/list", guard(func(w http.ResponseWriter, r *http.Request) {
		j(w, map[string]any{"status": "ok", "response": map[string]any{"apps": []any{map[string]any{"name": "Wild IP", "version": "1.0", "updateAvailable": true}}}})
	}))
	mux.HandleFunc("/api/settings/backup", guard(func(w http.ResponseWriter, r *http.Request) {
		if g.needDelete {
			j(w, map[string]any{"status": "error", "errorMessage": "Access was denied."})
			return
		}
		if r.PostForm.Get("zones") != "true" || r.PostForm.Get("logs") != "false" {
			j(w, map[string]any{"status": "error", "errorMessage": "unexpected flags"})
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Write(g.backup)
	}))
	g.srv = httptest.NewTLSServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeTech) device() Device {
	h, p, _ := strings.Cut(strings.TrimPrefix(g.srv.URL, "https://"), ":")
	port, _ := strconv.Atoi(p)
	return Device{Name: "dns1", Platform: "technitium", Address: h, Port: port, Credential: "tk"}
}

func (g *fakeTech) collector() *Collector {
	c := NewCollector("")
	c.HTTP = func(bool) *http.Client { cl := *g.srv.Client(); return &cl }
	return c
}

func TestTechnitiumExport(t *testing.T) {
	g := newFakeTech(t)
	ctx := context.Background()
	out, err := g.collector().Collect(ctx, g.device(), Cred{Token: "API-TOKEN"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"Technitium DNS Server 14.3", "### settings\n", `"dnsServerDomain": "dns1.example.com"`, "### zone a.test (Primary)\n$ORIGIN a.test.", "### zone b.test (Forwarder, disabled)", "### zone example.com (Primary)", "### blocked\nads.example", "### dhcp scope Default\n", `"startingAddress": "192.168.1.100"`, `{"name":"Wild IP","version":"1.0"}`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "uptimestamp") || strings.Contains(s, "updateAvailable") {
		t.Fatal("something that changes by itself is in the record")
	}
	if a, b := strings.Index(s, "### zone a.test"), strings.Index(s, "### zone b.test"); a < 0 || b < a { // sorted over both pages
		t.Fatal("zones are not in order")
	}
	if out2, _ := g.collector().Collect(ctx, g.device(), Cred{Token: "API-TOKEN"}); !bytes.Equal(out, out2) {
		t.Fatal("the record is not repeatable")
	}
	if g.logins.Load() != 0 {
		t.Fatal("a login was made with a token")
	}
	// a zone that cannot be exported is noted
	g.failZone = "example.com"
	if o, err := g.collector().Collect(ctx, g.device(), Cred{Token: "API-TOKEN"}); err != nil || !strings.Contains(string(o), "### zone example.com (Primary) - not available (the server answered an error: zone cannot be exported)") {
		t.Fatalf("%v\n%s", err, o)
	}
	// a user and a password: a session is opened for the run and closed again
	if _, err := g.collector().Collect(ctx, g.device(), Cred{Username: "admin", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	if g.logins.Load() != 1 || g.logouts.Load() != 1 || g.sawToken.Load() != "SESSION-TOKEN" {
		t.Fatalf("logins %d logouts %d token %v", g.logins.Load(), g.logouts.Load(), g.sawToken.Load())
	}
	if _, err := g.collector().Collect(ctx, g.device(), Cred{Username: "admin", Password: "bad"}); err == nil || !strings.Contains(err.Error(), "Invalid username") {
		t.Fatalf("a wrong password: %v", err)
	}
	if _, err := g.collector().Collect(ctx, g.device(), Cred{Token: "WRONG"}); err == nil || !strings.Contains(err.Error(), "invalid-token") {
		t.Fatalf("a wrong token: %v", err)
	}
	if _, err := g.collector().Collect(ctx, g.device(), Cred{}); err == nil {
		t.Fatal("no login was accepted")
	}
}

func TestTechnitiumArchive(t *testing.T) {
	g := newFakeTech(t)
	root, state := t.TempDir(), t.TempDir()
	a := nodeOn(root, state)
	a.SetCollector(g.collector())
	st, _ := a.Store()
	st.SaveCreds(map[string]Cred{"tk": {Token: "API-TOKEN"}})
	st.SaveSettings(Settings{Manual: []Device{g.device()}})
	if sum, err := a.RunMine(context.Background()); err != nil {
		t.Fatalf("%s %v", sum, err)
	}
	as := st.Archives("dns1")
	if len(as) != 1 || as[0].Ext != ".zip" {
		t.Fatalf("%+v", as)
	}
	rc, err := st.OpenArchive("dns1", as[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if !bytes.Equal(got, g.backup) {
		t.Fatal("not what the server sent")
	}
	// sealed with encryption on, and read as it was
	if err := a.SetPassphrase("", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetEncrypt(true); err != nil {
		t.Fatal(err)
	}
	st, _ = a.Store()
	if !IsSealedStream(readFileT(t, root+"/dns1/archive/"+as[0].ID+".zip")[:9]) {
		t.Fatal("not sealed")
	}
	rc, _ = st.OpenArchive("dns1", as[0].ID)
	if got, _ = io.ReadAll(rc); !bytes.Equal(got, g.backup) {
		t.Fatal("sealed differs")
	}
	rc.Close()
	// an account that may not take the backup: the error is the server's, nothing is stored, and the text backup stands
	g.needDelete = true
	st.PruneArchives("dns1", 1)
	os.Rename(root+"/dns1/archive/"+as[0].ID+".zip", root+"/dns1/archive/2020-01-01-000000.zip")
	a.RunMine(context.Background())
	stt := st.GetStatus("dns1")
	if !stt.OK || !strings.Contains(stt.ArcErr, "Access was denied") || len(st.Archives("dns1")) != 1 {
		t.Fatalf("%+v %d", stt, len(st.Archives("dns1")))
	}
	if g.logins.Load() != 0 {
		t.Fatal("a login with a token")
	}
}
