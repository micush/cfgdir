package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cfgdir/internal/backup"
	"cfgdir/internal/core"
)

func bcall(t *testing.T, h func(http.ResponseWriter, *http.Request, *core.Session), method, url, body string) (int, map[string]any, string) {
	t.Helper()
	var rd *bytes.Reader
	if body != "" {
		rd = bytes.NewReader([]byte(body))
	} else {
		rd = bytes.NewReader(nil)
	}
	rq := httptest.NewRequest(method, url, rd)
	rw := httptest.NewRecorder()
	h(rw, rq, &core.Session{User: "tester"})
	var m map[string]any
	json.Unmarshal(rw.Body.Bytes(), &m)
	return rw.Code, m, rw.Body.String()
}

func TestBackupAPI(t *testing.T) {
	root := t.TempDir()
	cfg := "hostname sw1\nenable secret 9 $9$TOPSECRET\ninterface Gi1/0/1\n description a\n!\nend\n"
	svc := backup.NewService(backup.Env{Root: func() string { return root }, Secret: func() []byte { return []byte("k") },
		Self: func() string { return "n1" }, Alive: func() []string { return []string{"n1"} }})
	coll := backup.NewCollector("")
	coll.SSH = func(ctx context.Context, tg backup.SSHTarget, cmd string) (string, string, error) {
		if tg.Pass != "pw" {
			return "", "Permission denied", errors.New("255")
		}
		return cfg, "", nil
	}
	svc.SetCollector(coll)
	backup.Svc = svc
	defer func() { backup.Svc = nil }()
	w := &WebServer{}

	// settings and a login: the secret never comes back
	code, _, _ := bcall(t, w.handleBackupSettingsSet, "POST", "/", `{"manual":[{"name":"sw 1","platform":"iosxe","address":"sw1.example","credential":"la"}]}`)
	if code != 200 {
		t.Fatalf("settings: %d", code)
	}
	if code, _, _ = bcall(t, w.handleBackupCred, "POST", "/", `{"name":"la","username":"admin","password":"pw"}`); code != 200 {
		t.Fatalf("cred: %d", code)
	}
	_, _, raw := bcall(t, w.handleBackupSettingsGet, "GET", "/", "")
	if strings.Contains(raw, `"pw"`) || !strings.Contains(raw, `"username":"admin"`) || !strings.Contains(raw, `"password":true`) {
		t.Fatalf("settings answer: %s", raw)
	}
	if code, _, _ = bcall(t, w.handleBackupSettingsSet, "POST", "/", `{"manual":[{"name":"x","platform":"nope","address":"a"}]}`); code != 400 {
		t.Fatalf("a platform with no collector must be refused: %d", code)
	}

	for _, bad := range []string{
		`{"manual":[{"name":"a","platform":"iosxe","address":"a"},{"name":"a","platform":"iosxe","address":"b"}]}`,
		`{"manual":[{"name":"_x","platform":"iosxe","address":"a"}]}`,
		`{"manual":[{"name":"p","platform":"iosxe","address":"a","port":70000}]}`,
	} {
		if code, _, _ = bcall(t, w.handleBackupSettingsSet, "POST", "/", bad); code != 400 {
			t.Fatalf("must be refused: %s: %d", bad, code)
		}
	}
	if code, _, _ = bcall(t, w.handleBackupSettingsSet, "POST", "/", `{"manual":[{"name":"sw 1","platform":"iosxe","address":"sw1.example","credential":"la"}]}`); code != 200 {
		t.Fatalf("settings again: %d", code)
	}

	// run, change, run
	code, m, raw := bcall(t, w.handleBackupRun, "POST", "/", `{"devices":["sw_1"]}`)
	if code != 200 || !strings.Contains(raw, `"changed":true`) {
		t.Fatalf("run: %d %s", code, raw)
	}
	cfg = strings.Replace(cfg, "description a", "description b", 1)
	bcall(t, w.handleBackupRun, "POST", "/", `{}`)
	_, m, raw = bcall(t, w.handleBackupVersions, "GET", "/?device=sw_1", "")
	vs := m["data"].(map[string]any)["versions"].([]any)
	if len(vs) != 2 {
		t.Fatalf("versions: %s", raw)
	}
	a, b := vs[0].(map[string]any)["id"].(string), vs[1].(map[string]any)["id"].(string)

	// the page's diff is unfiltered; the stored file is not readable
	code, m, raw = bcall(t, w.handleBackupDiff, "GET", "/?device=sw_1&a="+a+"&b="+b, "")
	d := m["data"].(map[string]any)
	if code != 200 || d["added"].(float64) != 1 || d["removed"].(float64) != 1 || !strings.Contains(raw, "description b") {
		t.Fatalf("diff: %s", raw)
	}
	_, _, raw = bcall(t, w.handleBackupChanges, "POST", "/", `{"device":"sw_1","ids":["`+a+`","`+b+`"]}`)
	if !strings.Contains(raw, `"from":"`+a+`"`) {
		t.Fatalf("changes: %s", raw)
	}
	if code, _, _ = bcall(t, w.handleBackupChanges, "POST", "/", `{"device":"sw_1","ids":["`+a+`"]}`); code != 400 {
		t.Fatalf("one version is not a comparison: %d", code)
	}
	// the download is the whole text, secrets included, and a bad id is refused (it is used in a path)
	rq := httptest.NewRequest("GET", "/?device=sw_1&id="+b, nil)
	rw := httptest.NewRecorder()
	w.handleBackupVersion(rw, rq, &core.Session{User: "tester"})
	if rw.Code != 200 || !strings.Contains(rw.Body.String(), "$9$TOPSECRET") || rw.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download: %d %s", rw.Code, rw.Body.String())
	}
	// view=1 is for reading: XML in one line is laid out; the download stays as stored
	st0, err := backup.Svc.Store()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st0.Add("fw_1", []byte("<config><a><b>1</b></a></config>"), time.Now()); err != nil {
		t.Fatal(err)
	}
	fwv, _ := st0.Versions("fw_1")
	for q, want := range map[string]string{"": "<config><a><b>1</b></a></config>", "&view=1": "<config>\n  <a>\n    <b>1</b>\n  </a>\n</config>"} {
		rec := httptest.NewRecorder()
		w.handleBackupVersion(rec, httptest.NewRequest("GET", "/?device=fw_1&id="+fwv[0].ID+q, nil), &core.Session{User: "tester"})
		if got := strings.TrimSpace(rec.Body.String()); got != want {
			t.Fatalf("view %q: %q", q, got)
		}
	}
	for _, bad := range []string{"../../etc/passwd", "x", a + "/../" + a} {
		if code, _, _ := bcall(t, w.handleBackupVersion, "GET", "/?device=sw_1&id="+bad, ""); code == 200 {
			t.Fatalf("id %q was accepted", bad)
		}
	}
	for _, bad := range []string{"../x", "a/b", ".."} {
		if code, _, _ := bcall(t, w.handleBackupVersions, "GET", "/?device="+bad, ""); code == 200 {
			t.Fatalf("device %q was accepted", bad)
		}
	}
	_, _, raw = bcall(t, w.handleBackupOverview, "GET", "/", "")
	if !strings.Contains(raw, `"versions":2`) {
		t.Fatalf("overview: %s", raw)
	}
}

func TestBackupPassphraseAPI(t *testing.T) {
	root := t.TempDir()
	mk := func() *backup.Service {
		return backup.NewService(backup.Env{Root: func() string { return root }, Secret: func() []byte { return []byte("k") }, StateDir: t.TempDir(),
			Self: func() string { return "n" }, Alive: func() []string { return nil }})
	}
	w := &WebServer{}
	backup.Svc = mk()
	defer func() { backup.Svc = nil }()
	if code, _, raw := bcall(t, w.handleBackupKey, "POST", "/", `{"action":"set","passphrase":""}`); code != 400 {
		t.Fatalf("empty: %d %s", code, raw)
	}
	if code, _, raw := bcall(t, w.handleBackupKey, "POST", "/", `{"action":"set","passphrase":"a long enough phrase"}`); code != 200 {
		t.Fatalf("set: %d %s", code, raw)
	}
	_, m, _ := bcall(t, w.handleBackupKeyGet, "GET", "/", "")
	if d := m["data"].(map[string]any); d["mode"] != "passphrase" || d["unlocked"] != true {
		t.Fatalf("%v", m)
	}
	// a second node of the same folder with no kept copy of the passphrase is locked: the page gets 423 and says so
	if err := os.Remove(filepath.Join(root, "_cfgdir", "pass.enc")); err != nil {
		t.Fatal(err)
	}
	backup.Svc = mk()
	code, m, _ := bcall(t, w.handleBackupOverview, "GET", "/", "")
	if code != 423 || m["locked"] != true {
		t.Fatalf("locked: %d %v", code, m)
	}
	if code, _, _ := bcall(t, w.handleBackupKey, "POST", "/", `{"action":"unlock","passphrase":"wrong wrong wrong"}`); code != 400 {
		t.Fatalf("wrong: %d", code)
	}
	if code, _, _ := bcall(t, w.handleBackupKey, "POST", "/", `{"action":"unlock","passphrase":"a long enough phrase"}`); code != 200 {
		t.Fatalf("unlock: %d", code)
	}
	if code, _, raw := bcall(t, w.handleBackupOverview, "GET", "/", ""); code != 200 {
		t.Fatalf("after unlock: %d %s", code, raw)
	}
}

func TestBackupParallelAPI(t *testing.T) {
	root := t.TempDir()
	backup.Svc = backup.NewService(backup.Env{Root: func() string { return root }, Secret: func() []byte { return []byte("k") }, StateDir: t.TempDir(),
		Self: func() string { return "n" }, Alive: func() []string { return nil }})
	defer func() { backup.Svc = nil }()
	w := &WebServer{}
	if code, _, _ := bcall(t, w.handleBackupSettingsSet, "POST", "/", `{"parallel":65}`); code != 400 {
		t.Fatalf("65: %d", code)
	}
	if code, _, _ := bcall(t, w.handleBackupSettingsSet, "POST", "/", `{"parallel":16}`); code != 200 {
		t.Fatal("16")
	}
	if set, _ := (&backup.Store{Root: root}).LoadSettings(); set.Workers() != 16 {
		t.Fatalf("%+v", set)
	}
}

func TestBackupEncryptAPI(t *testing.T) {
	root := t.TempDir()
	svc := backup.NewService(backup.Env{Root: func() string { return root }, Secret: func() []byte { return []byte("k") }, StateDir: t.TempDir(),
		Self: func() string { return "n" }, Alive: func() []string { return nil }})
	backup.Svc = svc
	defer func() { backup.Svc = nil }()
	w := &WebServer{}
	if code, _, _ := bcall(t, w.handleBackupEncrypt, "POST", "/", `{"on":true}`); code != 400 {
		t.Fatalf("without a passphrase: %d", code)
	}
	text := []byte("hostname sw1\nenable secret 9 $9$TOPSECRET\n")
	st, _ := svc.Store()
	v, _, err := st.Add("sw1", text, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if code, _, raw := bcall(t, w.handleBackupKey, "POST", "/", `{"action":"set","passphrase":"a long enough phrase"}`); code != 200 {
		t.Fatalf("set: %d %s", code, raw)
	}
	if code, m, raw := bcall(t, w.handleBackupEncrypt, "POST", "/", `{"on":true}`); code != 200 || m["data"].(map[string]any)["converted"] != float64(1) {
		t.Fatalf("on: %d %s", code, raw)
	}
	onDisk, _ := os.ReadFile(filepath.Join(root, "sw1", v.ID+".cfg"))
	if !backup.IsSealed(onDisk) || strings.Contains(string(onDisk), "TOPSECRET") {
		t.Fatal("not sealed on disk")
	}
	// a settings save from the page does not turn it off
	if code, _, _ := bcall(t, w.handleBackupSettingsSet, "POST", "/", `{"keep":5}`); code != 200 {
		t.Fatal("settings")
	}
	if set, _ := (&backup.Store{Root: root}).LoadSettings(); !set.EncryptConfigs {
		t.Fatal("a settings save turned encryption off")
	}
	// Open shows the text; the zip holds the text, not the sealed bytes
	if b, ok := backupPlain("/", "configs/sw1/"+v.ID+".cfg"); !ok || string(b) != string(text) {
		t.Fatalf("plain: %v %q", ok, b)
	}
	fh, _ := os.Open(filepath.Join(root, "sw1", v.ID+".cfg"))
	zr, ok := backupZipPlain("sw1/"+v.ID+".cfg", fh, int64(len(onDisk)))
	fh.Close()
	if zb, _ := io.ReadAll(zr); !ok || string(zb) != string(text) {
		t.Fatalf("zip: %v %q", ok, zb)
	}
	if code, _, _ := bcall(t, w.handleBackupEncrypt, "POST", "/", `{"on":false}`); code != 200 {
		t.Fatal("off")
	}
	if onDisk, _ = os.ReadFile(filepath.Join(root, "sw1", v.ID+".cfg")); string(onDisk) != string(text) {
		t.Fatal("not plain after turning it off")
	}
}

func TestBackupArchiveSealedDownloadAndZip(t *testing.T) {
	root := t.TempDir()
	svc := backup.NewService(backup.Env{Root: func() string { return root }, Secret: func() []byte { return []byte("k") }, StateDir: t.TempDir(),
		Self: func() string { return "n" }, Alive: func() []string { return nil }})
	backup.Svc = svc
	defer func() { backup.Svc = nil }()
	w := &WebServer{}
	if code, _, _ := bcall(t, w.handleBackupKey, "POST", "/", `{"action":"set","passphrase":"a long enough phrase"}`); code != 200 {
		t.Fatal("set")
	}
	if code, _, _ := bcall(t, w.handleBackupEncrypt, "POST", "/", `{"on":true}`); code != 200 {
		t.Fatal("on")
	}
	st, _ := svc.Store()
	data := append([]byte{0x1f, 0x8b}, make([]byte, 2<<20)...)
	a, _, err := st.AddArchive("gm1", bytes.NewReader(data), time.Unix(1700000000, 0), ".tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "gm1", "archive", a.ID+".tar.gz")
	if raw, _ := os.ReadFile(p); !backup.IsSealedStream(raw) {
		t.Fatal("not sealed")
	}
	rc, ok := backupArchive("configs/gm1/archive/" + a.ID + ".tar.gz")
	if !ok {
		t.Fatal("download")
	}
	if got, _ := io.ReadAll(rc); !bytes.Equal(got, data) {
		t.Fatal("download differs")
	}
	rc.Close()
	fh, _ := os.Open(p)
	defer fh.Close()
	fi, _ := fh.Stat()
	zr, ok := backupZipPlain("gm1/archive/"+a.ID+".tar.gz", fh, fi.Size())
	if got, _ := io.ReadAll(zr); !ok || !bytes.Equal(got, data) {
		t.Fatal("zip differs")
	}
	if _, ok := backupArchive("configs/gm1/archive/../x.tar.gz"); ok {
		t.Fatal("a path that is not an archive")
	}
	// the settings API limits
	if code, _, _ := bcall(t, w.handleBackupSettingsSet, "POST", "/", `{"archive_days":400}`); code != 400 {
		t.Fatal("400 days")
	}
	if code, _, _ := bcall(t, w.handleBackupSettingsSet, "POST", "/", `{"archive_days":-1,"archive_keep":2}`); code != 200 {
		t.Fatal("never")
	}
	if code, _, _ := bcall(t, w.handleBackupArchive, "POST", "/", `{"device":"nothere"}`); code != 400 {
		t.Fatal("unknown device")
	}
}
