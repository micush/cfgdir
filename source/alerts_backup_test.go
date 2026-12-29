package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"cfgdir/internal/backup"
	"cfgdir/internal/core"
)

func TestOverdueSample(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) // a Tuesday
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	daily := core.SchedTask{ID: "d", Name: "d", Action: "backup_devices", Freq: "daily", At: "02:00:00"}
	weekly := core.SchedTask{ID: "w", Name: "w", Action: "backup_devices", Freq: "weekly", Days: []int{0}, At: "02:00:00"} // Sundays
	off := daily
	off.Disabled = true
	other := daily
	other.Nodes = []string{"n2"}
	for _, c := range []struct {
		name  string
		good  time.Time
		tasks []core.SchedTask
		bad   bool
	}{
		{"last night", ago(10), []core.SchedTask{daily}, false},
		{"one night missed", ago(34), []core.SchedTask{daily}, false},
		{"two nights missed", ago(58), []core.SchedTask{daily}, true},
		{"the task is off, soon after", ago(40), []core.SchedTask{off}, false},
		{"the task is off", ago(50), []core.SchedTask{off}, true},
		{"the task is gone", ago(50), nil, true},
		{"the task is for another node", ago(50), []core.SchedTask{other}, true},
		{"weekly, last Sunday", ago(58), []core.SchedTask{weekly}, false},
		{"weekly, last Sunday missed", ago(58 + 168), []core.SchedTask{weekly}, true},
	} {
		s := overdueSample(now, []backup.Health{{Device: "sw1", Good: c.good}}, c.tasks, "n1", 48)
		if s.Bad != c.bad || s.Bad != strings.Contains(s.Message, "sw1") {
			t.Errorf("%s: %+v", c.name, s)
		}
	}
	// one alert for all of them, the oldest first, not all by name
	var many []backup.Health
	for i := 0; i < 30; i++ {
		many = append(many, backup.Health{Device: fmt.Sprintf("sw%02d", i), Good: ago(100 + i), Never: i == 29})
	}
	s := overdueSample(now, many, nil, "n1", 48)
	if s.Value != 129 || !strings.HasPrefix(s.Message, "30 devices are overdue") || !strings.Contains(s.Message, "Last good one: sw29 (never), sw28 (") || !strings.HasSuffix(s.Message, "and 20 more") {
		t.Fatalf("%+v", s)
	}
}
