package files

import "testing"

func TestBackupInternalIsHidden(t *testing.T) {
	for _, c := range []struct {
		folder, name string
		want         bool
	}{
		{"/", "configs/_cfgdir", true},
		{"/", "configs/_cfgdir/creds.enc", true},
		{"/", "configs/sw1", false},
		{"/", "configs/_cfgdir2", false},
		{"/", "_cfgdir", false},
		{"configs", "_cfgdir", true},
		{"configs", "_cfgdir/settings.json", true},
		{"configs", "sw1/2026-12-05-163857.cfg", false},
		{"docs", "_cfgdir", false},
	} {
		if got := backupInternal(c.folder, c.name); got != c.want {
			t.Errorf("backupInternal(%q, %q) = %v, want %v", c.folder, c.name, got, c.want)
		}
	}
}
