package backup

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

// Env is what the service needs from the daemon; the daemon fills it, tests replace it.
type Env struct {
	Root       func() string   // the path of the synced folder on this node; "" when none is set up
	Secret     func() []byte   // the cluster secret
	Self       func() string   // this node's id
	Alive      func() []string // the ids of the nodes that are up, this one included
	KnownHosts string          // the ssh known_hosts of this node
	StateDir   string          // this node's own state directory (the passphrase key is kept here, never in the folder)
	Now        func() time.Time
}

// Service is the backup engine of one node.
type Service struct {
	env  Env
	coll *Collector

	mu      sync.Mutex
	running map[string]bool
	arching map[string]bool // devices whose database archive ArchiveNow is taking
	inv     []Device
	invErr  string
	invAt   time.Time
	cancel  context.CancelFunc
	unseal  sync.Once
}

func NewService(env Env) *Service {
	if env.Now == nil {
		env.Now = time.Now
	}
	return &Service{env: env, coll: NewCollector(env.KnownHosts), running: map[string]bool{}, arching: map[string]bool{}}
}

// SetCollector replaces the collector (tests).
func (s *Service) SetCollector(c *Collector) { s.coll = c }

var ErrNoFolder = errors.New("no backup folder: the root folder \"/\" is missing or paused: see Configure ▸ Folders")

// Store opens the folder.  With a passphrase set it needs this node's key (see unlockedKey; ErrLocked otherwise).
func (s *Service) Store() (*Store, error) {
	root := s.env.Root()
	if root == "" {
		return nil, ErrNoFolder
	}
	cl, err := NewSealer(s.env.Secret())
	if err != nil {
		return nil, err
	}
	kf, err := loadKeyFile(root)
	if err != nil {
		return nil, err
	}
	if kf == nil {
		return &Store{Root: root, S: cl}, nil // no passphrase: the configurations are never sealed
	}
	k, ok := s.unlockedKey(root, kf)
	if !ok {
		return nil, ErrLocked
	}
	st := &Store{Root: root, S: NewSealerKeys(k, cl.keys[0])} // the cluster key stays as a fallback for a file sealed before the passphrase was set
	if set, err := (&Store{Root: root}).LoadSettings(); err == nil {
		st.Enc = set.EncryptConfigs
	}
	return st, nil
}

// owner picks, by rendezvous hashing over the nodes that are up, the node that is to pull a device (key is the device's name) or, with the
// key "@inventory", the node that asks indir.  Every node gets the same answer from the same list of nodes, with no talk between them, and
// when a node goes down only its devices move.
func Owner(nodes []string, key string) string {
	best, bs := "", [32]byte{}
	for _, n := range nodes {
		h := sha256.Sum256([]byte(n + "\x00" + key))
		if best == "" || string(h[:]) > string(bs[:]) {
			best, bs = n, h
		}
	}
	return best
}

func (s *Service) nodes() []string {
	n := s.env.Alive()
	if len(n) == 0 {
		n = []string{s.env.Self()}
	}
	return n
}

func (s *Service) mine(key string) bool { return Owner(s.nodes(), key) == s.env.Self() }

// Start runs the loop until Stop.
func (s *Service) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		time.AfterFunc(20*time.Second, func() { s.Tick(ctx) }) // after the folder has had a moment to open and sync
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.Tick(ctx)
			}
		}
	}()
}

func (s *Service) Stop() {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
}

const invEvery = 10 * time.Minute

// Devices is the list this node knows: what indir last gave and the manual ones.
func (s *Service) Devices() []Device {
	st, err := s.Store()
	if err != nil {
		return nil
	}
	set, _ := st.LoadSettings()
	s.mu.Lock()
	inv := s.inv
	s.mu.Unlock()
	if inv == nil {
		inv = st.LoadInventory() // written by the node that asks indir
	}
	return mergeDevices(set, inv)
}

// mergeDevices applies the selection to the cached indir list; the cache already holds the selected indir devices.
func mergeDevices(set Settings, cached []Device) []Device {
	var in []indirDevice
	for _, d := range cached {
		if d.Source == "manual" {
			continue
		}
		in = append(in, indirDevice{Name: d.Name, Platform: d.Platform, Address: d.Address, Port: d.Port, Credential: d.Credential, Insecure: d.Insecure, Tags: d.Tags})
	}
	all := set
	all.All = true // the cache is already selected
	all.Tag = ""
	return Select(all, in)
}

// refresh asks indir (on the node that owns that job) and caches the answer in the folder for the others.
func (s *Service) refresh(ctx context.Context, st *Store, set Settings) {
	if set.IndirURL == "" {
		return
	}
	s.mu.Lock()
	due := s.env.Now().Sub(s.invAt) >= invEvery
	s.mu.Unlock()
	if !due || !s.mine("@inventory") {
		return
	}
	creds, err := st.LoadCreds()
	var devs []Device
	if err == nil {
		var in []indirDevice
		in, err = FetchInventory(ctx, set, creds["@indir"].Token)
		if err == nil {
			selected := Select(Settings{Tag: set.Tag, All: set.All, Exclude: set.Exclude}, in)
			devs = selected
		}
	}
	s.mu.Lock()
	s.invAt = s.env.Now()
	if err != nil {
		s.invErr = err.Error()
		s.mu.Unlock()
		return
	}
	s.invErr, s.inv = "", devs
	s.mu.Unlock()
	_ = st.SaveInventory(devs)
}

// InventoryError is why the last ask of indir failed ("" when it did not).
func (s *Service) InventoryError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.invErr
}

// Tick does one round: ask indir if due, then pull every device of this node that is due.
func (s *Service) Tick(ctx context.Context) {
	st, err := s.Store()
	if err != nil {
		return
	}
	set, err := st.LoadSettings()
	if err != nil {
		return
	}
	s.unseal.Do(st.Unseal)
	s.refresh(ctx, st, set)
	now := s.env.Now()
	var wg sync.WaitGroup
	sem := make(chan struct{}, set.Workers())
	for _, d := range s.Devices() {
		if !s.mine(d.Name) {
			continue
		}
		// the schedule is the scheduler's task "Back up the devices" (RunMine); here only a device that was never tried (indir has just sent
		// it) is done at once, and one that failed is tried again after an hour
		stt := st.GetStatus(d.Name)
		if stt.At != 0 && (stt.OK || now.Sub(time.Unix(stt.At, 0)) < time.Hour) {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(d Device) {
			defer wg.Done()
			defer func() { <-sem }()
			s.Run(ctx, st, d)
		}(d)
	}
	wg.Wait()
}

// Result is the outcome of one run.
type Result struct {
	Device  string `json:"device"`
	OK      bool   `json:"ok"`
	Changed bool   `json:"changed"`
	Version string `json:"version,omitempty"`
	Err     string `json:"err,omitempty"`
}

// Run pulls one device now and stores the result.  A run already going for the device is not doubled.  The database archive of a platform
// that has one is not taken here (it takes long): the scheduled run does it when due, RunNow and ArchiveNow in the background.
func (s *Service) Run(ctx context.Context, st *Store, d Device) Result {
	return s.run(ctx, st, d, false)
}

func (s *Service) run(ctx context.Context, st *Store, d Device, archive bool) Result {
	s.mu.Lock()
	if s.running[d.Name] {
		s.mu.Unlock()
		return Result{Device: d.Name, Err: "a backup of this device is already running"}
	}
	s.running[d.Name] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.running, d.Name); s.mu.Unlock() }()

	res := Result{Device: d.Name}
	now := s.env.Now()
	prev := st.GetStatus(d.Name)
	stt := Status{At: now.Unix(), Node: s.env.Self(), ArcAt: prev.ArcAt, ArcErr: prev.ArcErr, OKAt: prev.OKAt}
	if prev.OK {
		stt.OKAt = prev.At
	} else if stt.OKAt == 0 {
		if stt.First = prev.First; stt.First == 0 {
			stt.First = stt.At
		}
	}
	creds, err := st.LoadCreds()
	set, _ := st.LoadSettings()
	d.NoRecords = set.InfobloxNoRecords
	var plain []byte
	if err == nil {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		plain, err = s.coll.Collect(cctx, d, creds[d.Credential])
		cancel()
	}
	if err == nil {
		var v Version
		var changed bool
		if v, changed, err = st.Add(d.Name, plain, now); err == nil {
			res.OK, res.Changed, res.Version = true, changed, v.ID
			stt.OK, stt.Hash, stt.Bytes = true, v.Hash, len(plain)
			stt.OKAt, stt.First = 0, 0
			if set.Keep > 0 {
				st.Prune(d.Name, set.Keep) // the oldest go as a new one comes
			}
		}
	}
	if err == nil && archive && hasArchive(d.Platform) && set.archiveEvery() > 0 && st.ArchiveDue(d.Name, set.archiveEvery(), now) {
		s.takeArchive(ctx, st, d, creds[d.Credential], set, &stt)
	}
	if err != nil {
		res.Err = err.Error()
		stt.Err = res.Err
	}
	if werr := st.SetStatus(d.Name, stt); werr != nil && res.Err == "" {
		res.Err = "the result could not be saved: " + werr.Error()
	}
	return res
}

// platforms with a database archive, and the kind of file it is
func archiveExtOf(platform string) string {
	switch strings.ToLower(platform) {
	case "infoblox":
		return ".tar.gz"
	case "technitium":
		return ".zip"
	}
	return ""
}

func hasArchive(platform string) bool { return archiveExtOf(platform) != "" }

// takeArchive takes the device's database archive and stores it, recording the outcome in stt.  It is its own try: a failed archive
// does not make the text backup that was just taken a failure.
func (s *Service) takeArchive(ctx context.Context, st *Store, d Device, cr Cred, set Settings, stt *Status) {
	stt.ArcAt = s.env.Now().Unix()
	actx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	pr, pw := io.Pipe()
	go func() {
		_, err := s.coll.Archive(actx, d, cr, pw)
		pw.CloseWithError(err) // nil: a normal end
	}()
	_, _, err := st.AddArchive(d.Name, pr, s.env.Now(), archiveExtOf(d.Platform))
	pr.CloseWithError(err) // the download stops if storing it failed
	if err != nil {
		stt.ArcErr = err.Error()
		return
	}
	stt.ArcErr = ""
	st.PruneArchives(d.Name, set.archiveKeep())
}

// ArchiveNow takes the database archive of one device in the background, on this node, and returns at once; the outcome shows in the
// device's status.  It is refused for a device with no archive, and while another run of the device is going.
func (s *Service) ArchiveNow(name string) error {
	st, err := s.Store()
	if err != nil {
		return err
	}
	var dev *Device
	for _, d := range s.Devices() {
		if d.Name == name {
			d := d
			dev = &d
		}
	}
	if dev == nil || !hasArchive(dev.Platform) {
		return fmt.Errorf("%q has no database archive", name)
	}
	s.mu.Lock()
	if s.running[name] {
		s.mu.Unlock()
		return errors.New("a backup of this device is already running")
	}
	s.running[name], s.arching[name] = true, true
	s.mu.Unlock()
	go func() {
		defer func() { s.mu.Lock(); delete(s.running, name); delete(s.arching, name); s.mu.Unlock() }()
		creds, err := st.LoadCreds()
		set, _ := st.LoadSettings()
		stt := st.GetStatus(name)
		if err != nil {
			stt.ArcAt, stt.ArcErr = s.env.Now().Unix(), err.Error()
		} else {
			s.takeArchive(context.Background(), st, *dev, creds[dev.Credential], set, &stt)
		}
		st.SetStatus(name, stt)
	}()
	return nil
}

// Archiving says whether this node is taking the device's database archive for a person.
func (s *Service) Archiving(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.arching[name]
}

// RunNow pulls the named devices (all when none is named) on this node, whoever owns them: a person asked.
func (s *Service) RunNow(ctx context.Context, names []string) ([]Result, error) {
	st, err := s.Store()
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	set, _ := st.LoadSettings()
	var res []Result
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, st.workers())
	for _, d := range s.Devices() {
		if len(want) > 0 && !want[d.Name] {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(d Device) {
			defer wg.Done()
			defer func() { <-sem }()
			r := s.Run(ctx, st, d)
			// the database archive too, unless it is set to never.  It takes long, so the answer does not wait for it: a failure
			// shows in the device's status.
			if r.OK && hasArchive(d.Platform) && set.archiveEvery() > 0 {
				_ = s.ArchiveNow(d.Name) // refused only while another run of this device is going
			}
			mu.Lock()
			res = append(res, r)
			mu.Unlock()
		}(d)
	}
	wg.Wait()
	sort.Slice(res, func(i, j int) bool { return res[i].Device < res[j].Device })
	if len(res) == 0 && len(want) > 0 {
		return nil, fmt.Errorf("no such device to back up")
	}
	return res, nil
}

// RunMine backs up now every device that this node pulls (the scheduler's task "Back up the devices" runs it on each node), and says how it went.
func (s *Service) RunMine(ctx context.Context) (string, error) {
	st, err := s.Store()
	if err != nil {
		return "", err
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, st.workers())
	var res []Result
	for _, d := range s.Devices() {
		if !s.mine(d.Name) {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(d Device) {
			defer wg.Done()
			defer func() { <-sem }()
			r := s.run(ctx, st, d, true) // the scheduled run takes an archive that is due
			mu.Lock()
			res = append(res, r)
			mu.Unlock()
		}(d)
	}
	wg.Wait()
	sort.Slice(res, func(i, j int) bool { return res[i].Device < res[j].Device })
	var bad []string
	changed := 0
	for _, r := range res {
		if !r.OK {
			bad = append(bad, r.Device+": "+r.Err)
		} else if r.Changed {
			changed++
		}
	}
	sum := fmt.Sprintf("%d devices, %d changed", len(res), changed)
	if len(bad) > 0 {
		return sum, fmt.Errorf("%s; %d failed: %s", sum, len(bad), strings.Join(bad, "; "))
	}
	return sum, nil
}

// Health is how the last backup of one device went, for the alert.
type Health struct {
	Device string
	Bad    bool
	Err    string
	Good   time.Time // the last backup that worked, or the first try when none has
	Never  bool      // none has
}

// known opens the folder for what is never sealed (the settings, the list of devices, how each went), so that a node which waits for the
// passphrase, and backs nothing up, still knows what it should have done.
func (s *Service) known() (*Store, []Device) {
	root := s.env.Root()
	if root == "" {
		return nil, nil
	}
	st := &Store{Root: root}
	set, err := st.LoadSettings()
	if err != nil {
		return nil, nil
	}
	s.mu.Lock()
	inv := s.inv
	s.mu.Unlock()
	if inv == nil {
		inv = st.LoadInventory()
	}
	return st, mergeDevices(set, inv)
}

// InventoryHealth is whether the list of devices comes from indir, for the alert.  ask is false on a node that does not ask for it.
func (s *Service) InventoryHealth() (ask bool, msg string) {
	st, _ := s.known()
	if st == nil {
		return false, ""
	}
	if set, err := st.LoadSettings(); err != nil || set.IndirURL == "" || !s.mine("@inventory") {
		return false, ""
	}
	if _, err := s.Store(); err != nil {
		return true, err.Error()
	}
	return true, s.InventoryError()
}

// DeviceHealth is the outcome of the last try for each device that this node owns and has tried.  A device never tried is left out, and
// so is one that is no longer selected.
func (s *Service) DeviceHealth() []Health {
	st, devs := s.known()
	var out []Health
	for _, d := range devs {
		if !s.mine(d.Name) {
			continue
		}
		if stt := st.GetStatus(d.Name); stt.At != 0 {
			h := Health{Device: d.Name, Bad: !stt.OK, Err: stt.Err}
			if stt.OK && stt.ArcErr != "" {
				h.Bad, h.Err = true, "the database archive: "+stt.ArcErr
			}
			good := stt.At
			if !stt.OK {
				if good = stt.OKAt; good == 0 { // a result from before v75 does not say: its newest version is from a backup that worked
					if vs, _ := st.Versions(d.Name); len(vs) > 0 {
						good = vs[len(vs)-1].At
					}
				}
				if good == 0 {
					h.Never = true
					if good = stt.First; good == 0 {
						good = stt.At
					}
				}
			}
			h.Good = time.Unix(good, 0)
			out = append(out, h)
		}
	}
	return out
}

// Info is one row of the device list.
type Info struct {
	Device
	Versions   int    `json:"versions"`
	LastChange int64  `json:"last_change"` // when the newest version was first seen
	Latest     string `json:"latest,omitempty"`
	Status     Status `json:"status"`
	Owner      string `json:"owner,omitempty"`
	Archives   int    `json:"archives,omitempty"` // database archives kept (Infoblox)
}

// Overview lists every device that is backed up or has been, with its newest version and last run.
func (s *Service) Overview() ([]Info, error) {
	st, err := s.Store()
	if err != nil {
		return nil, err
	}
	have := map[string]Device{}
	for _, d := range s.Devices() {
		have[d.Name] = d
	}
	for _, n := range st.Devices() { // a device no longer selected keeps its history
		if _, ok := have[n]; !ok {
			have[n] = Device{Name: n, Source: "removed"}
		}
	}
	out := []Info{} // not null: the page lists them
	nodes := s.nodes()
	for n, d := range have {
		vs, _ := st.Versions(n)
		in := Info{Device: d, Versions: len(vs), Status: st.GetStatus(n), Owner: Owner(nodes, n), Archives: len(st.Archives(n))}
		if len(vs) > 0 {
			in.LastChange, in.Latest = vs[len(vs)-1].At, vs[len(vs)-1].ID
		}
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Prune is not offered: a version is never deleted by this program.  Old ones are removed by the file sync's own trash rules or by hand.

// Svc is the service of this node (nil until the daemon has started it).
var Svc *Service
