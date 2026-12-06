package backup

import (
	"context"
	"testing"
	"time"
)

// What indir sends is all the setup there is: the devices are listed, and their logins used for the backup.
func TestAcceptFromIndir(t *testing.T) {
	s, _ := testService(t, "n1", []string{"n1"})
	s.SetCollector(fake(map[string]string{"sw1.example": cfgA}))
	n, skipped, err := s.Accept([]Device{
		{Name: "sw1", Platform: "iosxe", Address: "sw1.example", Credential: "la"},
		{Name: "x", Platform: "unknown", Address: "1.1.1.1"},
		{Name: "_cfgdir", Platform: "eos", Address: "1.1.1.2"},
	}, map[string]Cred{"la": {Username: "admin", Password: "pw"}})
	if err != nil || n != 1 || len(skipped) != 2 {
		t.Fatalf("%d %v %v", n, skipped, err)
	}
	if ds := s.Devices(); len(ds) != 1 || ds[0].Name != "sw1" || ds[0].Source != "indir" {
		t.Fatalf("devices: %+v", ds)
	}
	st, _ := s.Store()
	if r := s.Run(context.Background(), st, s.Devices()[0]); !r.OK || !r.Changed {
		t.Fatalf("run with the pushed login: %+v", r)
	}
	// a second list replaces the first
	if _, _, err := s.Accept(nil, nil); err != nil || len(s.Devices()) != 0 {
		t.Fatalf("empty list: %v %v", s.Devices(), err)
	}
}

// The page can show the passphrase again: it is kept sealed, and one that was changed since is not shown.
func TestPassphraseIsShownAgain(t *testing.T) {
	root := t.TempDir()
	svc := NewService(Env{Root: func() string { return root }, Secret: func() []byte { return []byte("s3cret") }, StateDir: t.TempDir(),
		Self: func() string { return "n1" }, Alive: func() []string { return []string{"n1"} }})
	if err := svc.SetPassphrase("", "x"); err != nil {
		t.Fatal(err)
	}
	if st, err := svc.KeyState(); err != nil || st.Mode != "passphrase" || st.Passphrase != "x" {
		t.Fatalf("%+v %v", st, err)
	}
	if err := svc.SetPassphrase("x", "second one"); err != nil {
		t.Fatal(err)
	}
	if st, _ := svc.KeyState(); st.Passphrase != "second one" {
		t.Fatalf("%+v", st)
	}
}

// A version is named for its date and time, and two in the same second, or a clock that went back, still sort after the one before.
func TestVersionIsNamedByDateAndTime(t *testing.T) {
	st := &Store{Root: t.TempDir(), S: NewSealerKeys(clusterKey([]byte("s")))}
	at := time.Date(2026, 12, 5, 16, 38, 57, 0, time.Local)
	v1, _, _ := st.Add("d", []byte("a\n"), at)
	v2, _, _ := st.Add("d", []byte("b\n"), at)
	v3, _, _ := st.Add("d", []byte("c\n"), at.Add(-time.Hour))
	if v1.ID != "2026-12-05-163857" || v2.ID != "2026-12-05-163858" || v3.ID != "2026-12-05-163859" {
		t.Fatalf("%s %s %s", v1.ID, v2.ID, v3.ID)
	}
	vs, _ := st.Versions("d")
	if len(vs) != 3 || vs[0].Hash != Hash([]byte("a\n")) || vs[0].At != at.Unix() {
		t.Fatalf("%+v", vs)
	}
	if p, err := st.Read("d", v2.ID); err != nil || string(p) != "b\n" {
		t.Fatalf("%q %v", p, err)
	}
}

// Keep leaves the newest versions of a device and nothing else is touched.
func TestPruneKeepsTheNewest(t *testing.T) {
	st := &Store{Root: t.TempDir(), S: NewSealerKeys(clusterKey([]byte("s")))}
	base := time.Date(2026, 12, 1, 3, 0, 0, 0, time.Local)
	for i := 0; i < 5; i++ {
		st.Add("d", []byte{byte('a' + i), '\n'}, base.Add(time.Duration(i)*time.Hour))
	}
	st.Add("e", []byte("x\n"), base)
	if n := st.Prune("d", 0); n != 0 {
		t.Fatalf("keep 0 deleted %d", n)
	}
	if n := st.Prune("d", 2); n != 3 {
		t.Fatalf("deleted %d", n)
	}
	vs, _ := st.Versions("d")
	if len(vs) != 2 || vs[0].Hash != Hash([]byte("d\n")) || vs[1].Hash != Hash([]byte("e\n")) {
		t.Fatalf("%+v", vs)
	}
	if es, _ := st.Versions("e"); len(es) != 1 {
		t.Fatal("another device was touched")
	}
}
