package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"cfgdir/internal/backup"
)

// The backup tools.  What they return is masked (backup.Mask): the secrets in a configuration are shown on the pages to the people who
// sign in to them, never to a caller of MCP, whoever it is acting for, except a caller whose privacy level is none: none means none, a
// configuration is not filtered for it (c.s.Raw, as for the files of a folder).

const mcpBackupChunk = 200 << 10

func backupStoreOf() (*backup.Service, *backup.Store, error) {
	if backup.Svc == nil {
		return nil, nil, errors.New("backup is not running")
	}
	st, err := backup.Svc.Store()
	return backup.Svc, st, err
}

// versionOf resolves a version argument: an id, "latest" or empty (the newest), "previous" (the one before the newest).
func versionOf(st *backup.Store, dev, v string) (string, error) {
	vs, err := st.Versions(dev)
	if err != nil {
		return "", err
	}
	if len(vs) == 0 {
		return "", errors.New("no version of " + dev + " is stored yet")
	}
	switch v {
	case "", "latest":
		return vs[len(vs)-1].ID, nil
	case "previous":
		if len(vs) < 2 {
			return "", errors.New("there is only one version of " + dev)
		}
		return vs[len(vs)-2].ID, nil
	}
	for _, x := range vs {
		if x.ID == v || x.Hash == v {
			return x.ID, nil
		}
	}
	return "", errors.New("no such version of " + dev + " (backup_versions lists them)")
}

func backupMCPTools() []mcpTool {
	dev := mcpProp{name: "device", typ: "string", desc: "The device's name (backup_devices).", required: true}
	return []mcpTool{
		{name: "backup_devices", title: "Backed-up devices",
			desc:   "Every device that is backed up: platform, address, how many versions are stored, when its configuration last changed, the result of the last run (when, which node, ok or the error), and the node that pulls it. Also says if asking indir failed (empty when indir is not used).",
			noNode: true,
			run: func(c *mcpCtx) (any, error) {
				svc, _, err := backupStoreOf()
				if err != nil {
					return nil, err
				}
				ov, err := svc.Overview()
				if err != nil {
					return nil, err
				}
				return map[string]any{"devices": ov, "indir_error": svc.InventoryError()}, nil
			}},
		{name: "backup_versions", title: "Versions of a device",
			desc:   "The stored versions of one device's configuration, oldest first: id, when it was first seen (unix seconds) and its hash. A version is stored only when the configuration changed, so each entry is a change.",
			noNode: true, props: []mcpProp{dev},
			run: func(c *mcpCtx) (any, error) {
				_, st, err := backupStoreOf()
				if err != nil {
					return nil, err
				}
				vs, err := st.Versions(c.str("device"))
				if err != nil {
					return nil, err
				}
				if vs == nil {
					vs = []backup.Version{}
				}
				return map[string]any{"device": c.str("device"), "versions": vs, "status": st.GetStatus(c.str("device"))}, nil
			}},
		{name: "backup_get", title: "A stored configuration",
			desc:   "The text of one stored configuration, with the secrets in it hidden (<hidden>) unless the privacy level of the caller is none: then nothing is filtered. version is an id from backup_versions, \"latest\" (default) or \"previous\". A large configuration comes in parts: ask again with offset set to next_offset until more is false.",
			noNode: true,
			props: []mcpProp{dev,
				{name: "version", typ: "string", desc: "A version id, \"latest\" (default) or \"previous\"."},
				{name: "offset", typ: "integer", desc: "Byte offset to continue from (default 0)."}},
			run: func(c *mcpCtx) (any, error) {
				_, st, err := backupStoreOf()
				if err != nil {
					return nil, err
				}
				id, err := versionOf(st, c.str("device"), c.str("version"))
				if err != nil {
					return nil, err
				}
				b, err := st.Read(c.str("device"), id)
				if err != nil {
					return nil, err
				}
				b = backup.Pretty(b) // XML in one line is laid out; before Mask, which works by lines
				if !(c.s != nil && c.s.Raw) {
					b = backup.Mask(b)
				}
				off := c.num("offset", 0)
				if off < 0 || off > len(b) {
					return nil, errors.New("offset is beyond the end")
				}
				end := off + mcpBackupChunk
				if end >= len(b) {
					end = len(b)
				} else if i := strings.LastIndexByte(string(b[off:end]), '\n'); i > 0 { // cut at a line
					end = off + i + 1
				}
				return map[string]any{"device": c.str("device"), "version": id, "size": len(b), "offset": off, "next_offset": end,
					"more": end < len(b), "text": string(b[off:end])}, nil
			}},
		{name: "backup_diff", title: "What changed between two versions",
			desc:   "The changed lines between two stored versions of a device, with a few lines of context, secrets hidden (unless the privacy level of the caller is none). Default: the version before the newest against the newest. Lines the device changes by itself (time stamps, byte counts) are left out unless noise is false.",
			noNode: true,
			props: []mcpProp{dev,
				{name: "from", typ: "string", desc: "The older version: an id, or \"previous\" (default)."},
				{name: "to", typ: "string", desc: "The newer version: an id, or \"latest\" (default)."},
				{name: "context", typ: "integer", desc: "Lines of context around a change (default 3, at most 20)."},
				{name: "hide_noise", typ: "boolean", desc: "Leave out time stamps and counters (default true)."}},
			run: func(c *mcpCtx) (any, error) {
				_, st, err := backupStoreOf()
				if err != nil {
					return nil, err
				}
				d := c.str("device")
				to, err := versionOf(st, d, c.str("to"))
				if err != nil {
					return nil, err
				}
				fromArg := c.str("from")
				if fromArg == "" {
					fromArg = "previous"
				}
				from, err := versionOf(st, d, fromArg)
				if err != nil {
					return nil, err
				}
				pa, err := st.Read(d, from)
				if err != nil {
					return nil, err
				}
				pb, err := st.Read(d, to)
				if err != nil {
					return nil, err
				}
				ctxN := c.num("context", 3)
				if ctxN > 20 {
					ctxN = 20
				}
				noise, ok := c.flag("hide_noise")
				if !ok {
					noise = true
				}
				pa, pb = backup.Pretty(pa), backup.Pretty(pb)
				if !(c.s != nil && c.s.Raw) {
					pa, pb = backup.Mask(pa), backup.Mask(pb)
				}
				df := backup.Compare(pa, pb, noise, ctxN)
				const maxLines = 3000
				n, trunc := 0, false
				for i := range df.Hunks {
					if n+len(df.Hunks[i].Lines) > maxLines {
						df.Hunks, trunc = df.Hunks[:i], true
						break
					}
					n += len(df.Hunks[i].Lines)
				}
				return map[string]any{"device": d, "from": from, "to": to, "diff": df, "truncated": trunc}, nil
			}},
		{name: "backup_sync", title: "Set the devices to back up",
			desc:   "What indir sends: the devices that have the tag backup there and the logins they use. It replaces the list indir sent before; the logins are kept sealed. Needs a read-write key.",
			noNode: true, write: true,
			props: []mcpProp{{name: "devices", typ: "array", desc: "Objects with name, platform, address, port, credential and insecure.", required: true},
				{name: "credentials", typ: "array", desc: "Objects with name, username, password, token and enable_password (ios, iosxe, eos; left out, the stored one is kept), for the logins the devices name."}},
			run: func(c *mcpCtx) (any, error) {
				svc, _, err := backupStoreOf()
				if err != nil {
					return nil, err
				}
				var devs []backup.Device
				var creds = map[string]backup.Cred{}
				if b, err := json.Marshal(c.args["devices"]); err != nil || json.Unmarshal(b, &devs) != nil {
					return nil, errors.New("devices is a list of devices")
				}
				var cl []struct {
					Name string `json:"name"`
					backup.Cred
				}
				if b, err := json.Marshal(c.args["credentials"]); err == nil && string(b) != "null" {
					if json.Unmarshal(b, &cl) != nil {
						return nil, errors.New("credentials is a list of logins")
					}
				}
				for _, x := range cl {
					creds[x.Name] = x.Cred
				}
				n, skipped, err := svc.Accept(devs, creds)
				if err != nil {
					return nil, err
				}
				return map[string]any{"devices": n, "skipped": skipped}, nil
			}},
		{name: "backup_run", title: "Back up now",
			desc:   "Pull the configuration of the named devices (all devices when none is named) now, on the node that answers, and store it if it changed. For Infoblox and Technitium the platform's own backup file is also started in the background (not when set to never). Returns for each device whether it worked, whether a new version was stored, or the error.",
			noNode: true, write: true,
			props: []mcpProp{{name: "devices", typ: "array", desc: "Device names; leave out for all."}},
			run: func(c *mcpCtx) (any, error) {
				svc, _, err := backupStoreOf()
				if err != nil {
					return nil, err
				}
				var names []string
				if l, ok := c.args["devices"].([]any); ok {
					for _, x := range l {
						if s, ok := x.(string); ok {
							names = append(names, strings.TrimSpace(s))
						}
					}
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
				defer cancel()
				return svc.RunNow(ctx, names)
			}},
	}
}
