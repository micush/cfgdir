package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"cfgdir/internal/backup"
	"cfgdir/internal/core"
)

func TestBackupToolsMaskSecrets(t *testing.T) {
	root := t.TempDir()
	svc := backup.NewService(backup.Env{Root: func() string { return root }, Secret: func() []byte { return []byte("k") },
		Self: func() string { return "n" }, Alive: func() []string { return nil }})
	backup.Svc = svc
	defer func() { backup.Svc = nil }()
	st, _ := svc.Store()
	v1 := "hostname sw1\nenable secret 9 $9$ONE\nsnmp-server community hunter2 RO\ninterface Gi1/0/1\n description a\nend\n"
	v2 := strings.Replace(strings.Replace(v1, "$9$ONE", "$9$TWO", 1), "description a", "description b", 1)
	st.Add("sw1", []byte(v1), time.Unix(1700000000, 0))
	st.Add("sw1", []byte(v2), time.Unix(1700000100, 0))
	_ = context.Background

	var get, diff, vers mcpTool
	for _, tl := range backupMCPTools() {
		switch tl.name {
		case "backup_get":
			get = tl
		case "backup_diff":
			diff = tl
		case "backup_versions":
			vers = tl
		}
	}
	r, err := get.run(&mcpCtx{args: map[string]any{"device": "sw1"}})
	if err != nil {
		t.Fatal(err)
	}
	txt := r.(map[string]any)["text"].(string)
	if strings.Contains(txt, "$9$TWO") || strings.Contains(txt, "hunter2") || !strings.Contains(txt, "description b") {
		t.Fatalf("get: %s", txt)
	}
	r, err = diff.run(&mcpCtx{args: map[string]any{"device": "sw1"}})
	if err != nil {
		t.Fatal(err)
	}
	b := toJSON(r)
	if strings.Contains(b, "ONE") || strings.Contains(b, "TWO") || strings.Contains(b, "hunter2") {
		t.Fatalf("diff leaks: %s", b)
	}
	if !strings.Contains(b, "description b") || !strings.Contains(b, `"added":1`) {
		t.Fatalf("diff: %s", b) // a changed secret alone is not a change in what MCP sees
	}
	// privacy none means none: that caller gets the configuration as it is stored, and the changed secret is a change
	raw := &core.Session{Raw: true}
	r, err = get.run(&mcpCtx{s: raw, args: map[string]any{"device": "sw1"}})
	if err != nil {
		t.Fatal(err)
	}
	if txt := r.(map[string]any)["text"].(string); !strings.Contains(txt, "$9$TWO") || !strings.Contains(txt, "hunter2") {
		t.Fatalf("get at privacy none is filtered: %s", txt)
	}
	r, err = diff.run(&mcpCtx{s: raw, args: map[string]any{"device": "sw1"}})
	if err != nil {
		t.Fatal(err)
	}
	if b := toJSON(r); !strings.Contains(b, "$9$TWO") || !strings.Contains(b, `"added":2`) {
		t.Fatalf("diff at privacy none is filtered: %s", b)
	}
	if _, err = vers.run(&mcpCtx{args: map[string]any{"device": "../x"}}); err == nil {
		t.Fatal("bad device name")
	}
	if _, err = get.run(&mcpCtx{args: map[string]any{"device": "sw1", "version": "nope"}}); err == nil {
		t.Fatal("bad version")
	}
}

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
