package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The devices' directories that earlier releases kept straight in the root folder are taken into configs/; other directories are left.
func TestMoveInTakesTheBackupsIntoConfigs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "configs")
	os.MkdirAll(dir, 0o750)
	for _, p := range []string{"_cfgdir/settings.json", "sw1/1700000000-aaaaaaaaaaaa.cfg", "fw1/status.json", "docs/readme.txt", ".cfgdir/x"} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o750)
		os.WriteFile(filepath.Join(root, p), []byte("x"), 0o640)
	}
	moveIn(root, dir)
	for _, p := range []string{"configs/_cfgdir/settings.json", "configs/sw1/1700000000-aaaaaaaaaaaa.cfg", "configs/fw1/status.json", "docs/readme.txt", ".cfgdir/x"} {
		if _, err := os.Stat(filepath.Join(root, p)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range []string{"sw1", "fw1", "_cfgdir"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			t.Errorf("%s is still in the root", p)
		}
	}
}
