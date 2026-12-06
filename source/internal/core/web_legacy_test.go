package core

import (
	"encoding/json"
	"testing"
)

// A configuration written before v34 may hold the Files-only groups: it still loads, and they are not kept.
func TestWebConfigReadsTheOldFilesGroups(t *testing.T) {
	var w WebConfig
	if err := json.Unmarshal([]byte(`{"group":"cfgdir","files_group":"users","files_read_group":"viewers"}`), &w); err != nil {
		t.Fatal(err)
	}
	if w.Group != "cfgdir" {
		t.Fatalf("%+v", w)
	}
	b, _ := json.Marshal(w)
	if string(b) == "" || json.Valid(b) == false {
		t.Fatal("not saved")
	}
	for _, k := range []string{"files_group", "files_read_group"} {
		var m map[string]any
		json.Unmarshal(b, &m)
		if _, ok := m[k]; ok {
			t.Fatalf("%s is still written", k)
		}
	}
}
