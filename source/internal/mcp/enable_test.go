package mcp

import (
	"strings"
	"testing"
)

// backup_sync's arguments are written to the daemon's log: the enable password is not.
func TestEnablePasswordNotLogged(t *testing.T) {
	got := mcpArgsText(mcpRedact(map[string]any{"credentials": []any{map[string]any{"name": "c", "enable_password": "Zq9-enable"}}}))
	if strings.Contains(got, "Zq9") {
		t.Fatalf("logged: %s", got)
	}
}
