package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A Catalyst 2960S gave its banner and "Building configuration..." and no more: it ends the session at the end of its input.
func TestIOSInputIsHeldOpen(t *testing.T) {
	ssh := filepath.Join(t.TempDir(), "ssh")
	script := "#!/bin/bash\necho 'Building configuration...'\nread -t 1 x\n[ $? -gt 128 ] && printf 'version 15.2\\nhostname sw\\ninterface Gi0/1\\n!\\nend\\n'\n"
	if err := os.WriteFile(ssh, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CFGDIR_SSH", ssh)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := NewCollector("").Collect(ctx, Device{Name: "sw", Platform: "ios", Address: "sw"}, Cred{Username: "u", Password: "p"})
	if err != nil || !strings.Contains(string(out), "hostname sw") {
		t.Fatalf("%v: %q", err, out)
	}
}

// What was cut off is not stored as a version.
func TestCutOffConfigRefused(t *testing.T) {
	cut := []byte("====\n| Unauthorized Access Is Prohibited |\n====\n\nBuilding configuration...\n")
	for _, p := range []string{"ios", "iosxe", "eos"} {
		if err := checkConfig(p, cut); err == nil || !strings.Contains(err.Error(), "cut off") {
			t.Errorf("%s: %v", p, err)
		}
		if err := checkConfig(p, append(cut, []byte("version 15.2\r\nend\r\n")...)); err != nil {
			t.Errorf("%s whole: %v", p, err)
		}
	}
}
