package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func nodeOn(root, state string) *Service {
	return NewService(Env{Root: func() string { return root }, Secret: func() []byte { return []byte("cluster-secret") }, StateDir: state,
		Self: func() string { return "n" }, Alive: func() []string { return nil }})
}

// dropKept takes the kept copy of the passphrase away, as for one set before it was kept.
func dropKept(t *testing.T, root string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, "_cfgdir", "pass.enc")); err != nil {
		t.Fatal(err)
	}
}

func TestNodeUnlocksItselfFromTheKeptCopy(t *testing.T) {
	root := t.TempDir()
	a, b := nodeOn(root, t.TempDir()), nodeOn(root, t.TempDir())
	for _, pass := range []string{"first", "second"} { // set, then changed: b follows both times
		old := ""
		if pass == "second" {
			old = "first"
		}
		if err := a.SetPassphrase(old, pass); err != nil {
			t.Fatal(err)
		}
		if ks, err := b.KeyState(); err != nil || !ks.Unlocked {
			t.Fatalf("%s: %+v %v", pass, ks, err)
		}
		if _, err := b.Store(); err != nil {
			t.Fatalf("%s: %v", pass, err)
		}
	}
	dropKept(t, root)
	if _, err := b.Store(); err != nil {
		t.Fatalf("the key it kept: %v", err)
	}
}

func TestPassphraseLifecycle(t *testing.T) {
	root := t.TempDir()
	a := nodeOn(root, t.TempDir())
	st, err := a.Store()
	if err != nil {
		t.Fatal(err)
	}
	cfg := []byte("hostname sw1\nenable secret 9 $9$X\n" + strings.Repeat("! pad\n", 20))
	st.Add("sw1", cfg, time.Unix(1700000000, 0))
	st.SaveCreds(map[string]Cred{"la": {Username: "u", Password: "pw"}})
	if ks, _ := a.KeyState(); ks.Mode != "cluster" || !ks.Unlocked {
		t.Fatalf("%+v", ks)
	}

	if err := a.SetPassphrase("", ""); err == nil {
		t.Fatal("a short passphrase was accepted")
	}
	if err := a.SetPassphrase("", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if ks, _ := a.KeyState(); ks.Mode != "passphrase" || !ks.Unlocked {
		t.Fatalf("%+v", ks)
	}
	// what is on disk now opens with the passphrase key only: the cluster secret alone no longer reads it
	vs, _ := st.Versions("sw1")
	raw, _ := os.ReadFile(filepath.Join(root, "sw1", vs[0].ID+".cfg"))
	cl, _ := NewSealer([]byte("cluster-secret"))
	if _, err := cl.Open(raw, "sw1/"+vs[0].ID); err == nil {
		t.Fatal("the cluster secret still opens a file sealed under the passphrase")
	}
	if c, _ := os.ReadFile(filepath.Join(root, "_cfgdir", "creds.enc")); func() bool { _, err := cl.Open(c, "creds"); return err == nil }() {
		t.Fatal("the logins are still under the cluster key")
	}
	st2, err := a.Store()
	if err != nil {
		t.Fatal(err)
	}
	if p, err := st2.Read("sw1", vs[0].ID); err != nil || string(p) != string(cfg) {
		t.Fatalf("read after set: %v", err)
	}
	if c, err := st2.LoadCreds(); err != nil || c["la"].Password != "pw" {
		t.Fatalf("creds after set: %v", err)
	}

	// another node, same folder, no passphrase given yet
	dropKept(t, root)
	b := nodeOn(root, t.TempDir())
	if _, err := b.Store(); !errors.Is(err, ErrLocked) {
		t.Fatalf("a node without the passphrase must be locked: %v", err)
	}
	if err := b.Unlock("wrong wrong wrong"); err == nil {
		t.Fatal("a wrong passphrase unlocked")
	}
	if err := b.Unlock("correct horse battery"); err != nil {
		t.Fatal(err)
	}
	stb, err := b.Store()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stb.Read("sw1", vs[0].ID); err != nil {
		t.Fatal(err)
	}
	// a new version written by the other node reads on the first
	if _, ch, err := stb.Add("sw1", append(cfg, "x\n"...), time.Unix(1700000100, 0)); err != nil || !ch {
		t.Fatal(err)
	}

	// change it: the old one is needed; the other node is locked again until given the new one
	if err := a.SetPassphrase("nope nope nope nope", "another long phrase"); err == nil {
		t.Fatal("the wrong current passphrase was accepted")
	}
	if err := a.SetPassphrase("correct horse battery", "another long phrase"); err != nil {
		t.Fatal(err)
	}
	dropKept(t, root)
	if _, err := b.Store(); !errors.Is(err, ErrLocked) {
		t.Fatalf("the other node must be locked after a change: %v", err)
	}
	if err := b.Unlock("correct horse battery"); err == nil {
		t.Fatal("the old passphrase still unlocks")
	}
	if err := b.Unlock("another long phrase"); err != nil {
		t.Fatal(err)
	}
	stb, _ = b.Store()
	vs, _ = stb.Versions("sw1")
	for _, v := range vs {
		if _, err := stb.Read("sw1", v.ID); err != nil {
			t.Fatalf("%s after the change: %v", v.ID, err)
		}
	}
}

func TestResealFinishesAfterInterruption(t *testing.T) {
	root := t.TempDir()
	// two versions an earlier release sealed (named by seconds and hash), one under the old key and one under the new
	_, nk, _ := newKeyFile("an interrupted phrase")
	cl := clusterKey([]byte("cluster-secret"))
	s2 := &Store{Root: root, S: NewSealerKeys(nk, cl)}
	var ids []string
	for i, text := range []string{strings.Repeat("line one\n", 10), strings.Repeat("line two\n", 10)} {
		id := fmt.Sprintf("%010d-%s", 1700000000+100*i, Hash([]byte(text)))
		key := cl
		if i == 1 {
			key = nk
		}
		sealed, _ := NewSealerKeys(key).Seal([]byte(text), "d/"+id)
		os.MkdirAll(filepath.Join(root, "d"), 0o755)
		writeAtomic(filepath.Join(root, "d", id+".cfg"), sealed)
		ids = append(ids, id)
	}
	for _, id := range ids {
		if _, err := s2.Read("d", id); err != nil {
			t.Fatalf("mixed state: %s: %v", id, err)
		}
	}
	if err := s2.Reseal(); err != nil {
		t.Fatal(err)
	}
	// plain text now, named by date and time
	vs, _ := s2.Versions("d")
	if len(vs) != 2 {
		t.Fatalf("%v", vs)
	}
	for i, v := range vs {
		raw, _ := os.ReadFile(filepath.Join(root, "d", v.ID+".cfg"))
		if legacyID(v.ID) || Hash(raw) != v.Hash || v.ID != IDOf(time.Unix(1700000000+int64(100*i), 0)) {
			t.Fatalf("%s %s is not plain and renamed", v.ID, v.Hash)
		}
	}
}

// A version that an earlier release sealed is written plain, under its date and time, by Unseal; it reads the same before and after.
func TestUnsealWritesPlainText(t *testing.T) {
	root := t.TempDir()
	cl := NewSealerKeys(clusterKey([]byte("cluster-secret")))
	st := &Store{Root: root, S: cl}
	text := []byte("hostname old\n")
	id := fmt.Sprintf("%010d-%s", 1700000000, Hash(text))
	sealed, _ := cl.Seal(text, "d/"+id)
	os.MkdirAll(filepath.Join(root, "d"), 0o755)
	writeAtomic(filepath.Join(root, "d", id+".cfg"), sealed)
	if p, err := st.Read("d", id); err != nil || string(p) != string(text) {
		t.Fatalf("sealed read: %v", err)
	}
	st.Unseal()
	nid := IDOf(time.Unix(1700000000, 0))
	if raw, _ := os.ReadFile(filepath.Join(root, "d", nid+".cfg")); string(raw) != string(text) {
		t.Fatalf("not plain under %s: %q", nid, raw)
	}
	if _, err := os.Stat(filepath.Join(root, "d", id+".cfg")); err == nil {
		t.Fatal("the old name is still there")
	}
	if vs, _ := st.Versions("d"); len(vs) != 1 || vs[0].ID != nid || vs[0].Hash != Hash(text) || vs[0].At != 1700000000 {
		t.Fatalf("%+v", vs)
	}
}

func TestEncryptAtRest(t *testing.T) {
	root, state := t.TempDir(), t.TempDir()
	a := nodeOn(root, state)
	if _, err := a.SetEncrypt(true); err == nil {
		t.Fatal("encryption was turned on without a passphrase")
	}
	st, _ := a.Store()
	cfg1 := []byte("hostname sw1\nenable secret 9 $9$X\n")
	cfg2 := []byte("hostname sw1\nenable secret 9 $9$Y\n")
	st.Add("sw1", cfg1, time.Unix(1700000000, 0))
	if err := a.SetPassphrase("", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	file := func(id string) []byte { b, _ := os.ReadFile(filepath.Join(root, "sw1", id+".cfg")); return b }

	n, err := a.SetEncrypt(true)
	if err != nil || n != 1 {
		t.Fatalf("on: %d %v", n, err)
	}
	st, _ = a.Store()
	if !st.Enc {
		t.Fatal("the store does not know encryption is on")
	}
	vs, _ := st.Versions("sw1")
	if len(vs) != 1 || !IsSealed(file(vs[0].ID)) || strings.Contains(string(file(vs[0].ID)), "hostname") {
		t.Fatalf("not sealed: %+v", vs)
	}
	if vs[0].Hash != Hash(cfg1) || vs[0].Bytes != int64(len(cfg1)) {
		t.Fatalf("hash or length of the text expected: %+v", vs[0])
	}
	if p, err := st.Read("sw1", vs[0].ID); err != nil || string(p) != string(cfg1) {
		t.Fatalf("read: %v", err)
	}
	if again, _ := a.SetEncrypt(true); again != 0 {
		t.Fatalf("a second run converted %d", again)
	}
	// a new version is sealed; the same text again is not stored twice
	if _, added, err := st.Add("sw1", cfg2, time.Unix(1700000100, 0)); err != nil || !added {
		t.Fatalf("add: %v %v", added, err)
	}
	if _, added, _ := st.Add("sw1", cfg2, time.Unix(1700000200, 0)); added {
		t.Fatal("the same configuration was stored twice")
	}
	vs, _ = st.Versions("sw1")
	for _, v := range vs {
		if !IsSealed(file(v.ID)) {
			t.Fatalf("%s is plain", v.ID)
		}
	}
	// the passphrase is still shown (and so can be changed), and the cluster secret alone does not open a file
	if ks, _ := a.KeyState(); !ks.Encrypt || ks.Passphrase != "correct horse battery" {
		t.Fatalf("%+v", ks)
	}
	cl, _ := NewSealer([]byte("cluster-secret"))
	if _, err := cl.Open(file(vs[0].ID), "sw1/"+vs[0].ID); err == nil {
		t.Fatal("the cluster secret opens a configuration")
	}
	// a node without the key cannot read; given the passphrase it can
	dropKept(t, root)
	b := nodeOn(root, t.TempDir())
	if _, err := b.Store(); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked node: %v", err)
	}
	if err := b.Unlock("correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if sb, err := b.Store(); err != nil {
		t.Fatal(err)
	} else if p, err := sb.Read("sw1", vs[0].ID); err != nil || len(p) == 0 {
		t.Fatalf("other node: %v", err)
	}

	// a new passphrase seals everything again, and it all still reads
	if err := a.SetPassphrase("correct horse battery", "another long passphrase"); err != nil {
		t.Fatal(err)
	}
	if ks, _ := a.KeyState(); ks.Passphrase != "another long passphrase" {
		t.Fatalf("the new passphrase is not shown: %q", ks.Passphrase)
	}
	st, _ = a.Store()
	for _, v := range vs {
		if p, err := st.Read("sw1", v.ID); err != nil || !strings.HasPrefix(string(p), "hostname sw1") {
			t.Fatalf("after the change: %v", err)
		}
	}

	// off: plain again, readable, hashes the same
	n, err = a.SetEncrypt(false)
	if err != nil || n != 2 {
		t.Fatalf("off: %d %v", n, err)
	}
	st, _ = a.Store()
	vs, _ = st.Versions("sw1")
	if st.Enc || len(vs) != 2 || IsSealed(file(vs[0].ID)) || IsSealed(file(vs[1].ID)) {
		t.Fatalf("not plain: %+v", vs)
	}
	if ks, _ := a.KeyState(); ks.Encrypt {
		t.Fatal("still marked on")
	}
}

func TestEncryptAtRestFinishesAfterInterruption(t *testing.T) {
	root := t.TempDir()
	a := nodeOn(root, t.TempDir())
	st, _ := a.Store()
	for i := 0; i < 3; i++ {
		st.Add("d", []byte(fmt.Sprintf("hostname d%d\n", i)), time.Unix(1700000000+int64(i)*100, 0))
	}
	a.SetPassphrase("", "correct horse battery")
	// the setting is on, one file is converted, the rest are not: all read
	st, _ = a.Store()
	set, _ := st.LoadSettings()
	set.EncryptConfigs = true
	st.SaveSettings(set)
	st.Enc = true
	vs, _ := st.Versions("d")
	raw, _ := os.ReadFile(filepath.Join(root, "d", vs[0].ID+".cfg"))
	out, _ := st.encode("d", vs[0].ID, raw)
	writeAtomic(filepath.Join(root, "d", vs[0].ID+".cfg"), out)
	for _, v := range vs {
		if p, err := st.Read("d", v.ID); err != nil || len(p) == 0 {
			t.Fatalf("half converted: %v", err)
		}
	}
	if n, err := a.SetEncrypt(true); err != nil || n != 2 {
		t.Fatalf("finish: %d %v", n, err)
	}
}
