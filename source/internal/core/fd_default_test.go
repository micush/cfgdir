package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultRootFolder(t *testing.T) {
	dir := t.TempDir()
	// no file: the root folder is there
	dc, err := LoadConfig(filepath.Join(dir, "none.conf"))
	if err != nil || dc.Settings.Files == nil || len(dc.Settings.Files.Folders) != 1 || dc.Settings.Files.Folders[0].ID != "/" || dc.Settings.Files.Folders[0].Path != "/var/lib/cfgdir/folders/root" {
		t.Fatalf("missing file: %+v %v", dc.Settings.Files, err)
	}
	// a file that never had folders
	p := filepath.Join(dir, "a.conf")
	os.WriteFile(p, []byte(`{"settings":{}}`), 0o600)
	if dc, err = LoadConfig(p); err != nil || dc.Settings.Files == nil || len(dc.Settings.Files.Folders) != 1 {
		t.Fatalf("no files key: %+v %v", dc.Settings.Files, err)
	}
	if err := dc.Validate(); err != nil {
		t.Fatal(err)
	}
	// the last folder deleted: it stays deleted
	dc.Settings.Files.Folders = nil
	if err := dc.Save(p); err != nil {
		t.Fatal(err)
	}
	if dc, err = LoadConfig(p); err != nil || dc.Settings.Files == nil || len(dc.Settings.Files.Folders) != 0 {
		b, _ := json.Marshal(dc.Settings.Files)
		t.Fatalf("deleted folder came back: %s %v", b, err)
	}
}

// A new configuration has the nightly backup of the devices as a task of the scheduler; one that was deleted stays deleted.
func TestDefaultDeviceBackupTask(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.conf")
	dc, err := LoadConfig(p)
	if err != nil || len(dc.Settings.Schedule) != 1 || dc.Settings.Schedule[0].Action != "backup_devices" || dc.Settings.Schedule[0].Freq != "daily" {
		t.Fatalf("%+v %v", dc.Settings.Schedule, err)
	}
	if err := dc.Validate(); err != nil {
		t.Fatal(err)
	}
	dc.Settings.Schedule = nil
	if err := dc.Save(p); err != nil {
		t.Fatal(err)
	}
	if dc, err = LoadConfig(p); err != nil || len(dc.Settings.Schedule) != 0 {
		t.Fatalf("came back: %+v %v", dc.Settings.Schedule, err)
	}
}
