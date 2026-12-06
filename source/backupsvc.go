package main

import (
	"os"
	"path/filepath"
	"strings"

	"cfgdir/internal/backup"
	"cfgdir/internal/core"
	"cfgdir/internal/files"
)

// backupFolder is the name of a synced folder of its own that holds the backups, if the installation has one.  Otherwise they are kept in
// the "configs" directory of the root folder "/" (made by default at /var/lib/cfgdir/folders/root): /configs/<device>/<version>.cfg.
const backupFolder = "configs"

// backupRoot is where this node keeps the backups, or "" when there is no folder to keep them in.
func backupRoot() string {
	if files.FdSvc == nil {
		return ""
	}
	if f := files.FdSvc.Get(backupFolder); f != nil {
		if f.Cfg.Paused {
			return ""
		}
		return f.Cfg.Path
	}
	if f := files.FdSvc.Get(core.FdRootID); f != nil && !f.Cfg.Paused {
		dir := filepath.Join(f.Cfg.Path, backupFolder)
		if os.MkdirAll(dir, 0o750) != nil {
			return ""
		}
		moveIn(f.Cfg.Path, dir)
		return dir
	}
	return ""
}

// moveIn takes what v18 to v20 kept straight in the root folder (the devices' directories and _cfgdir) into the configs directory.  It
// moves only directories that are the backups' (they hold a version, a status or are _cfgdir), and never over something that is there.
func moveIn(root, dir string) {
	es, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range es {
		n := e.Name()
		if !e.IsDir() || n == backupFolder || n[0] == '.' {
			continue
		}
		mine := n == "_cfgdir"
		if !mine {
			subs, _ := os.ReadDir(filepath.Join(root, n))
			for _, x := range subs {
				if strings.HasSuffix(x.Name(), ".cfg") || x.Name() == "status.json" {
					mine = true
					break
				}
			}
		}
		if !mine {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			continue
		}
		os.Rename(filepath.Join(root, n), filepath.Join(dir, n))
	}
}

// startBackup builds the backup service of this node and starts it.  It keeps nothing of its own outside the synced folder, so a new
// node only needs the folder to sync.
func startBackup(mg *Mgmt, stateDir string) *backup.Service {
	env := backup.Env{
		Root:   backupRoot,
		Secret: func() []byte { return mg.cl.Node.Secret() },
		Self:   func() string { return files.FdSvc.SelfID() },
		Alive: func() []string {
			var out []string
			for _, p := range mg.cl.View().Peers {
				if p.NodeID != "" && (p.Self || (p.Reachable && !p.NodePaused)) && !p.NodePaused {
					out = append(out, p.NodeID)
				}
			}
			return out
		},
		KnownHosts: filepath.Join(stateDir, "ssh_known_hosts"),
		StateDir:   stateDir,
	}
	s := backup.NewService(env)
	backup.Svc = s
	s.Start()
	core.Infof("backup: started (the %q directory of the root folder, or a folder %q)", backupFolder, backupFolder)
	return s
}
