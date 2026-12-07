package backup

import "testing"

// indir calls Infoblox "nios": what it sends under that name is backed up as infoblox, not left out.
func TestAcceptTakesIndirsNameForInfoblox(t *testing.T) {
	root := t.TempDir()
	svc := NewService(Env{Root: func() string { return root }, Secret: func() []byte { return []byte("s3cret") }, StateDir: t.TempDir(),
		Self: func() string { return "n1" }, Alive: func() []string { return []string{"n1"} }})
	n, skipped, err := svc.Accept([]Device{{Name: "gm1", Platform: "NIOS", Address: "192.0.2.5"}}, nil)
	if err != nil || n != 1 || len(skipped) != 0 {
		t.Fatalf("%d %v %v", n, skipped, err)
	}
	st, err := svc.Store()
	if err != nil {
		t.Fatal(err)
	}
	if inv := st.LoadInventory(); len(inv) != 1 || inv[0].Platform != "infoblox" {
		t.Fatalf("%+v", inv)
	}
}
