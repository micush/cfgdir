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
		g.downloads.Add(1)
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
	// Back up now takes the text only, even when an archive is due
	set0, _ := st.LoadSettings()
	set0.ArchiveDays = 1
	st.SaveSettings(set0)
	for _, x := range st.Archives("gm1") { // make the newest look old
		os.Rename(root+"/gm1/archive/"+x.ID+archiveExt, root+"/gm1/archive/2020-01-01-000000"+archiveExt)
	}
	a.RunNow(context.Background(), []string{"gm1"})
	if g.downloads.Load() != 1 {
		t.Fatal("Back up now took an archive")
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
	raw := readFileT(t, root+"/gm1/archive/"+as[0].ID+archiveExt)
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
	g.archive = append(g.archive, "more"...)
	if err := a.ArchiveNow("gm1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(st.Archives("gm1")) == 2 })
	for _, x := range st.Archives("gm1") {
		if !IsSealedStream(readFileT(t, root+"/gm1/archive/"+x.ID+archiveExt)[:9]) {
			t.Fatalf("%s is plain", x.ID)
		}
	}
	// off: plain again
	if _, err := a.SetEncrypt(false); err != nil {
		t.Fatal(err)
	}
	for _, x := range st.Archives("gm1") {
		if IsSealedStream(readFileT(t, root+"/gm1/archive/"+x.ID+archiveExt)[:9]) {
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
