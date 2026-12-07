package backup

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// The passphrase.  The operator may set one, and then the key that seals the backups comes from it and from nothing in the cluster's
// files.  The folder holds a salt and a verifier (an HMAC of a fixed text under the key), which let a node tell a right passphrase from a
// wrong one (the passphrase itself is kept apart, in pass.enc, see keepPassphrase).  Each node keeps the key it derived in its own state directory (mode 0600, never in the
// synced folder), so a restart does not stop the backups.  A node of the cluster takes the passphrase from the kept copy by itself; it is locked only when there is no copy that fits.

const (
	pbkdfIter     = 600000
	minPassphrase = 1
	keyCacheName  = "backup.key"
)

// ErrLocked: a passphrase is set, and this node has neither been given it nor can take it from the kept copy.
var ErrLocked = errors.New("locked: the logins are sealed with a passphrase that this node has not been given; enter it on the Backups page")

// KeyFile is _cfgdir/key.json.
type KeyFile struct {
	V        int    `json:"v"`
	Salt     string `json:"salt"`
	Verifier string `json:"verifier"`
	Iter     int    `json:"iter"`
}

func deriveKey(pass string, salt []byte, iter int) ([32]byte, error) {
	b, err := pbkdf2.Key(sha256.New, pass, salt, iter, 32)
	var k [32]byte
	copy(k[:], b)
	return k, err
}

func verifierOf(k [32]byte) string {
	m := hmac.New(sha256.New, k[:])
	m.Write([]byte("cfgdir-verify-v1"))
	return hex.EncodeToString(m.Sum(nil))
}

// Check says whether key is the one this file was made for.
func (kf *KeyFile) Check(k [32]byte) bool {
	want, err := hex.DecodeString(kf.Verifier)
	if err != nil {
		return false
	}
	got, _ := hex.DecodeString(verifierOf(k))
	return subtle.ConstantTimeCompare(want, got) == 1
}

// Key derives the key from a passphrase; ok is false for a wrong one.
func (kf *KeyFile) Key(pass string) (k [32]byte, ok bool) {
	salt, err := hex.DecodeString(kf.Salt)
	if err != nil || kf.Iter < 1000 {
		return k, false
	}
	k, err = deriveKey(pass, salt, kf.Iter)
	return k, err == nil && kf.Check(k)
}

// CheckPassphrase refuses an empty passphrase (one character is enough: it is the operator's choice).
func CheckPassphrase(p string) error {
	if utf8.RuneCountInString(p) < minPassphrase {
		return errors.New("the passphrase must not be empty")
	}
	if strings.TrimSpace(p) != p {
		return errors.New("the passphrase must not start or end with a space")
	}
	return nil
}

func newKeyFile(pass string) (*KeyFile, [32]byte, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, [32]byte{}, err
	}
	k, err := deriveKey(pass, salt, pbkdfIter)
	if err != nil {
		return nil, k, err
	}
	return &KeyFile{V: 1, Salt: hex.EncodeToString(salt), Verifier: verifierOf(k), Iter: pbkdfIter}, k, nil
}

func loadKeyFile(root string) (*KeyFile, error) {
	b, err := os.ReadFile(filepath.Join(root, "_cfgdir", "key.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var kf KeyFile
	if err := json.Unmarshal(b, &kf); err != nil || kf.V != 1 {
		return nil, errors.New("key.json is damaged")
	}
	return &kf, nil
}

// the key a node derived, kept in its own state directory
func (s *Service) cachePath() string { return filepath.Join(s.env.StateDir, keyCacheName) }

func (s *Service) cachedKey() (k [32]byte, ok bool) {
	if s.env.StateDir == "" {
		return k, false
	}
	b, err := os.ReadFile(s.cachePath())
	if err != nil {
		return k, false
	}
	d, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(d) != 32 {
		return k, false
	}
	copy(k[:], d)
	return k, true
}

func (s *Service) cacheKey(k [32]byte) error {
	if s.env.StateDir == "" {
		return errors.New("this node has no state directory to keep the key in")
	}
	if err := os.MkdirAll(s.env.StateDir, 0o700); err != nil {
		return err
	}
	tmp := s.cachePath() + ".tmp"
	if err := os.WriteFile(tmp, []byte(hex.EncodeToString(k[:])+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.cachePath())
}

// unlockedKey is this node's key for kf: the one it has kept, or else one made from the kept passphrase, which every node of the
// cluster can open (it is then kept too).  ok is false when neither fits, as just after a change whose copy has not arrived here.
func (s *Service) unlockedKey(root string, kf *KeyFile) (k [32]byte, ok bool) {
	if k, ok = s.cachedKey(); ok && kf.Check(k) {
		return k, true
	}
	p := s.keptPassphrase(root)
	if p == "" {
		return [32]byte{}, false
	}
	if k, ok = kf.Key(p); !ok {
		return [32]byte{}, false
	}
	_ = s.cacheKey(k) // not kept: it is made again the next time
	return k, true
}

// KeyState is what the pages show.
type KeyState struct {
	Mode       string `json:"mode"`       // "cluster" (no passphrase set) or "passphrase"
	Unlocked   bool   `json:"unlocked"`   // this node can open the backups
	Passphrase string `json:"passphrase"` // what the operator set, so that the page can show it (see keepPassphrase); empty when it is not kept
	Encrypt    bool   `json:"encrypt"`    // the stored configurations are sealed (SetEncrypt)
}

// The passphrase is also kept, sealed under the cluster secret, in _cfgdir/pass.enc, so that the page can show it again: the operator
// wants to read it, not only to type it.  It is no stronger than the cluster secret: whoever has that and the folder can read it.
func (s *Service) passPath(root string) string { return filepath.Join(root, "_cfgdir", "pass.enc") }

func (s *Service) keepPassphrase(root, pass string) {
	sl := NewSealerKeys(clusterKey(s.env.Secret()))
	if b, err := sl.Seal([]byte(pass), "pass"); err == nil {
		_ = writeAtomic(s.passPath(root), b)
	}
}

func (s *Service) keptPassphrase(root string) string {
	b, err := os.ReadFile(s.passPath(root))
	if err != nil {
		return ""
	}
	p, err := NewSealerKeys(clusterKey(s.env.Secret())).Open(b, "pass")
	if err != nil {
		return ""
	}
	return string(p)
}

func (s *Service) KeyState() (KeyState, error) {
	root := s.env.Root()
	if root == "" {
		return KeyState{}, ErrNoFolder
	}
	kf, err := loadKeyFile(root)
	if err != nil {
		return KeyState{}, err
	}
	if kf == nil {
		return KeyState{Mode: "cluster", Unlocked: true}, nil
	}
	_, ok := s.unlockedKey(root, kf)
	st := KeyState{Mode: "passphrase", Unlocked: ok}
	if set, err := (&Store{Root: root}).LoadSettings(); err == nil {
		st.Encrypt = set.EncryptConfigs
	}
	if p := s.keptPassphrase(root); p != "" {
		if _, right := kf.Key(p); right { // not one that was changed on another node since
			st.Passphrase = p
		}
	}
	return st, nil
}

// Unlock gives this node the passphrase.
func (s *Service) Unlock(pass string) error {
	root := s.env.Root()
	if root == "" {
		return ErrNoFolder
	}
	kf, err := loadKeyFile(root)
	if err != nil {
		return err
	}
	if kf == nil {
		return errors.New("no passphrase is set")
	}
	k, ok := kf.Key(pass)
	if !ok {
		return errors.New("that is not the passphrase")
	}
	s.keepPassphrase(root, pass)
	return s.cacheKey(k)
}

// SetPassphrase sets the first passphrase (old is ignored) or changes it (old is the current one), and seals everything again under
// the new key.  The new key file is written first and the files are sealed with the new key first and the old one as a fallback, so an
// interruption leaves everything readable; running it again finishes the job.  The other nodes are locked until given the new passphrase.
func (s *Service) SetPassphrase(old, pass string) error {
	if err := CheckPassphrase(pass); err != nil {
		return err
	}
	root := s.env.Root()
	if root == "" {
		return ErrNoFolder
	}
	kf, err := loadKeyFile(root)
	if err != nil {
		return err
	}
	if _, err := NewSealer(s.env.Secret()); err != nil {
		return err
	}
	prev := [][32]byte{clusterKey(s.env.Secret())} // files sealed before any passphrase
	if kf != nil {
		ok0, ok := kf.Key(old)
		if !ok {
			return errors.New("the current passphrase is not right")
		}
		prev = [][32]byte{ok0, clusterKey(s.env.Secret())}
	}
	nkf, nk, err := newKeyFile(pass)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(nkf)
	if err := writeAtomic(filepath.Join(root, "_cfgdir", "key.json"), b); err != nil {
		return err
	}
	if err := s.cacheKey(nk); err != nil {
		return err
	}
	s.keepPassphrase(root, pass)
	st := &Store{Root: root, S: NewSealerKeys(append([][32]byte{nk}, prev...)...)}
	if set, err := st.LoadSettings(); err == nil {
		st.Enc = set.EncryptConfigs
	}
	return st.Reseal()
}

// SetEncrypt turns encryption at rest of the configurations on or off for the cluster.  It needs a passphrase (the key is the
// passphrase's, never the cluster secret's) and a node that has been given it.  The setting is written first, so versions stored from then
// on are in the new form, and then what is stored is converted; an interruption leaves everything readable, and running it again finishes
// the job.  The passphrase is kept as before (sealed under the cluster secret, so the page shows it), which means that the cluster secret together with the synced folder opens the configurations.  It returns how many files were converted.
func (s *Service) SetEncrypt(on bool) (int, error) {
	root := s.env.Root()
	if root == "" {
		return 0, ErrNoFolder
	}
	kf, err := loadKeyFile(root)
	if err != nil {
		return 0, err
	}
	if kf == nil {
		return 0, errors.New("set a passphrase first: the configurations are sealed under it")
	}
	st, err := s.Store() // fails with ErrLocked on a node that has not been given the passphrase
	if err != nil {
		return 0, err
	}
	set, err := st.LoadSettings()
	if err != nil {
		return 0, err
	}
	if set.EncryptConfigs != on {
		set.EncryptConfigs = on
		if err := st.SaveSettings(set); err != nil {
			return 0, err
		}
	}
	st.Enc = on
	st.Unseal()
	n, err := st.ConvertConfigs()
	na, aerr := st.ConvertArchives()
	if err == nil {
		err = aerr
	}
	return n + na, err
}

// Reseal seals the logins, and the configurations when encryption at rest is on, again under the sealer's first key.  A file that is already under it is left alone.
func (st *Store) Reseal() error {
	first := NewSealerKeys(st.S.keys[0])
	var firstErr error
	redo := func(path, aad string) {
		b, err := os.ReadFile(path)
		if err != nil {
			return
		}
		if _, err := first.Open(b, aad); err == nil {
			return // already done
		}
		p, err := st.S.Open(b, aad)
		if err == nil {
			var nb []byte
			if nb, err = st.S.Seal(p, aad); err == nil {
				err = writeAtomic(path, nb)
			}
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	st.Unseal() // a version named by seconds (an earlier release) is brought up to date
	redo(st.ctl("creds.enc"), "creds")
	if _, err := st.ConvertConfigs(); err != nil && firstErr == nil {
		firstErr = err // sealed under the new key when encryption at rest is on, plain otherwise
	}
	if _, err := st.ConvertArchives(); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}
