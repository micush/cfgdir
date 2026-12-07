package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store is the folder.  Everything is a file written once (renamed into place), so the file sync can replicate it at any moment.
type Store struct {
	Root string
	S    *Sealer
	// Enc: new versions are sealed (and ConvertConfigs seals what is not).  A sealed file is always read, whatever Enc is.
	Enc bool

	mu sync.Mutex // one write at a time on this node
}

func (st *Store) devDir(name string) (string, error) {
	if !nameRE.MatchString(name) || reserved(name) {
		return "", fmt.Errorf("%q is not a device name", name)
	}
	return filepath.Join(st.Root, name), nil
}

// reserved is what in the folder is not a device: the control directory, the file sync's own directory, and anything hidden.
func reserved(name string) bool { return name == "" || name[0] == '.' || name[0] == '_' }

// Hash is what a version is known by: the first 12 hex digits of the SHA-256 of the plain text.
func Hash(plain []byte) string {
	h := sha256.Sum256(plain)
	return hex.EncodeToString(h[:])[:12]
}

func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(b)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(name, 0o640)
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		os.Remove(name)
	}
	return err
}

// Versions lists a device's versions, oldest first.  A conflict copy of the file sync, a temporary file and anything else that does not
// have the name of a version is left out.
func (st *Store) Versions(name string) ([]Version, error) {
	d, err := st.devDir(name)
	if err != nil {
		return nil, err
	}
	es, err := os.ReadDir(d)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Version
	for _, e := range es {
		id, ok := strings.CutSuffix(e.Name(), ".cfg")
		if !ok || !ValidID(id) || e.IsDir() {
			continue
		}
		v := Version{ID: id, At: IDTime(id)}
		fi, ierr := e.Info()
		if ierr == nil {
			v.Bytes = fi.Size()
		}
		if legacyID(id) {
			v.Hash = id[11:]
		} else if ierr == nil {
			v.Hash, v.Bytes = st.fileHash(name, id, filepath.Join(d, e.Name()), fi)
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Devices lists the names that have a folder.
func (st *Store) Devices() []string {
	es, _ := os.ReadDir(st.Root)
	var out []string
	for _, e := range es {
		if e.IsDir() && nameRE.MatchString(e.Name()) && !reserved(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Read returns the plain text of one version.
func (st *Store) Read(name, id string) ([]byte, error) {
	d, err := st.devDir(name)
	if err != nil {
		return nil, err
	}
	if !ValidID(id) {
		return nil, fmt.Errorf("%q is not a version", id)
	}
	b, err := os.ReadFile(filepath.Join(d, id+".cfg"))
	if err != nil {
		return nil, err
	}
	if !IsSealed(b) { // the text itself
		return b, nil
	}
	p, err := st.S.Open(b, name+"/"+id) // sealed: by this release (encryption at rest) or by an earlier one
	if err != nil {
		return nil, fmt.Errorf("%s/%s: %w", name, id, err)
	}
	if legacyID(id) && Hash(p) != id[11:] {
		return nil, fmt.Errorf("%s/%s: the text does not match its hash", name, id)
	}
	return p, nil
}

// encode is what is written for a version: the text, or the text sealed when encryption at rest is on.
func (st *Store) encode(name, id string, plain []byte) ([]byte, error) {
	if !st.Enc {
		return plain, nil
	}
	return st.S.Seal(plain, name+"/"+id)
}

// Add stores plain as a new version unless the newest one is the same text.  It reports whether a version was written.
func (st *Store) Add(name string, plain []byte, at time.Time) (Version, bool, error) {
	d, err := st.devDir(name)
	if err != nil {
		return Version{}, false, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	vs, err := st.Versions(name)
	if err != nil {
		return Version{}, false, err
	}
	h := Hash(plain)
	if n := len(vs); n > 0 && vs[n-1].Hash == h {
		return vs[n-1], false, nil
	}
	id := IDOf(at)
	for n := len(vs); (n > 0 && id <= vs[n-1].ID) || st.exists(d, id); { // a clock that went back, or a second already taken: stay after the newest
		at = at.Add(time.Second)
		id = IDOf(at)
		if n > 0 && id <= vs[n-1].ID {
			at = time.Unix(vs[n-1].At+1, 0)
			id = IDOf(at)
		}
	}
	// stored as it is, so it can be copied back to a device (the logins are sealed), unless encryption at rest is on
	out, err := st.encode(name, id, plain)
	if err != nil {
		return Version{}, false, err
	}
	if err := writeAtomic(filepath.Join(d, id+".cfg"), out); err != nil {
		return Version{}, false, err
	}
	return Version{ID: id, At: IDTime(id), Hash: h, Bytes: int64(len(plain))}, true, nil
}

func (st *Store) exists(dir, id string) bool {
	_, err := os.Stat(filepath.Join(dir, id+".cfg"))
	return err == nil
}

// the hash and length of a stored text are worked out once for as long as the file is as it was (size and time); a sealed file has to be
// opened for that
var hashCache sync.Map

type hashed struct {
	h string
	n int64
}

func (st *Store) fileHash(name, id, path string, fi os.FileInfo) (string, int64) {
	key := fmt.Sprintf("%s|%d|%d", path, fi.Size(), fi.ModTime().UnixNano())
	if v, ok := hashCache.Load(key); ok {
		return v.(hashed).h, v.(hashed).n
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fi.Size()
	}
	if IsSealed(b) {
		p, err := st.S.Open(b, name+"/"+id)
		if err != nil {
			return "", fi.Size() // not opened (the wrong key): no hash, and it is not remembered
		}
		b = p
	}
	r := hashed{Hash(b), int64(len(b))}
	hashCache.Store(key, r)
	return r.h, r.n
}

// Unseal brings the versions of an earlier release up to date: a sealed one is written as plain text, and one named by seconds and hash is
// named by its date and time.  A file that cannot be opened is left as it is.
func (st *Store) Unseal() {
	for _, d := range st.Devices() {
		vs, _ := st.Versions(d)
		for _, v := range vs {
			if !legacyID(v.ID) {
				continue
			}
			p, err := st.Read(d, v.ID)
			if err != nil {
				continue
			}
			dir := filepath.Join(st.Root, d)
			at := time.Unix(v.At, 0)
			id := IDOf(at)
			for st.exists(dir, id) {
				at = at.Add(time.Second)
				id = IDOf(at)
			}
			out, err := st.encode(d, id, p)
			if err == nil && writeAtomic(filepath.Join(dir, id+".cfg"), out) == nil {
				os.Remove(filepath.Join(dir, v.ID+".cfg"))
			}
		}
	}
}

// Prune deletes the oldest versions of a device so that keep are left (the newest ones); keep < 1 deletes nothing.  It returns how many went.
func (st *Store) Prune(name string, keep int) int {
	if keep < 1 {
		return 0
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	vs, err := st.Versions(name)
	if err != nil || len(vs) <= keep {
		return 0
	}
	d, err := st.devDir(name)
	if err != nil {
		return 0
	}
	n := 0
	for _, v := range vs[:len(vs)-keep] {
		if os.Remove(filepath.Join(d, v.ID+".cfg")) == nil {
			n++
		}
	}
	return n
}

// SetStatus records the result of a run.
func (st *Store) SetStatus(name string, s Status) error {
	d, err := st.devDir(name)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(s)
	return writeAtomic(filepath.Join(d, "status.json"), b)
}

// GetStatus is what SetStatus wrote (zero when nothing was).
func (st *Store) GetStatus(name string) Status {
	var s Status
	if d, err := st.devDir(name); err == nil {
		if b, err := os.ReadFile(filepath.Join(d, "status.json")); err == nil {
			json.Unmarshal(b, &s)
		}
	}
	return s
}

func (st *Store) ctl(name string) string { return filepath.Join(st.Root, "_cfgdir", name) }

// LoadSettings reads the settings; none yet is not an error.
func (st *Store) LoadSettings() (Settings, error) {
	var s Settings
	b, err := os.ReadFile(st.ctl("settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

func (st *Store) SaveSettings(s Settings) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	return writeAtomic(st.ctl("settings.json"), b)
}

// LoadCreds reads the sealed logins.
func (st *Store) LoadCreds() (map[string]Cred, error) {
	m := map[string]Cred{}
	b, err := os.ReadFile(st.ctl("creds.enc"))
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	p, err := st.S.Open(b, "creds")
	if err != nil {
		return nil, err
	}
	return m, json.Unmarshal(p, &m)
}

func (st *Store) SaveCreds(m map[string]Cred) error {
	p, _ := json.Marshal(m)
	b, err := st.S.Seal(p, "creds")
	if err != nil {
		return err
	}
	return writeAtomic(st.ctl("creds.enc"), b)
}

// Inventory cache: the last list indir gave, so the other nodes (and a restart while indir is down) know the devices.
func (st *Store) SaveInventory(ds []Device) error {
	b, _ := json.Marshal(ds)
	return writeAtomic(st.ctl("inventory.json"), b)
}

func (st *Store) LoadInventory() []Device {
	var ds []Device
	if b, err := os.ReadFile(st.ctl("inventory.json")); err == nil {
		json.Unmarshal(b, &ds)
	}
	return ds
}

// ConvertConfigs makes every stored configuration agree with Enc: sealed under the first key when it is on (a plain one is sealed, one
// under an older key is sealed again), plain when it is off.  A file that is right is left alone and one that cannot be opened is left as
// it is and reported at the end; running it again finishes the job.  Reading works for either kind, so nothing is unreadable meanwhile.
func (st *Store) ConvertConfigs() (done int, err error) {
	first := NewSealerKeys(st.S.keys[0])
	for _, d := range st.Devices() {
		vs, _ := st.Versions(d)
		for _, v := range vs {
			if legacyID(v.ID) {
				continue // Unseal's
			}
			path := filepath.Join(st.Root, d, v.ID+".cfg")
			b, rerr := os.ReadFile(path)
			if rerr != nil {
				continue
			}
			sealed := IsSealed(b)
			var plain []byte
			switch {
			case st.Enc && sealed:
				if _, oerr := first.Open(b, d+"/"+v.ID); oerr == nil {
					continue // under the first key already
				}
				plain, rerr = st.S.Open(b, d+"/"+v.ID)
			case st.Enc:
				plain = b
			case sealed:
				plain, rerr = st.S.Open(b, d+"/"+v.ID)
			default:
				continue
			}
			if rerr == nil {
				var out []byte
				if out, rerr = st.encode(d, v.ID, plain); rerr == nil {
					rerr = writeAtomic(path, out)
				}
			}
			if rerr != nil {
				if err == nil {
					err = fmt.Errorf("%s/%s: %w", d, v.ID, rerr)
				}
				continue
			}
			done++
		}
	}
	return done, err
}

// workers is how many devices are backed up at once, from the settings.
func (st *Store) workers() int {
	set, _ := st.LoadSettings()
	return set.Workers()
}
