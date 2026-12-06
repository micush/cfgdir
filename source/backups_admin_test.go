package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cfgdir/internal/backup"
	"cfgdir/internal/core"
	"cfgdir/internal/files"
)

// Monitor ▸ Backups: the management GUI answers the backups page's calls, with the default root folder to keep them in.
func TestBackupsOnAdminSite(t *testing.T) {
	e := newWebEnv(t)
	if r := e.login("alice", "pw"); r.code != 200 {
		t.Fatalf("login %d", r.code)
	}
	root := filepath.Join(t.TempDir(), "root")
	s := files.NewFdService(nil, e.mg.cl, e.mg.stateDir)
	s.CfgFn = func() core.FilesConfig {
		return core.FilesConfig{Folders: []core.FolderCfg{{ID: core.FdRootID, Path: root}}}
	}
	files.FdSvc = s
	t.Cleanup(s.Stop)
	s.Reconcile()
	svc := startBackup(e.mg, e.mg.stateDir)
	defer func() { svc.Stop(); backup.Svc = nil }()
	done := make(chan resp, 1)
	go func() {
		done <- e.do("GET", "/api/backups/overview", nil, func(r *http.Request) { r.Header.Set("Cookie", cookie) })
	}()
	select {
	case r := <-done:
		if r.code != 200 {
			t.Fatalf("overview: %d %s", r.code, r.raw)
		}
		if string(r.raw) == "" || !strings.Contains(string(r.raw), `"devices":[]`) {
			t.Fatalf("no devices must be an empty list, not null: %s", r.raw)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("overview did not answer")
	}
}

// The file browser shows and downloads what is in a backup, not the sealed file.
func TestBackupsReadableInFileBrowser(t *testing.T) {
	e := newWebEnv(t)
	if r := e.login("alice", "pw"); r.code != 200 {
		t.Fatalf("login %d", r.code)
	}
	root := filepath.Join(t.TempDir(), "root")
	s := files.NewFdService(nil, e.mg.cl, e.mg.stateDir)
	s.CfgFn = func() core.FilesConfig {
		return core.FilesConfig{Folders: []core.FolderCfg{{ID: core.FdRootID, Path: root}}}
	}
	files.FdSvc = s
	t.Cleanup(s.Stop)
	s.Reconcile()
	svc := startBackup(e.mg, e.mg.stateDir)
	defer func() { svc.Stop(); backup.Svc = nil }()
	st, err := svc.Store()
	if err != nil {
		t.Fatal(err)
	}
	const text = "hostname fw1\ninterface eth0\n"
	v, _, err := st.Add("fw1", []byte(text), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ url, want string }{
		{"/api/files/text?folder=%2F&path=configs%2Ffw1%2F" + v.ID + ".cfg", "hostname fw1"},
		{"/api/files/download?folder=%2F&path=configs%2Ffw1%2F" + v.ID + ".cfg", text},
	} {
		r := e.do("GET", c.url, nil, func(r *http.Request) { r.Header.Set("Cookie", cookie) })
		if r.code != 200 || !strings.Contains(string(r.raw), strings.TrimSpace(c.want)[:12]) {
			t.Fatalf("%s: %d %.200s", c.url, r.code, r.raw)
		}
	}
}

// Diff of configurations picked in the file browser, of two devices.
func TestBackupsDiffOfPicked(t *testing.T) {
	e := newWebEnv(t)
	if r := e.login("alice", "pw"); r.code != 200 {
		t.Fatalf("login %d", r.code)
	}
	root := filepath.Join(t.TempDir(), "root")
	s := files.NewFdService(nil, e.mg.cl, e.mg.stateDir)
	s.CfgFn = func() core.FilesConfig {
		return core.FilesConfig{Folders: []core.FolderCfg{{ID: core.FdRootID, Path: root}}}
	}
	files.FdSvc = s
	t.Cleanup(s.Stop)
	s.Reconcile()
	svc := startBackup(e.mg, e.mg.stateDir)
	defer func() { svc.Stop(); backup.Svc = nil }()
	st, err := svc.Store()
	if err != nil {
		t.Fatal(err)
	}
	a, _, _ := st.Add("fw1", []byte("hostname fw1\nntp a\n"), time.Now().Add(-time.Hour))
	b, _, _ := st.Add("sw1", []byte("hostname sw1\nntp a\n"), time.Now())
	body := `{"items":[{"device":"fw1","id":"` + a.ID + `"},{"device":"sw1","id":"` + b.ID + `"}],"noise":true,"context":3}`
	r := e.do("POST", "/api/backups/diffs", json.RawMessage(body), withAuth(e, true))
	if r.code != 200 || !strings.Contains(string(r.raw), `"added":1`) || !strings.Contains(string(r.raw), "hostname sw1") {
		t.Fatalf("%d %.300s", r.code, r.raw)
	}
}
