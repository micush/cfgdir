package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cfgdir/internal/core"
	"cfgdir/internal/files"
	"cfgdir/internal/mcp"
	"cfgdir/internal/web"
)

// filesAuth: "pat" has full access (group users), "rita" read-only access (group viewers), "alice" is in the default login group, "bob" has a password and no group.
type filesAuth struct{ fakeAuth }

func (f *filesAuth) InGroup(user, group string) (bool, error) {
	switch group {
	case "users":
		return user == "pat", nil
	case "viewers":
		return user == "rita", nil
	case "cfgdir,cfgdir-users":
		return user == "alice", nil
	}
	return false, errors.New("wrong group " + group)
}

func (f *filesAuth) Authenticate(service, user, pass string) error {
	if pass == "pw" && (user == "pat" || user == "rita" || user == "alice" || user == "bob") {
		return nil
	}
	return errors.New("bad password")
}

type filesEnv struct {
	t    *testing.T
	ws   *web.WebServer
	site *httptest.Server
	adm  *httptest.Server
	root string
}

type filesClient struct {
	e      *filesEnv
	cookie string
	csrf   string
}

func newFilesEnv(t *testing.T, groups bool) *filesEnv {
	t.Helper()
	web.FailDelay = time.Millisecond
	dir := t.TempDir()
	dc := core.NewDaemonConfig()
	dc.Cluster.Enabled = false
	mg, err := NewMgmt(filepath.Join(dir, "cfgdir.conf"), filepath.Join(dir, "state"), dc)
	if err != nil {
		t.Fatal(err)
	}
	sup := core.NewSupervisor(context.Background(), core.NewDaemonConfig())
	st := NewStatusServer("", sup)
	st.mg = mg
	ws := web.NewWebServer(mg, st, &filesAuth{})
	mcp.NewMCPListeners(ws)
	pol := core.DefaultWeb()
	pol.MaxFailedLogins = 1000
	if groups {
		pol.Group, pol.ReadGroup = "users", "viewers"
	} else {
		pol.Group, pol.ReadGroup = "", "" // no group at all: nobody could sign in
	}
	ws.Policy.Store(&pol)
	e := &filesEnv{t: t, ws: ws, root: filepath.Join(dir, "data")}
	e.adm = httptest.NewServer(ws.Handler())
	e.site = e.adm // the management GUI is the only interface
	t.Cleanup(e.adm.Close)
	s := files.NewFdService(nil, mg.cl, mg.stateDir)
	s.CfgFn = func() core.FilesConfig {
		return core.FilesConfig{Folders: []core.FolderCfg{{ID: "docs", Path: e.root, Ignore: []string{"*.tmp", ".git/"}}}}
	}
	files.FdSvc = s
	t.Cleanup(s.Stop)
	s.Reconcile()
	os.MkdirAll(filepath.Join(e.root, "sub"), 0o755)
	os.WriteFile(filepath.Join(e.root, "a.txt"), []byte("alpha"), 0o644)
	os.WriteFile(filepath.Join(e.root, "sub", "b.txt"), []byte("beta"), 0o644)
	s.ScanAll()
	return e
}

func (c *filesClient) req(base, method, path string, body any, mods ...func(*http.Request)) (int, []byte, http.Header) {
	c.e.t.Helper()
	var rd io.Reader
	if raw, ok := body.([]byte); ok {
		rd = bytes.NewReader(raw)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, base+path, rd)
	if body != nil {
		if _, raw := body.([]byte); !raw {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	if method != "GET" && c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	for _, m := range mods {
		m(req)
	}
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b, res.Header
}

func (c *filesClient) login(user, pass string) int {
	c.e.t.Helper()
	code, b, h := c.req(c.e.site.URL, "POST", "/api/login", map[string]string{"username": user, "password": pass})
	c.cookie, c.csrf = "", ""
	if code == 200 {
		for _, ck := range (&http.Response{Header: h}).Cookies() {
			if ck.Name == web.SessionCookie {
				c.cookie = ck.Name + "=" + ck.Value
				if !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteStrictMode || ck.Path != "/" {
					c.e.t.Fatalf("cookie flags: %+v", ck)
				}
			}
		}
		var m map[string]any
		json.Unmarshal(b, &m)
		c.csrf, _ = m["csrf"].(string)
	}
	return code
}

func TestFilesReadOnlyAccount(t *testing.T) {
	e := newFilesEnv(t, true)
	c := &filesClient{e: e}
	if code := c.login("rita", "pw"); code != 200 {
		t.Fatalf("read-only member: %d", code)
	}
	if code, _, _ := c.req(e.site.URL, "GET", "/api/files/list?folder=docs", nil); code != 200 {
		t.Fatalf("a read-only user cannot browse: %d", code)
	}
	if code, _, _ := c.req(e.site.URL, "GET", "/api/files/zip?folder=docs", nil); code != 200 {
		t.Fatalf("a read-only user cannot download: %d", code)
	}
	for _, p := range []string{"/api/files/mkdir", "/api/files/delete", "/api/files/rename", "/api/files/upload?folder=docs&path=z"} {
		if code, _, _ := c.req(e.site.URL, "POST", p, map[string]string{"folder": "docs", "path": "z"}); code != 403 {
			t.Errorf("POST %s as read-only: %d", p, code)
		}
	}
	if _, err := os.Stat(filepath.Join(e.root, "z")); err == nil {
		t.Fatal("a read-only user wrote a file")
	}
}

// Upload from URL: the node fetches a web address into the folder; it will not go to itself or a link-local address.
func TestFilesFetchFromURL(t *testing.T) {
	e := newFilesEnv(t, true)
	up := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pub/report.txt":
			rw.Write([]byte("gamma"))
		case "/named":
			rw.Header().Set("Content-Disposition", `attachment; filename="given.bin"`)
			rw.Write([]byte("delta"))
		case "/jump":
			http.Redirect(rw, r, "/pub/report.txt", http.StatusFound)
		default:
			http.NotFound(rw, r)
		}
	}))
	defer up.Close()
	pat := &filesClient{e: e}
	if pat.login("pat", "pw") != 200 {
		t.Fatal("login")
	}
	fetch := func(in map[string]any) (int, string) {
		code, b, _ := pat.req(e.site.URL, "POST", "/api/files/fetch", in)
		if code == 200 { // the file comes in the background: wait for it
			var st struct{ Data struct{ ID string } }
			json.Unmarshal(b, &st)
			for i := 0; i < 200; i++ {
				_, sb, _ := pat.req(e.site.URL, "GET", "/api/files/fetch?id="+st.Data.ID, nil)
				if strings.Contains(string(sb), `"state":"done"`) {
					break
				}
				if strings.Contains(string(sb), `"state":"failed"`) {
					return 500, string(sb)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		return code, string(b)
	}
	in := func(u string) map[string]any { return map[string]any{"folder": "docs", "dir": "sub", "url": u} }
	// the node refuses its own address by default
	if code, body := fetch(in(up.URL + "/pub/report.txt")); code < 400 || !strings.Contains(body, "may fetch") {
		t.Fatalf("loopback was fetched: %d %s", code, body)
	}
	old := files.FdFetchBlocked
	files.FdFetchBlocked = func(netip.Addr) bool { return false }
	defer func() { files.FdFetchBlocked = old }()
	for u, want := range map[string]string{"/pub/report.txt": "sub/report.txt", "/named": "sub/given.bin", "/jump": "sub/report.txt"} {
		if code, body := fetch(in(up.URL + u)); code != 200 || !strings.Contains(body, want) {
			t.Fatalf("fetch %s: %d %s", u, code, body)
		}
	}
	if b, err := os.ReadFile(filepath.Join(e.root, "sub", "given.bin")); err != nil || string(b) != "delta" {
		t.Fatalf("file: %q %v", b, err)
	}
	if code, _ := fetch(in(up.URL + "/missing")); code != http.StatusBadGateway {
		t.Fatalf("a 404 upstream: %d", code)
	}
	for _, bad := range []string{"ftp://example.test/x", "file:///etc/passwd", "not a url", ""} {
		if code, _ := fetch(in(bad)); code != http.StatusBadRequest {
			t.Fatalf("%q: %d", bad, code)
		}
	}
	if code, _ := fetch(map[string]any{"folder": "docs", "dir": "sub", "url": up.URL + "/pub/report.txt", "name": "../x"}); code != http.StatusBadRequest {
		t.Fatalf("a name with a slash: %d", code)
	}
	rita := &filesClient{e: e}
	rita.login("rita", "pw")
	if code, _, _ := rita.req(e.site.URL, "POST", "/api/files/fetch", in(up.URL+"/pub/report.txt")); code != http.StatusForbidden {
		t.Fatalf("a read-only account fetched: %d", code)
	}
}

// A fetch says how far it is, and can be stopped; what was fetched until then is not kept.
func TestFilesFetchProgressAndCancel(t *testing.T) {
	e := newFilesEnv(t, true)
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Length", "10")
		rw.Write([]byte("01234"))
		rw.(http.Flusher).Flush()
		select {
		case <-release:
			rw.Write([]byte("56789"))
		case <-r.Context().Done():
		}
	}))
	defer up.Close()
	old := files.FdFetchBlocked
	files.FdFetchBlocked = func(netip.Addr) bool { return false }
	defer func() { files.FdFetchBlocked = old }()
	pat := &filesClient{e: e}
	if pat.login("pat", "pw") != 200 {
		t.Fatal("login")
	}
	start := func(name string) string {
		code, b, _ := pat.req(e.site.URL, "POST", "/api/files/fetch", map[string]any{"folder": "docs", "dir": "sub", "url": up.URL + "/x", "name": name})
		var m struct{ Data struct{ ID string } }
		json.Unmarshal(b, &m)
		if code != 200 || m.Data.ID == "" {
			t.Fatalf("start: %d %s", code, b)
		}
		return m.Data.ID
	}
	status := func(id string) (state string, received, total float64) {
		_, b, _ := pat.req(e.site.URL, "GET", "/api/files/fetch?id="+id, nil)
		var m struct {
			Data struct {
				State           string
				Received, Total float64
			}
		}
		json.Unmarshal(b, &m)
		return m.Data.State, m.Data.Received, m.Data.Total
	}
	wait := func(id string, want func(string, float64) bool) (string, float64) {
		for i := 0; i < 300; i++ {
			st, rc, _ := status(id)
			if want(st, rc) {
				return st, rc
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("timed out waiting")
		return "", 0
	}
	id := start("whole.bin")
	if _, rc := wait(id, func(s string, rc float64) bool { return rc == 5 }); rc != 5 {
		t.Fatalf("received %v", rc)
	}
	if st, rc, total := status(id); st != "running" || rc != 5 || total != 10 {
		t.Fatalf("midway: %s %v of %v", st, rc, total)
	}
	close(release)
	wait(id, func(s string, _ float64) bool { return s == "done" })
	if b, err := os.ReadFile(filepath.Join(e.root, "sub", "whole.bin")); err != nil || string(b) != "0123456789" {
		t.Fatalf("file: %q %v", b, err)
	}
	// cancel: nothing is kept
	release = make(chan struct{})
	id = start("cut.bin")
	wait(id, func(s string, rc float64) bool { return rc == 5 })
	if code, _, _ := pat.req(e.site.URL, "POST", "/api/files/fetch/cancel", map[string]string{"id": id}); code != 200 {
		t.Fatalf("cancel: %d", code)
	}
	if st, _ := wait(id, func(s string, _ float64) bool { return s != "running" }); st != "cancelled" {
		t.Fatalf("state after cancel: %s", st)
	}
	if _, err := os.Stat(filepath.Join(e.root, "sub", "cut.bin")); err == nil {
		t.Fatal("a cancelled fetch left a file")
	}
	// somebody else's fetch is not theirs to see
	rita := &filesClient{e: e}
	rita.login("rita", "pw")
	if code, _, _ := rita.req(e.site.URL, "GET", "/api/files/fetch?id="+id, nil); code != http.StatusNotFound {
		t.Fatalf("another user's fetch: %d", code)
	}
}

func TestFilesCopyMoveDuplicate(t *testing.T) {
	e := newFilesEnv(t, true)
	pat := &filesClient{e: e}
	if pat.login("pat", "pw") != 200 {
		t.Fatal("login")
	}
	cp := func(in map[string]any) (int, string) {
		code, b, _ := pat.req(e.site.URL, "POST", "/api/files/copy", in)
		return code, string(b)
	}
	read := func(p string) string { b, _ := os.ReadFile(filepath.Join(e.root, p)); return string(b) }
	// duplicate: a free name beside it, again and again
	if code, b := cp(map[string]any{"folder": "docs", "path": "a.txt", "tofolder": "docs", "to": "a.txt", "unique": true}); code != 200 || !strings.Contains(b, "a copy.txt") || read("a copy.txt") != "alpha" {
		t.Fatalf("duplicate: %d %s", code, b)
	}
	if code, b := cp(map[string]any{"folder": "docs", "path": "a.txt", "tofolder": "docs", "to": "a.txt", "unique": true}); code != 200 || !strings.Contains(b, "a copy 2.txt") {
		t.Fatalf("duplicate again: %d %s", code, b)
	}
	// copy a folder into another, and paste a file into a folder
	if code, b := cp(map[string]any{"folder": "docs", "path": "sub", "tofolder": "docs", "to": "other/sub"}); code != 409 {
		t.Fatalf("into a folder that is not there: %d %s", code, b)
	}
	os.MkdirAll(filepath.Join(e.root, "dest"), 0o755)
	if code, b := cp(map[string]any{"folder": "docs", "path": "sub", "tofolder": "docs", "to": "dest/sub", "unique": true}); code != 200 || read("dest/sub/b.txt") != "beta" || read("sub/b.txt") != "beta" {
		t.Fatalf("copy folder: %d %s", code, b)
	}
	// a taken name is refused unless a free one is asked for
	if code, _ := cp(map[string]any{"folder": "docs", "path": "a.txt", "tofolder": "docs", "to": "dest/sub/b.txt"}); code != 409 {
		t.Fatalf("taken: %d", code)
	}
	// move: the source is gone, the content is there
	if code, b := cp(map[string]any{"folder": "docs", "path": "a.txt", "tofolder": "docs", "to": "dest/a.txt", "move": true}); code != 200 || read("dest/a.txt") != "alpha" {
		t.Fatalf("move: %d %s", code, b)
	}
	if _, err := os.Stat(filepath.Join(e.root, "a.txt")); err == nil {
		t.Fatal("the moved file is still there")
	}
	// not into itself, and not to the same place
	if code, _ := cp(map[string]any{"folder": "docs", "path": "dest", "tofolder": "docs", "to": "dest/in/dest", "move": true}); code != 409 {
		t.Fatalf("into itself: %d", code)
	}
	if code, _ := cp(map[string]any{"folder": "docs", "path": "dest/a.txt", "tofolder": "docs", "to": "dest/a.txt", "move": true}); code != 409 {
		t.Fatalf("to the same place: %d", code)
	}
	// between synced folders
	other := t.TempDir()
	s := files.FdSvc
	s.CfgFn = func() core.FilesConfig {
		return core.FilesConfig{Folders: []core.FolderCfg{{ID: "docs", Path: e.root}, {ID: "more", Path: other}}}
	}
	s.Reconcile()
	if code, b := cp(map[string]any{"folder": "docs", "path": "dest/a.txt", "tofolder": "more", "to": "a.txt", "move": true}); code != 200 {
		t.Fatalf("across folders: %d %s", code, b)
	}
	if b, _ := os.ReadFile(filepath.Join(other, "a.txt")); string(b) != "alpha" {
		t.Fatalf("in the other folder: %q", b)
	}
	if _, err := os.Stat(filepath.Join(e.root, "dest", "a.txt")); err == nil {
		t.Fatal("not removed from the first folder")
	}
	// a person who may only look cannot
	rita := &filesClient{e: e}
	if rita.login("rita", "pw") != 200 {
		t.Fatal("login rita")
	}
	if code, _, _ := rita.req(e.site.URL, "POST", "/api/files/copy", map[string]any{"folder": "docs", "path": "sub", "tofolder": "docs", "to": "sub2"}); code != 403 {
		t.Fatalf("read-only copy: %d", code)
	}
}

func TestFilesEmptyTrash(t *testing.T) {
	e := newFilesEnv(t, true)
	f := files.FdSvc.Get("docs")
	if err := f.F.Delete("a.txt"); err != nil { // to the trash
		t.Fatal(err)
	}
	f.F.WriteFile("sub/b.txt", strings.NewReader("replaced")) // the old one goes to the trash too
	call := func(h http.HandlerFunc, method, target, body string) map[string]any {
		rw := httptest.NewRecorder()
		h(rw, httptest.NewRequest(method, target, strings.NewReader(body)))
		var out struct{ Data map[string]any }
		json.Unmarshal(rw.Body.Bytes(), &out)
		return out.Data
	}
	s := &core.Session{User: "root"}
	size := call(func(rw http.ResponseWriter, r *http.Request) { e.ws.HandleFilesTrash(rw, r, s) }, "GET", "/api/files/trash?folder=docs", "")
	if size["files"] != float64(2) || size["bytes"] != float64(9) { // alpha (5) + beta (4)
		t.Fatalf("size: %v", size)
	}
	got := call(func(rw http.ResponseWriter, r *http.Request) { e.ws.HandleFilesTrashEmpty(rw, r, s) }, "POST", "/api/files/trash/empty", `{"folder":"docs"}`)
	if got["files"] != float64(2) || got["bytes"] != float64(9) {
		t.Fatalf("emptied: %v", got)
	}
	if b, n := f.F.TrashSize(); b != 0 || n != 0 {
		t.Fatalf("still there: %d %d", b, n)
	}
	if b, err := os.ReadFile(filepath.Join(e.root, "sub", "b.txt")); err != nil || string(b) != "replaced" {
		t.Fatalf("the live file was touched: %q %v", b, err)
	}
	if again := call(func(rw http.ResponseWriter, r *http.Request) { e.ws.HandleFilesTrashEmpty(rw, r, s) }, "POST", "/api/files/trash/empty", `{"folder":"docs"}`); again["files"] != float64(0) {
		t.Fatalf("empty again: %v", again)
	}
}

// A copy asked for in the background answers at once, says how far it is, and ends with the content in place (and, for a move, the
// source gone).  Somebody else cannot see it.
func TestFilesCopyInTheBackgroundReportsProgress(t *testing.T) {
	e := newFilesEnv(t, true)
	pat := &filesClient{e: e}
	if pat.login("pat", "pw") != 200 {
		t.Fatal("login")
	}
	big := bytes.Repeat([]byte("0123456789abcdef"), 1<<16) // 1 MiB
	os.WriteFile(filepath.Join(e.root, "big.bin"), big, 0o644)
	wait := func(id string) map[string]any {
		var d map[string]any
		for i := 0; i < 100; i++ {
			code, b, _ := pat.req(e.site.URL, "GET", "/api/files/copy?id="+id, nil)
			if code != 200 {
				t.Fatalf("status: %d %s", code, b)
			}
			var r struct{ Data map[string]any }
			json.Unmarshal(b, &r)
			if d = r.Data; d["state"] != "running" {
				return d
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("the copy did not end")
		return nil
	}
	code, b, _ := pat.req(e.site.URL, "POST", "/api/files/copy", map[string]any{"folder": "docs", "path": "big.bin", "tofolder": "docs", "to": "big.bin", "unique": true, "async": true})
	var r struct {
		Data struct {
			ID, Path string
			Total    int64
		}
	}
	json.Unmarshal(b, &r)
	if code != 200 || r.Data.ID == "" || r.Data.Total != int64(len(big)) {
		t.Fatalf("start: %d %s", code, b)
	}
	if d := wait(r.Data.ID); d["state"] != "done" || int64(d["done"].(float64)) != int64(len(big)) {
		t.Fatalf("end: %v", d)
	}
	if got, _ := os.ReadFile(filepath.Join(e.root, r.Data.Path)); !bytes.Equal(got, big) {
		t.Fatal("the copy differs")
	}
	rita := &filesClient{e: e}
	rita.login("rita", "pw")
	if code, _, _ := rita.req(e.site.URL, "GET", "/api/files/copy?id="+r.Data.ID, nil); code != http.StatusNotFound {
		t.Fatalf("another user's copy: %d", code)
	}
	// a move that goes on in the background removes the source
	code, b, _ = pat.req(e.site.URL, "POST", "/api/files/copy", map[string]any{"folder": "docs", "path": "big.bin", "tofolder": "docs", "to": "moved.bin", "move": true, "async": true})
	json.Unmarshal(b, &r)
	if code != 200 || wait(r.Data.ID)["state"] != "done" {
		t.Fatalf("move: %d %s", code, b)
	}
	if _, err := os.Stat(filepath.Join(e.root, "big.bin")); err == nil {
		t.Fatal("the moved file is still there")
	}
}

// Cancelling a background copy stops it, keeps nothing of it, and leaves the source alone (also for a move).
func TestFilesCopyCanBeCancelled(t *testing.T) {
	e := newFilesEnv(t, true)
	pat := &filesClient{e: e}
	if pat.login("pat", "pw") != 200 {
		t.Fatal("login")
	}
	os.MkdirAll(filepath.Join(e.root, "tree"), 0o755)
	for i := 0; i < 400; i++ {
		os.WriteFile(filepath.Join(e.root, "tree", fmt.Sprintf("f%d", i)), bytes.Repeat([]byte("x"), 64<<10), 0o644)
	}
	code, b, _ := pat.req(e.site.URL, "POST", "/api/files/copy", map[string]any{"folder": "docs", "path": "tree", "tofolder": "docs", "to": "tree2", "async": true})
	var r struct{ Data struct{ ID string } }
	json.Unmarshal(b, &r)
	if code != 200 || r.Data.ID == "" {
		t.Fatalf("start: %d %s", code, b)
	}
	rita := &filesClient{e: e}
	rita.login("rita", "pw")
	if code, _, _ := rita.req(e.site.URL, "POST", "/api/files/copy/cancel", map[string]string{"id": r.Data.ID}); code != http.StatusNotFound && code != http.StatusForbidden {
		t.Fatalf("another user cancelling: %d", code)
	}
	pat.req(e.site.URL, "POST", "/api/files/copy/cancel", map[string]string{"id": r.Data.ID})
	var state string
	for i := 0; i < 200 && state != "cancelled" && state != "done"; i++ {
		_, b, _ := pat.req(e.site.URL, "GET", "/api/files/copy?id="+r.Data.ID, nil)
		var st struct{ Data struct{ State string } }
		json.Unmarshal(b, &st)
		if state = st.Data.State; state == "running" {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if state == "done" {
		t.Skip("the copy ended before the cancel arrived")
	}
	if state != "cancelled" {
		t.Fatalf("state: %q", state)
	}
	if n, _ := filepath.Glob(filepath.Join(e.root, "tree", "f*")); len(n) != 400 {
		t.Fatalf("the source lost files: %d left", len(n))
	}
	if _, err := os.Stat(filepath.Join(e.root, "tree2")); err == nil {
		t.Fatal("a cancelled copy left its folder")
	}
}

// The size of a folder is everything under it, all the way down; a path that is empty gives the whole synced folder.
func TestFilesSizeAddsUpEverythingUnderAFolder(t *testing.T) {
	e := newFilesEnv(t, true)
	pat := &filesClient{e: e}
	if pat.login("pat", "pw") != 200 {
		t.Fatal("login")
	}
	os.MkdirAll(filepath.Join(e.root, "top/mid/low"), 0o755)
	os.WriteFile(filepath.Join(e.root, "top/a.bin"), make([]byte, 1000), 0o644)
	os.WriteFile(filepath.Join(e.root, "top/mid/b.bin"), make([]byte, 20000), 0o644)
	os.WriteFile(filepath.Join(e.root, "top/mid/low/c.bin"), make([]byte, 300000), 0o644)
	os.WriteFile(filepath.Join(e.root, "other.bin"), make([]byte, 5), 0o644)
	pat.req(e.site.URL, "POST", "/api/files/mkdir", map[string]any{"folder": "docs", "path": "scan-trigger"})
	for i := 0; i < 50; i++ {
		_, b, _ := pat.req(e.site.URL, "GET", "/api/files/size?folder=docs&path=top", nil)
		var r struct {
			Data struct{ Files, Dirs, Bytes int64 }
		}
		json.Unmarshal(b, &r)
		if r.Data.Bytes == 321000 {
			if r.Data.Files != 3 || r.Data.Dirs != 2 {
				t.Fatalf("counts: %s", b)
			}
			_, b, _ = pat.req(e.site.URL, "GET", "/api/files/size?folder=docs&path=", nil)
			json.Unmarshal(b, &r)
			if r.Data.Bytes < 321005 {
				t.Fatalf("whole folder: %s", b)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the size never added up to 321000")
}

// A big upload that is cut off is taken up again where it ended: begin says how much is here, the rest is sent, finish puts it in place.
// Somebody else cannot use the upload, a piece that starts at the wrong place is refused with where to start, and finishing twice gives
// the same answer.
func TestFilesUploadResumesWhereItEnded(t *testing.T) {
	e := newFilesEnv(t, true)
	pat := &filesClient{e: e}
	if pat.login("pat", "pw") != 200 {
		t.Fatal("login")
	}
	data := make([]byte, 3<<20+12345)
	for i := range data {
		data[i] = byte(i * 7)
	}
	begin := func() (string, int64) {
		code, b, _ := pat.req(e.site.URL, "POST", "/api/files/upload/begin", map[string]any{"folder": "docs", "path": "up/big.bin", "size": len(data)})
		var r struct {
			Data struct {
				ID     string
				Offset int64
			}
		}
		json.Unmarshal(b, &r)
		if code != 200 || r.Data.ID == "" {
			t.Fatalf("begin: %d %s", code, b)
		}
		return r.Data.ID, r.Data.Offset
	}
	id, off := begin()
	if off != 0 {
		t.Fatalf("a new upload starts at %d", off)
	}
	chunk := func(id string, from, to int64) (int, map[string]any) {
		code, b, _ := pat.req(e.site.URL, "POST", fmt.Sprintf("/api/files/upload/chunk?id=%s&offset=%d", id, from), data[from:to])
		var r map[string]any
		json.Unmarshal(b, &r)
		return code, r
	}
	if code, r := chunk(id, 0, 1<<20); code != 200 || r["data"].(map[string]any)["offset"].(float64) != 1<<20 {
		t.Fatalf("first piece: %d %v", code, r)
	}
	// the connection drops; the browser asks again and the same upload is found, with what came
	id2, off := begin()
	if id2 != id || off != 1<<20 {
		t.Fatalf("not taken up again: %s at %d (was %s)", id2, off, id)
	}
	if code, r := chunk(id, 5, 100); code != http.StatusConflict || r["offset"].(float64) != 1<<20 {
		t.Fatalf("a piece at the wrong place: %d %v", code, r)
	}
	rita := &filesClient{e: e}
	rita.login("rita", "pw")
	if code, _, _ := rita.req(e.site.URL, "POST", "/api/files/upload/chunk?id="+id+"&offset=0", []byte("x")); code == 200 {
		t.Fatal("another user wrote to the upload")
	}
	if code, _ := chunk(id, 1<<20, int64(len(data))); code != 200 {
		t.Fatalf("the rest: %d", code)
	}
	for i := 0; i < 2; i++ { // the second asks again after a lost answer
		code, b, _ := pat.req(e.site.URL, "POST", "/api/files/upload/finish", map[string]any{"id": id})
		if code != 200 {
			t.Fatalf("finish %d: %d %s", i, code, b)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(e.root, "up/big.bin")); !bytes.Equal(got, data) {
		t.Fatal("the file differs")
	}
	if left, _ := filepath.Glob(filepath.Join(e.root, ".cfgdir/tmp/resume-*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
	// an upload that is not all here is not finished
	_, b, _ := pat.req(e.site.URL, "POST", "/api/files/upload/begin", map[string]any{"folder": "docs", "path": "short.bin", "size": 100})
	var r2 struct{ Data struct{ ID string } }
	json.Unmarshal(b, &r2)
	pat.req(e.site.URL, "POST", "/api/files/upload/chunk?id="+r2.Data.ID+"&offset=0", data[:40])
	if code, _, _ := pat.req(e.site.URL, "POST", "/api/files/upload/finish", map[string]any{"id": r2.Data.ID}); code != http.StatusConflict {
		t.Fatalf("finishing 40 of 100 bytes: %d", code)
	}
	if _, err := os.Stat(filepath.Join(e.root, "short.bin")); err == nil {
		t.Fatal("a part of a file was put in place")
	}
}
