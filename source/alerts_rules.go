package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"cfgdir/internal/backup"
	"cfgdir/internal/core"
)

// cntPoint is kept for the engine's per-key counter history.
type cntPoint struct {
	at   time.Time
	q, f uint64
}

// sampleNode reads everything the rules look at, on this node.
func (e *AlertEngine) sampleNode(now time.Time) []alertSample {
	st := e.st
	if st == nil {
		return nil
	}
	var out []alertSample
	type gk struct {
		gid int
		af  string
	}
	active, local, serving, up := map[gk]bool{}, map[gk]bool{}, map[gk]bool{}, map[gk]bool{}
	for _, r := range st.Snapshot() {
		k := gk{r.GroupID, r.AF}
		if r.State == "active" {
			active[k] = true
		}
		if r.Local {
			local[k] = true
			if r.State == "active" || r.State == "forward" {
				serving[k] = true
				up[k] = r.ServiceUp
			}
		}
	}
	for k := range local {
		subj := fmt.Sprintf("group %d %s", k.gid, k.af)
		out = append(out, alertSample{Rule: "no_active_gateway", Subject: subj, Bad: !active[k], Message: "no node is the active gateway of " + subj})
		if serving[k] {
			out = append(out, alertSample{Rule: "listener_down", Subject: subj, Bad: !up[k], Message: "this node serves " + subj + " but its MCP and web listener is not serving"})
		}
	}
	if e.mg != nil && e.mg.certs != nil {
		if lc, err := e.mg.certs.Current(false); err == nil && lc != nil && !lc.Info.NotAfter.IsZero() {
			days := time.Until(lc.Info.NotAfter).Hours() / 24
			out = append(out, alertSample{Rule: "certificate_expiring", Subject: "web", Value: days, Bad: days < e.threshold("certificate_expiring"),
				Message: fmt.Sprintf("the web certificate runs out on %s (%.0f days)", lc.Info.NotAfter.Format("2006-01-02"), days)})
		}
	}
	if e.mg != nil && e.mg.backup != nil {
		if failing, enabled, msg := e.mg.backup.Failing(); enabled {
			out = append(out, alertSample{Rule: "backup_failed", Bad: failing, Message: "the last backup failed: " + msg})
		}
	}
	if backup.Svc != nil { // one sample per device, from the node that owns it, so the cluster does not raise it once per node
		health := backup.Svc.DeviceHealth()
		for _, d := range health {
			msg := "the last backup of " + d.Device + " failed: " + d.Err
			if !d.Bad {
				msg = "the last backup of " + d.Device + " worked"
			}
			out = append(out, alertSample{Rule: "device_backup_failed", Subject: d.Device, Bad: d.Bad, Message: msg})
		}
		out = append(out, overdueSample(now, health, st.Sup().Config().Settings.Schedule, core.LocalNodeID(), e.threshold("device_backup_overdue")))
		if ask, msg := backup.Svc.InventoryHealth(); ask {
			out = append(out, alertSample{Rule: "device_list_stale", Bad: msg != "", Message: "the list of devices does not come from InsightDirector: " + msg})
		}
	}
	if h := core.Hoststats.LastNow(); h.At != 0 {
		out = append(out, alertSample{Rule: "cpu_high", Value: h.CPU, Bad: h.CPU > e.threshold("cpu_high"), Message: fmt.Sprintf("CPU is at %.0f%%", h.CPU)})
		out = append(out, alertSample{Rule: "memory_high", Value: h.MemPct, Bad: h.MemPct > e.threshold("memory_high"), Message: fmt.Sprintf("memory is %.0f%% in use", h.MemPct)})
		for _, f := range h.FS {
			out = append(out, alertSample{Rule: "disk_full", Subject: f.Mount, Value: f.Pct, Bad: f.Pct > e.threshold("disk_full"), Message: fmt.Sprintf("%s is %.0f%% full", f.Mount, f.Pct)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Rule < out[j].Rule })
	return out
}

// overdueSample is one sample for all the devices this node backs up, so that a schedule that was switched off is one alert and not one for
// each device.  A device is overdue when no backup of it has worked for hours, whatever the reason; where the schedule comes round less often
// than that, when the run that was due next is six hours past.
func overdueSample(now time.Time, health []backup.Health, tasks []core.SchedTask, node string, hours float64) alertSample {
	limit := time.Duration(max(hours, 1) * float64(time.Hour))
	var late []backup.Health
	for _, d := range health {
		if now.Sub(d.Good) <= limit {
			continue
		}
		var due time.Time // the first run after the last good backup
		for i := range tasks {
			if t := &tasks[i]; t.Action == "backup_devices" && !t.Disabled && t.AppliesTo(node) {
				if n := t.NextFor(node, d.Good); !n.IsZero() && (due.IsZero() || n.Before(due)) {
					due = n
				}
			}
		}
		if due.IsZero() || now.Sub(due) > 6*time.Hour {
			late = append(late, d)
		}
	}
	s := alertSample{Rule: "device_backup_overdue", Bad: len(late) > 0}
	if !s.Bad {
		return s
	}
	sort.Slice(late, func(i, j int) bool {
		if !late[i].Good.Equal(late[j].Good) {
			return late[i].Good.Before(late[j].Good)
		}
		return late[i].Device < late[j].Device
	})
	s.Value = math.Floor(now.Sub(late[0].Good).Hours())
	var names []string
	for i, d := range late {
		if i == 10 {
			names = append(names, fmt.Sprintf("and %d more", len(late)-i))
			break
		}
		if d.Never {
			names = append(names, d.Device+" (never)")
		} else {
			names = append(names, d.Device+" ("+d.Good.UTC().Format("2006-01-02 15:04")+" UTC)")
		}
	}
	n := "1 device is"
	if len(late) > 1 {
		n = fmt.Sprintf("%d devices are", len(late))
	}
	s.Message = n + " overdue for a backup. Last good one: " + strings.Join(names, ", ")
	return s
}

// threshold is the rule's threshold in force.
func (e *AlertEngine) threshold(id string) float64 {
	d, _ := core.AlertDefByID(id)
	return e.cfg().Rule(d).Threshold
}

// ── the Fix menu ─────────────────────────────────────────────────────────────

var alertFixes = map[string]string{}

func (e *AlertEngine) fix(action, actor string) (string, error) {
	if e.st == nil {
		return "", errors.New("not available")
	}
	return "", errors.New("unknown action")
}

// ── the operations behind /api/alerts ────────────────────────────────────────

func (m *Mgmt) alertsOp(cmd string, raw json.RawMessage, actor string) (any, error) {
	e := m.alerts
	if e == nil {
		return nil, errors.New("alerts are not available on this node")
	}
	var a struct {
		ID      string `json:"id"`
		Ack     bool   `json:"ack"`
		Minutes int    `json:"minutes"`
		Action  string `json:"action"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	ok := map[string]any{"ok": true}
	switch cmd {
	case "alerts.list":
		return e.View(), nil
	case "alerts.ack":
		return ok, e.Ack(a.ID, a.Ack, actor)
	case "alerts.silence":
		return ok, e.Silence(a.ID, a.Minutes, actor)
	case "alerts.resolve":
		return ok, e.Resolve(a.ID, actor)
	case "alerts.test":
		if err := e.Test(actor); err != nil {
			return nil, err
		}
		return ok, nil
	case "alerts.fix":
		view := e.View()
		var allowed bool
		for _, al := range view.Alerts {
			if al.ID == a.ID {
				d, _ := core.AlertDefByID(al.Rule)
				allowed = core.ContainsStr(d.Fix, a.Action)
			}
		}
		if !allowed {
			return nil, errors.New("that action does not go with that alert")
		}
		msg, err := e.fix(a.Action, actor)
		if err != nil {
			return nil, err
		}
		core.Warnf("alerts: %q ran %q for an alert", actor, alertFixes[a.Action])
		return map[string]any{"ok": true, "message": msg}, nil
	}
	return nil, fmt.Errorf("unknown command %q", cmd)
}
