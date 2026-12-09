package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cfgdir/internal/backup"
	"cfgdir/internal/core"
	"cfgdir/internal/files"
)

// The backup pages' API (files site).  A read-only account is refused every POST by the rule for the whole site, so the pages that
// change settings, logins and runs need no check of their own.

func backupStore(rw http.ResponseWriter) (*backup.Service, *backup.Store) {
	s := backup.Svc
	if s == nil {
		core.JsonError(rw, http.StatusServiceUnavailable, "backup is not running")
		return nil, nil
	}
	st, err := s.Store()
	if errors.Is(err, backup.ErrLocked) { // the page answers with the passphrase prompt
		core.WriteJSON(rw, http.StatusLocked, map[string]any{"ok": false, "error": err.Error(), "locked": true})
		return nil, nil
	}
	if err != nil {
		core.JsonError(rw, http.StatusConflict, err.Error())
		return nil, nil
	}
	return s, st
}

func okData(rw http.ResponseWriter, v any) {
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": v})
}

func (w *WebServer) handleBackupOverview(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	svc, _ := backupStore(rw)
	if svc == nil {
		return
	}
	ov, err := svc.Overview()
	if err != nil {
		core.JsonError(rw, http.StatusInternalServerError, err.Error())
		return
	}
	okData(rw, map[string]any{"devices": ov, "platforms": backup.Platforms(), "indir_error": svc.InventoryError()})
}

func (w *WebServer) handleBackupVersions(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	svc, st := backupStore(rw)
	if st == nil {
		return
	}
	dev := r.URL.Query().Get("device")
	vs, err := st.Versions(dev)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	if vs == nil {
		vs = []backup.Version{}
	}
	as := st.Archives(dev)
	if as == nil {
		as = []backup.Archive{}
	}
	okData(rw, map[string]any{"versions": vs, "status": st.GetStatus(dev), "archives": as, "archiving": svc.Archiving(dev)})
}

func (w *WebServer) handleBackupVersion(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	_, st := backupStore(rw)
	if st == nil {
		return
	}
	dev, id := r.URL.Query().Get("device"), r.URL.Query().Get("id")
	b, err := st.Read(dev, id)
	if err != nil {
		core.JsonError(rw, http.StatusNotFound, err.Error())
		return
	}
	files.FdAudit(s, "backup: read %s %s", dev, id)
	rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
	rw.Header().Set("Content-Disposition", `attachment; filename="`+dev+"-"+id+`.txt"`)
	rw.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Query().Get("view") == "1" { // for reading on the page; a download is the text as stored
		b = backup.Pretty(b)
	}
	rw.Write(b)
}

// DiffOf compares two versions of a device.  It is the one place that does it, for the page and for MCP.
func DiffOf(st *backup.Store, dev, a, b string, noise bool, ctxLines int) (backup.Diff, error) {
	pa, err := st.Read(dev, a)
	if err != nil {
		return backup.Diff{}, err
	}
	pb, err := st.Read(dev, b)
	if err != nil {
		return backup.Diff{}, err
	}
	return backup.Compare(backup.Pretty(pa), backup.Pretty(pb), noise, ctxLines), nil
}

func atoiDef(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}

func (w *WebServer) handleBackupDiff(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	_, st := backupStore(rw)
	if st == nil {
		return
	}
	q := r.URL.Query()
	d, err := DiffOf(st, q.Get("device"), q.Get("a"), q.Get("b"), q.Get("noise") != "0", atoiDef(q.Get("context"), 3))
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	okData(rw, d)
}

// Step is one pair of neighbours in a comparison of several versions.
type Step struct {
	From string      `json:"from"`
	To   string      `json:"to"`
	Diff backup.Diff `json:"diff"`
}

// ChangesOf compares versions two by two in the order given: what changed from the first to the second, from the second to the third.
func ChangesOf(st *backup.Store, dev string, ids []string, noise bool, ctxLines int) ([]Step, error) {
	if len(ids) < 2 || len(ids) > 12 {
		return nil, errors.New("pick two to twelve versions")
	}
	var out []Step
	for i := 1; i < len(ids); i++ {
		d, err := DiffOf(st, dev, ids[i-1], ids[i], noise, ctxLines)
		if err != nil {
			return nil, err
		}
		out = append(out, Step{From: ids[i-1], To: ids[i], Diff: d})
	}
	return out, nil
}

func (w *WebServer) handleBackupChanges(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	_, st := backupStore(rw)
	if st == nil {
		return
	}
	var in struct {
		Device string   `json:"device"`
		IDs    []string `json:"ids"`
		Noise  *bool    `json:"noise"`
		Ctx    *int     `json:"context"`
	}
	if !core.ReadJSON(rw, r, 1<<16, &in) {
		return
	}
	noise, c := true, 3
	if in.Noise != nil {
		noise = *in.Noise
	}
	if in.Ctx != nil {
		c = *in.Ctx
	}
	steps, err := ChangesOf(st, in.Device, in.IDs, noise, c)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	okData(rw, steps)
}

func (w *WebServer) handleBackupRun(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	svc, _ := backupStore(rw)
	if svc == nil {
		return
	}
	var in struct {
		Devices []string `json:"devices"`
	}
	if !core.ReadJSON(rw, r, 1<<16, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	res, err := svc.RunNow(ctx, in.Devices)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	files.FdAudit(s, "backup: ran %d device(s) now", len(res))
	okData(rw, res)
}

func (w *WebServer) handleBackupSettingsGet(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	_, st := backupStore(rw)
	if st == nil {
		return
	}
	set, err := st.LoadSettings()
	if err != nil {
		core.JsonError(rw, http.StatusInternalServerError, err.Error())
		return
	}
	creds, err := st.LoadCreds()
	if err != nil {
		core.JsonError(rw, http.StatusInternalServerError, err.Error())
		return
	}
	type credInfo struct {
		Name     string `json:"name"`
		Username string `json:"username,omitempty"`
		Password bool   `json:"password"`
		Token    bool   `json:"token"`
		Enable   bool   `json:"enable_password"`
	}
	list := []credInfo{}
	for n, c := range creds { // names and what is set, never a secret
		list = append(list, credInfo{n, c.Username, c.Password != "", c.Token != "", c.Enable != ""})
	}
	sortCreds(list, func(i int) string { return list[i].Name })
	okData(rw, map[string]any{"settings": set, "credentials": list, "platforms": backup.Platforms()})
}

func sortCreds[T any](l []T, name func(int) string) {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && name(j) < name(j-1); j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}

func (w *WebServer) handleBackupSettingsSet(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	_, st := backupStore(rw)
	if st == nil {
		return
	}
	var set backup.Settings
	if !core.ReadJSON(rw, r, 1<<20, &set) {
		return
	}
	if set.IntervalHours < 0 || set.IntervalHours > 24*31 {
		core.JsonError(rw, http.StatusBadRequest, "interval_hours must be 1 to 744")
		return
	}
	if set.Parallel < 0 || set.Parallel > backup.MaxParallel {
		core.JsonError(rw, http.StatusBadRequest, fmt.Sprintf("devices at once must be 1 to %d (empty: %d)", backup.MaxParallel, backup.DefaultParallel))
		return
	}
	if set.ArchiveDays < -1 || set.ArchiveDays > 365 || set.ArchiveKeep < 0 || set.ArchiveKeep > 1000 {
		core.JsonError(rw, http.StatusBadRequest, "archive every: 1 to 365 days (-1: never); archives kept: 1 or more")
		return
	}
	if set.Keep < 0 || set.Keep > 100000 {
		core.JsonError(rw, http.StatusBadRequest, "keep is a number of backups, 1 or more (empty: all)")
		return
	}
	seen := map[string]bool{}
	for i, d := range set.Manual {
		d.Name = backup.SafeName(d.Name)
		d.Address = strings.TrimSpace(d.Address)
		if d.Name == "" || d.Address == "" || !backup.Supported(d.Platform) {
			core.JsonError(rw, http.StatusBadRequest, "a manual device needs a name, an address and a platform with a collector")
			return
		}
		if d.Name[0] == '_' || seen[d.Name] {
			core.JsonError(rw, http.StatusBadRequest, "the name "+d.Name+" is taken or not one a folder can have")
			return
		}
		if d.Port < 0 || d.Port > 65535 {
			core.JsonError(rw, http.StatusBadRequest, "the port of "+d.Name+" must be 1 to 65535 (empty: the default)")
			return
		}
		seen[d.Name] = true
		set.Manual[i] = d
	}
	if cur, err := st.LoadSettings(); err == nil {
		set.EncryptConfigs = cur.EncryptConfigs // changed only by /api/backups/encrypt
	}
	if err := st.SaveSettings(set); err != nil {
		core.JsonError(rw, http.StatusInternalServerError, err.Error())
		return
	}
	files.FdAudit(s, "backup: settings changed")
	okData(rw, true)
}

// handleBackupCred sets, changes or removes one login.  A field left out keeps what it was; a secret is never sent back.
func (w *WebServer) handleBackupCred(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	_, st := backupStore(rw)
	if st == nil {
		return
	}
	var in struct {
		Name     string  `json:"name"`
		Username *string `json:"username"`
		Password *string `json:"password"`
		Token    *string `json:"token"`
		Enable   *string `json:"enable_password"`
		Delete   bool    `json:"delete"`
	}
	if !core.ReadJSON(rw, r, 1<<16, &in) {
		return
	}
	if in.Name == "" || len(in.Name) > 128 {
		core.JsonError(rw, http.StatusBadRequest, "the login needs a name (the one a device names as its login)")
		return
	}
	creds, err := st.LoadCreds()
	if err != nil {
		core.JsonError(rw, http.StatusInternalServerError, err.Error())
		return
	}
	if in.Delete {
		delete(creds, in.Name)
	} else {
		c := creds[in.Name]
		if in.Username != nil {
			c.Username = *in.Username
		}
		if in.Password != nil {
			c.Password = *in.Password
		}
		if in.Token != nil {
			c.Token = *in.Token
		}
		if in.Enable != nil {
			if strings.ContainsAny(*in.Enable, "\r\n") {
				core.JsonError(rw, http.StatusBadRequest, "the enable password is one line")
				return
			}
			c.Enable = *in.Enable
		}
		creds[in.Name] = c
	}
	if err := st.SaveCreds(creds); err != nil {
		core.JsonError(rw, http.StatusInternalServerError, err.Error())
		return
	}
	files.FdAudit(s, "backup: login %q changed", in.Name)
	okData(rw, true)
}

func (w *WebServer) handleBackupKeyGet(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	if backup.Svc == nil {
		core.JsonError(rw, http.StatusServiceUnavailable, "backup is not running")
		return
	}
	ks, err := backup.Svc.KeyState()
	if err != nil {
		core.JsonError(rw, http.StatusConflict, err.Error())
		return
	}
	okData(rw, ks)
}

// handleBackupKey gives this node the passphrase (action unlock), or sets or changes it for the cluster (action set; old is the current
// one when there is one).  A passphrase is never logged or sent back.
func (w *WebServer) handleBackupKey(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	if backup.Svc == nil {
		core.JsonError(rw, http.StatusServiceUnavailable, "backup is not running")
		return
	}
	var in struct {
		Action     string `json:"action"`
		Passphrase string `json:"passphrase"`
		Old        string `json:"old"`
	}
	if !core.ReadJSON(rw, r, 1<<12, &in) {
		return
	}
	var err error
	switch in.Action {
	case "unlock":
		err = backup.Svc.Unlock(in.Passphrase)
	case "set":
		err = backup.Svc.SetPassphrase(in.Old, in.Passphrase)
	default:
		err = errors.New("action is unlock or set")
	}
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	files.FdAudit(s, "backup: passphrase %s", in.Action)
	okData(rw, true)
}

// backupPlain is the text of a backup that the file browser asks for: the files under configs/<device>/ are sealed on disk, and the
// browser shows and downloads what is in them.  ok is false for any other file (and for one that cannot be opened: it is then sent as it is).
var backupFileRE = regexp.MustCompile(`^(\d{4}-\d\d-\d\d-\d{6}|\d{10}-[0-9a-f]{12})\.cfg$`)

func backupPlain(folder, p string) (b []byte, ok bool) {
	if backup.Svc == nil {
		return nil, false
	}
	segs := strings.Split(strings.Trim(p, "/"), "/")
	n := len(segs)
	if n < 2 {
		return nil, false
	}
	m := backupFileRE.FindStringSubmatch(segs[n-1])
	if m == nil {
		return nil, false
	}
	st, err := backup.Svc.Store()
	if err != nil {
		return nil, false
	}
	b, err = st.Read(segs[n-2], m[1])
	return b, err == nil
}

// backupZipPlain is the zip download's hook: a sealed backup (a text one or a database archive) goes into the archive as what it holds.
// fh is at its start; ok false leaves the file as it is.
func backupZipPlain(rel string, fh *os.File, size int64) (io.Reader, bool) {
	if backup.Svc == nil {
		return nil, false
	}
	head := make([]byte, 9)
	n, _ := fh.ReadAt(head, 0)
	segs := strings.Split(rel, "/")
	l := len(segs)
	switch {
	case backup.IsSealed(head[:n]) && size <= 32<<20 && l >= 2:
		m := backupFileRE.FindStringSubmatch(segs[l-1])
		st, err := backup.Svc.Store()
		if m == nil || err != nil {
			return nil, false
		}
		raw, err := io.ReadAll(io.LimitReader(fh, size))
		if err != nil {
			return nil, false
		}
		b, err := st.S.Open(raw, segs[l-2]+"/"+m[1])
		return bytes.NewReader(b), err == nil
	case backup.IsSealedStream(head[:n]) && l >= 3 && segs[l-2] == "archive":
		m := backupArchiveRE.FindStringSubmatch(segs[l-1])
		st, err := backup.Svc.Store()
		if m == nil || err != nil {
			return nil, false
		}
		r, err := st.S.OpenStream(fh, segs[l-3]+"/archive/"+m[1])
		return r, err == nil
	}
	return nil, false
}

var backupArchiveRE = regexp.MustCompile(`^(\d{4}-\d\d-\d\d-\d{6})\.(?:tar\.gz|zip)$`)

// backupArchive opens a database archive that the file browser asks for (configs/<device>/archive/<id>.tar.gz or .zip), opened if it is sealed.
func backupArchive(p string) (io.ReadCloser, bool) {
	if backup.Svc == nil {
		return nil, false
	}
	segs := strings.Split(strings.Trim(p, "/"), "/")
	l := len(segs)
	if l < 3 || segs[l-2] != "archive" {
		return nil, false
	}
	m := backupArchiveRE.FindStringSubmatch(segs[l-1])
	st, err := backup.Svc.Store()
	if m == nil || err != nil {
		return nil, false
	}
	rc, err := st.OpenArchive(segs[l-3], m[1])
	return rc, err == nil
}

// Pick is one stored configuration: a device and a version.
type Pick struct {
	Device string `json:"device"`
	ID     string `json:"id"`
}

// PickStep is one pair of neighbours in a comparison of configurations that may be of different devices.
type PickStep struct {
	From Pick        `json:"from"`
	To   Pick        `json:"to"`
	Diff backup.Diff `json:"diff"`
}

// handleBackupDiffs compares the configurations picked in the file browser, two by two in the order given.
func (w *WebServer) handleBackupDiffs(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	_, st := backupStore(rw)
	if st == nil {
		return
	}
	var in struct {
		Items   []Pick `json:"items"`
		Noise   bool   `json:"noise"`
		Context int    `json:"context"`
	}
	if !core.ReadJSON(rw, r, 1<<16, &in) {
		return
	}
	if len(in.Items) < 2 || len(in.Items) > 12 {
		core.JsonError(rw, http.StatusBadRequest, "pick two to twelve configurations")
		return
	}
	if in.Context <= 0 {
		in.Context = 3
	}
	out := []PickStep{}
	for i := 1; i < len(in.Items); i++ {
		a, b := in.Items[i-1], in.Items[i]
		pa, err := st.Read(a.Device, a.ID)
		if err == nil {
			var pb []byte
			if pb, err = st.Read(b.Device, b.ID); err == nil {
				out = append(out, PickStep{From: a, To: b, Diff: backup.Compare(backup.Pretty(pa), backup.Pretty(pb), in.Noise, in.Context)})
			}
		}
		if err != nil {
			core.JsonError(rw, http.StatusBadRequest, err.Error())
			return
		}
	}
	okData(rw, out)
}

// handleBackupEncrypt turns encryption at rest of the stored configurations on or off for the cluster (it needs a passphrase) and converts
// what is stored.
func (w *WebServer) handleBackupEncrypt(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	svc, _ := backupStore(rw)
	if svc == nil {
		return
	}
	var in struct {
		On bool `json:"on"`
	}
	if !core.ReadJSON(rw, r, 1<<10, &in) {
		return
	}
	n, err := svc.SetEncrypt(in.On)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	files.FdAudit(s, "backup: encryption of the stored configurations %s (%d file(s) converted)", map[bool]string{true: "on", false: "off"}[in.On], n)
	okData(rw, map[string]int{"converted": n})
}

// handleBackupArchive starts a database archive of one device now (it runs on in the background; the device's status shows how it went).
func (w *WebServer) handleBackupArchive(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	svc, _ := backupStore(rw)
	if svc == nil {
		return
	}
	var in struct {
		Device string `json:"device"`
	}
	if !core.ReadJSON(rw, r, 1<<10, &in) {
		return
	}
	if err := svc.ArchiveNow(in.Device); err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	files.FdAudit(s, "backup: started a database archive of %s", in.Device)
	okData(rw, map[string]bool{"started": true})
}

// handleBackupArchiveGet sends one database archive as the platform made it (opened if it is sealed on disk).
func (w *WebServer) handleBackupArchiveGet(rw http.ResponseWriter, r *http.Request, s *core.Session) {
	_, st := backupStore(rw)
	if st == nil {
		return
	}
	dev, id := r.URL.Query().Get("device"), r.URL.Query().Get("id")
	rc, err := st.OpenArchive(dev, id)
	if err != nil {
		core.JsonError(rw, http.StatusNotFound, err.Error())
		return
	}
	defer rc.Close()
	files.FdAudit(s, "backup: downloaded the database archive %s %s", dev, id)
	files.FdNoDeadlines(rw)
	rw = files.FdDownloadTo(rw, r)
	rw.Header().Set("Content-Type", "application/octet-stream")
	rw.Header().Set("X-Content-Type-Options", "nosniff")
	ext := ".tar.gz"
	for _, a := range st.Archives(dev) {
		if a.ID == id {
			ext = a.Ext
		}
	}
	rw.Header().Set("Content-Disposition", `attachment; filename="`+dev+"-"+id+ext+`"`)
	io.Copy(rw, rc)
}
