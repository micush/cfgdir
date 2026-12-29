package backup

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Settings are the same on every node (they live in the synced folder).
type Settings struct {
	IndirURL      string   `json:"indir_url,omitempty"`      // host or https URL of an indir MCP endpoint; empty: no indir
	IndirInsecure bool     `json:"indir_insecure,omitempty"` // do not check indir's certificate
	Tag           string   `json:"tag,omitempty"`            // a device of indir with this tag is backed up; default "backup"
	All           bool     `json:"all,omitempty"`            // every device whose platform has a collector, tag or not
	IntervalHours int      `json:"interval_hours,omitempty"` // 0: 24
	Manual        []Device `json:"manual,omitempty"`         // devices that are not in indir
	Exclude       []string `json:"exclude,omitempty"`        // device names never backed up
	Parallel      int      `json:"parallel,omitempty"`       // how many devices a node backs up at the same time; 0: DefaultParallel
	Keep          int      `json:"keep,omitempty"`
	// Infoblox: the text export lists the DNS records unless InfobloxNoRecords; the database archive is taken every ArchiveDays days
	// (0: 7, -1: never) and the newest ArchiveKeep are kept (0: 4).
	InfobloxNoRecords bool `json:"infoblox_no_records,omitempty"`
	ArchiveDays       int  `json:"archive_days,omitempty"`
	ArchiveKeep       int  `json:"archive_keep,omitempty"` // how many backups of a device are kept (the newest); 0: all
	// EncryptConfigs seals the stored configurations (not only the logins) under the passphrase's key.  It is changed only by
	// Service.SetEncrypt, which also converts what is stored, and needs a passphrase.
	EncryptConfigs bool `json:"encrypt_configs,omitempty"`
}

func (s Settings) tag() string {
	if s.Tag == "" {
		return "backup"
	}
	return s.Tag
}

func (s Settings) interval() time.Duration {
	if s.IntervalHours <= 0 {
		return 24 * time.Hour
	}
	return time.Duration(s.IntervalHours) * time.Hour
}

// Device is one thing to back up.
type Device struct {
	Name       string   `json:"name"`
	Platform   string   `json:"platform"`
	Address    string   `json:"address"`
	Port       int      `json:"port,omitempty"`
	Credential string   `json:"credential,omitempty"` // the login's name (the key into the sealed logins)
	Insecure   bool     `json:"insecure,omitempty"`   // do not check the host key / certificate
	Tags       []string `json:"tags,omitempty"`
	Source     string   `json:"source,omitempty"` // "indir" or "manual"
	NoRecords  bool     `json:"-"`                // set for a run from Settings.InfobloxNoRecords: leave the DNS records out of the Infoblox export
}

// Cred is a login.  Token is an SSH private key (PEM) or an API token, as in netdir.
type Cred struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Token    string `json:"token,omitempty"`
	// Enable is the enable password of a switch whose login does not start privileged (enable.go: ios, iosxe and eos).
	Enable string `json:"enable_password,omitempty"`
}

// archiveEvery is how often a database archive is taken; 0 for never.
func (s Settings) archiveEvery() time.Duration {
	switch {
	case s.ArchiveDays < 0:
		return 0
	case s.ArchiveDays == 0:
		return 7 * 24 * time.Hour
	}
	return time.Duration(s.ArchiveDays) * 24 * time.Hour
}

func (s Settings) archiveKeep() int {
	if s.ArchiveKeep < 1 {
		return 4
	}
	return s.ArchiveKeep
}

// Status is the last run for a device.
type Status struct {
	ArcAt  int64  `json:"arc_at,omitempty"`  // the last try at the database archive
	ArcErr string `json:"arc_err,omitempty"` // and why it failed
	At     int64  `json:"at"`
	OK     bool   `json:"ok"`
	OKAt   int64  `json:"ok_at,omitempty"` // when the last one worked, while the last try did not
	First  int64  `json:"first,omitempty"` // the first try, while none has worked
	Err    string `json:"err,omitempty"`
	Node   string `json:"node,omitempty"`
	Hash   string `json:"hash,omitempty"`  // of what was pulled
	Bytes  int    `json:"bytes,omitempty"` // size of what was pulled
}

// Version is one stored configuration.
type Version struct {
	ID    string `json:"id"` // "2026-12-05-163857" (before v29 "<unix>-<hash12>")
	At    int64  `json:"at"`
	Hash  string `json:"hash"`
	Bytes int64  `json:"bytes"` // of the configuration (not of the file, which is longer when it is sealed)
}

var nameRE = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var badName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// SafeName makes a device name usable as a folder name.  Two names that differ only in what is replaced are told apart by the caller.
func SafeName(n string) string {
	n = strings.Trim(badName.ReplaceAllString(strings.TrimSpace(n), "_"), ".")
	if len(n) > 64 {
		n = n[:64]
	}
	return n
}

// A version is named for the time it was first seen, 2026-12-05-163857 (the time of the node that took it).  Releases before v29 named it
// by the seconds since 1970 and the hash, 1796513923-01ce0b13a8e0; those are renamed when a node first runs and are still read.
var idRE = regexp.MustCompile(`^(?:[0-9]{4}-[0-9]{2}-[0-9]{2}-[0-9]{6}|[0-9]{10}-[0-9a-f]{12})$`)

// ValidID says whether s is a version id (it is used in a path, so nothing else may pass).
func ValidID(s string) bool { return idRE.MatchString(s) }

const idLayout = "2006-01-02-150405"

func legacyID(id string) bool { return len(id) == 23 }

// IDOf is the id of a version taken at t.
func IDOf(t time.Time) string { return t.Format(idLayout) }

// IDTime is the time a version id stands for, in seconds since 1970.
func IDTime(id string) int64 {
	if legacyID(id) {
		var at int64
		fmt.Sscanf(id[:10], "%d", &at)
		return at
	}
	t, err := time.ParseInLocation(idLayout, id, time.Local)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// DefaultParallel is how many devices a node backs up at once unless the settings say otherwise; MaxParallel is the most they may say.
const (
	DefaultParallel = 8
	MaxParallel     = 64
)

// Workers is how many devices are backed up at the same time.
func (s Settings) Workers() int {
	if s.Parallel < 1 {
		return DefaultParallel
	}
	if s.Parallel > MaxParallel {
		return MaxParallel
	}
	return s.Parallel
}
