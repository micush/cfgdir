package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testService(t *testing.T, self string, alive []string) (*Service, string) {
	root := t.TempDir()
	s := NewService(Env{Root: func() string { return root }, Secret: func() []byte { return []byte("s3cret") },
		Self: func() string { return self }, Alive: func() []string { return alive }})
	return s, root
}

func fake(out map[string]string) *Collector {
	c := NewCollector("")
	c.SSH = func(ctx context.Context, t SSHTarget, cmd string) (string, string, error) {
		if v, ok := out[t.Host]; ok {
			if strings.HasPrefix(v, "ERR:") {
				return "", "Permission denied", errors.New("exit 255")
			}
			return v, "", nil
		}
		return "", "no route", errors.New("exit 255")
	}
	return c
}

const cfgA = "Building configuration...\n! Last configuration change at 10:00\nhostname sw1\ninterface Gi1/0/1\n description uplink\n!\nend\n"

func TestRunStoresOnlyChanges(t *testing.T) {
	s, root := testService(t, "n1", []string{"n1"})
	out := map[string]string{"sw1.example": cfgA}
	s.SetCollector(fake(out))
	st, _ := s.Store()
	st.SaveCreds(map[string]Cred{"la": {Username: "admin", Password: "pw"}})
	d := Device{Name: "sw1", Platform: "iosxe", Address: "sw1.example", Credential: "la"}
	r := s.Run(context.Background(), st, d)
	if !r.OK || !r.Changed {
		t.Fatalf("first run: %+v", r)
	}
	if r = s.Run(context.Background(), st, d); !r.OK || r.Changed {
		t.Fatalf("same text must not make a version: %+v", r)
	}
	out["sw1.example"] = strings.Replace(cfgA, "uplink", "core uplink", 1)
	if r = s.Run(context.Background(), st, d); !r.Changed {
		t.Fatalf("a change must: %+v", r)
	}
	vs, _ := st.Versions("sw1")
	if len(vs) != 2 {
		t.Fatalf("versions %v", vs)
	}
	// the files on disk are the configuration itself, to be copied back to a device
	b, _ := os.ReadFile(filepath.Join(root, "sw1", vs[0].ID+".cfg"))
	if string(b) != cfgA {
		t.Fatal("not stored as plain text")
	}
	p, err := st.Read("sw1", vs[0].ID)
	if err != nil || string(p) != cfgA {
		t.Fatalf("read back: %v", err)
	}
	// raw is kept whole, the view hides the stamp
	if !strings.Contains(string(p), "Last configuration change") {
		t.Fatal("unfiltered storage lost a line")
	}
	if st := st.GetStatus("sw1"); !st.OK || st.Node != "n1" {
		t.Fatalf("status %+v", st)
	}
}

func TestRunFailureKeepsHistory(t *testing.T) {
	s, _ := testService(t, "n1", nil)
	s.SetCollector(fake(map[string]string{"a": cfgA, "b": "% Invalid input detected at '^' marker.\n% more words to pad out the length of it"}))
	st, _ := s.Store()
	st.SaveCreds(map[string]Cred{"la": {Username: "admin", Password: "pw"}})
	s.Run(context.Background(), st, Device{Name: "a", Platform: "iosxe", Address: "a", Credential: "la"})
	r := s.Run(context.Background(), st, Device{Name: "b", Platform: "iosxe", Address: "b", Credential: "la"})
	if r.OK || r.Err == "" {
		t.Fatalf("an error text must not be stored as a configuration: %+v", r)
	}
	if vs, _ := st.Versions("b"); len(vs) != 0 {
		t.Fatal("a version was written for an error")
	}
	if stt := st.GetStatus("b"); stt.OK || stt.Err == "" {
		t.Fatalf("%+v", stt)
	}
	r = s.Run(context.Background(), st, Device{Name: "c", Platform: "iosxe", Address: "c", Credential: "nope"})
	if r.OK || !strings.Contains(r.Err, "no login") {
		t.Fatalf("%+v", r)
	}
}

func TestOwnerStable(t *testing.T) {
	nodes := []string{"a", "b", "c"}
	count := map[string]int{}
	for i := 0; i < 300; i++ {
		count[Owner(nodes, "dev"+string(rune(i)))]++
	}
	for _, n := range nodes {
		if count[n] < 50 {
			t.Fatalf("uneven: %v", count)
		}
	}
	// only the devices of a node that goes down move
	moved := 0
	for i := 0; i < 300; i++ {
		k := "dev" + string(rune(i))
		before, after := Owner(nodes, k), Owner([]string{"a", "b"}, k)
		if before != "c" && before != after {
			moved++
		}
	}
	if moved != 0 {
		t.Fatalf("%d devices moved without need", moved)
	}
}

func TestSelectAndParse(t *testing.T) {
	raw := `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{\"answer\":{\"devices\":[` +
		`{\"address\":\"switch1.cush.local\",\"credential\":\"la\",\"name\":\"switch1\",\"platform\":\"iosxe\",\"tags\":[\"switch\",\"backup\"]},` +
		`{\"address\":\"fw1.cush.local\",\"credential\":\"fw1\",\"name\":\"fw1\",\"platform\":\"fortios\",\"port\":8443,\"tags\":[\"backup\"]},` +
		`{\"address\":\"pve10\",\"credential\":\"pve10\",\"name\":\"pve10\",\"platform\":\"linux\",\"tags\":[\"backup\"]},` +
		`{\"address\":\"x\",\"name\":\"untagged\",\"platform\":\"iosxe\"},` +
		`{\"address\":\"sw\",\"name\":\"my switch\",\"platform\":\"nxos\",\"tags\":[\"backup\"]},` +
		`{\"address\":\"sw2\",\"name\":\"my_switch\",\"platform\":\"nxos\",\"tags\":[\"backup\"]}]}}"}]}}`
	in, err := parseInventory([]byte(raw))
	if err != nil || len(in) != 6 {
		t.Fatalf("%v %d", err, len(in))
	}
	got := Select(Settings{}, in)
	names := []string{}
	for _, d := range got {
		names = append(names, d.Name)
	}
	if strings.Join(names, ",") != "switch1,fw1,my_switch,my_switch-2" { // linux has no collector, untagged is not selected
		t.Fatalf("%v", names)
	}
	if got[1].Port != 8443 || got[0].Credential != "la" {
		t.Fatalf("%+v", got)
	}
	if n := len(Select(Settings{All: true}, in)); n != 5 {
		t.Fatalf("all: %d", n)
	}
	if n := len(Select(Settings{Exclude: []string{"fw1"}, Manual: []Device{{Name: "m", Platform: "eos", Address: "m"}}}, in)); n != 4 {
		t.Fatalf("exclude and manual: %d", n)
	}
}

func TestTickOnlyMine(t *testing.T) {
	s, _ := testService(t, "n1", []string{"n1", "n2"})
	st, _ := s.Store()
	var devs []Device
	out := map[string]string{}
	for _, n := range []string{"d1", "d2", "d3", "d4", "d5", "d6"} {
		devs = append(devs, Device{Name: n, Platform: "eos", Address: n, Credential: "la", Source: "indir"})
		out[n] = cfgA + n
	}
	st.SaveInventory(devs)
	st.SaveCreds(map[string]Cred{"la": {Username: "u", Password: "p"}})
	s.SetCollector(fake(out))
	s.Tick(context.Background())
	mine := 0
	for _, d := range devs {
		vs, _ := st.Versions(d.Name)
		if Owner([]string{"n1", "n2"}, d.Name) == "n1" {
			mine++
			if len(vs) != 1 {
				t.Fatalf("%s is mine and was not pulled", d.Name)
			}
		} else if len(vs) != 0 {
			t.Fatalf("%s is not mine and was pulled", d.Name)
		}
	}
	if mine == 0 || mine == 6 {
		t.Skip("all six fell on one node; the rest is covered above")
	}
	// not due again at once
	s.SetCollector(fake(map[string]string{}))
	s.Tick(context.Background())
	ov, err := s.Overview()
	if err != nil || len(ov) != 6 {
		t.Fatalf("%v %d", err, len(ov))
	}
	_ = time.Now
}

func TestNoFolder(t *testing.T) {
	s := NewService(Env{Root: func() string { return "" }, Secret: func() []byte { return []byte("x") }, Self: func() string { return "n" }, Alive: func() []string { return nil }})
	if _, err := s.Overview(); !errors.Is(err, ErrNoFolder) {
		t.Fatal(err)
	}
}

// Without indir (no indir_url, no inventory) the devices are the manual ones, and a round pulls them.
func TestStandaloneWithoutIndir(t *testing.T) {
	s, _ := testService(t, "n1", []string{"n1"})
	s.SetCollector(fake(map[string]string{"sw1.example": cfgA}))
	st, _ := s.Store()
	st.SaveCreds(map[string]Cred{"la": {Username: "admin", Password: "pw"}})
	if err := st.SaveSettings(Settings{Manual: []Device{{Name: "sw1", Platform: "iosxe", Address: "sw1.example", Credential: "la"}}}); err != nil {
		t.Fatal(err)
	}
	if d := s.Devices(); len(d) != 1 || d[0].Name != "sw1" || d[0].Source != "manual" {
		t.Fatalf("devices: %+v", d)
	}
	s.Tick(context.Background())
	if vs, _ := st.Versions("sw1"); len(vs) != 1 {
		t.Fatalf("versions: %v", vs)
	}
	if e := s.InventoryError(); e != "" {
		t.Fatalf("no indir, no inventory error: %q", e)
	}
	ov, err := s.Overview()
	if err != nil || len(ov) != 1 || ov[0].Source != "manual" {
		t.Fatalf("overview: %+v %v", ov, err)
	}
}

func TestDeviceHealth(t *testing.T) {
	s, _ := testService(t, "n1", []string{"n1"})
	s.SetCollector(fake(map[string]string{"sw1.example": cfgA}))
	st, _ := s.Store()
	st.SaveCreds(map[string]Cred{"la": {Username: "admin", Password: "pw"}})
	st.SaveSettings(Settings{Manual: []Device{
		{Name: "sw1", Platform: "iosxe", Address: "sw1.example", Credential: "la"},
		{Name: "sw2", Platform: "iosxe", Address: "down.example", Credential: "la"},
	}})
	if h := s.DeviceHealth(); len(h) != 0 {
		t.Fatalf("nothing tried yet: %+v", h)
	}
	s.RunMine(context.Background())
	h := s.DeviceHealth()
	if len(h) != 2 || h[0].Bad == h[1].Bad {
		t.Fatalf("one good, one bad expected: %+v", h)
	}
	for _, x := range h {
		if x.Device == "sw2" && (!x.Bad || x.Err == "") {
			t.Fatalf("sw2: %+v", x)
		}
		if x.Device == "sw1" && x.Bad {
			t.Fatalf("sw1: %+v", x)
		}
	}
}

func TestWorkers(t *testing.T) {
	for in, want := range map[int]int{0: DefaultParallel, -3: DefaultParallel, 1: 1, 20: 20, 500: MaxParallel} {
		if got := (Settings{Parallel: in}).Workers(); got != want {
			t.Fatalf("%d: %d, want %d", in, got, want)
		}
	}
	if DefaultParallel != 8 {
		t.Fatal("the default is 8")
	}
}

func TestHealthKnowsTheLastGoodBackup(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s, _ := testService(t, "n1", []string{"n1"})
	s.env.Now = func() time.Time { return now }
	out := map[string]string{"sw1.example": cfgA}
	s.SetCollector(fake(out))
	st, _ := s.Store()
	st.SaveCreds(map[string]Cred{"la": {Username: "admin", Password: "pw"}})
	st.SaveSettings(Settings{Manual: []Device{
		{Name: "sw1", Platform: "iosxe", Address: "sw1.example", Credential: "la"},
		{Name: "sw2", Platform: "iosxe", Address: "down.example", Credential: "la"},
	}})
	get := func(name string) Health {
		t.Helper()
		for _, h := range s.DeviceHealth() {
			if h.Device == name {
				return h
			}
		}
		t.Fatalf("no %s", name)
		return Health{}
	}
	first := now
	s.RunMine(context.Background())
	now = now.Add(24 * time.Hour)
	good := now
	s.RunMine(context.Background()) // the same configuration: no new version, but a good backup
	out["sw1.example"] = "ERR:"
	for i := 0; i < 3; i++ {
		now = now.Add(time.Hour)
		s.RunMine(context.Background())
	}
	if h := get("sw1"); !h.Bad || h.Never || !h.Good.Equal(good) {
		t.Fatalf("sw1: %+v, want %v", h, good)
	}
	if h := get("sw2"); !h.Bad || !h.Never || !h.Good.Equal(first) {
		t.Fatalf("sw2: %+v, want the first try %v", h, first)
	}
	// a result from before v75: the newest version
	st.SetStatus("sw1", Status{At: now.Unix(), Err: "x"})
	if h := get("sw1"); h.Never || h.Good.IsZero() || h.Good.After(good) {
		t.Fatalf("an old result: %+v", h)
	}
	out["sw1.example"] = cfgA
	now = now.Add(time.Hour)
	s.RunMine(context.Background())
	if h := get("sw1"); h.Bad || !h.Good.Equal(now) {
		t.Fatalf("good again: %+v", h)
	}
	if x := st.GetStatus("sw1"); x.OKAt != 0 || x.First != 0 {
		t.Fatalf("%+v", x)
	}
}

func TestHealthOnALockedNode(t *testing.T) {
	s, root := testService(t, "n1", []string{"n1"})
	s.env.StateDir = t.TempDir()
	st, _ := s.Store()
	st.SaveSettings(Settings{IndirURL: "https://indir.example", Manual: []Device{{Name: "sw1", Platform: "iosxe", Address: "sw1.example", Credential: "la"}}})
	st.SetStatus("sw1", Status{At: 1_700_000_000, OK: true})
	if ask, msg := s.InventoryHealth(); !ask || msg != "" {
		t.Fatalf("%v %q", ask, msg)
	}
	if err := s.SetPassphrase("", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	// the same folder on a node that has not been given the passphrase
	dropKept(t, root)
	n2 := NewService(Env{Root: func() string { return root }, Secret: func() []byte { return []byte("s3cret") }, Self: func() string { return "n2" }, StateDir: t.TempDir(), Alive: func() []string { return []string{"n2"} }})
	if _, err := n2.Store(); !errors.Is(err, ErrLocked) {
		t.Fatalf("not locked: %v", err)
	}
	if h := n2.DeviceHealth(); len(h) != 1 || h[0].Good.Unix() != 1_700_000_000 {
		t.Fatalf("a locked node does not know what it should have backed up: %+v", h)
	}
	if ask, msg := n2.InventoryHealth(); !ask || !strings.Contains(msg, "locked") {
		t.Fatalf("%v %q", ask, msg)
	}
}
