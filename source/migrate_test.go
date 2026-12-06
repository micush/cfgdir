package main

import (
	"path/filepath"
	"testing"

	"cfgdir/internal/core"
)

func TestDefaultLocations(t *testing.T) {
	if core.ConfPath != "/var/lib/cfgdir/cfgdir.conf" || filepath.Dir(core.ConfPath) != defaultStateDir {
		t.Fatalf("the config lives in the state directory: %s vs %s", core.ConfPath, defaultStateDir)
	}
	if core.StatusSocket != "/run/cfgdir/cfgdir.sock" {
		t.Fatalf("socket: %s", core.StatusSocket)
	}
}
