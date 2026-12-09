package backup

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// cliCommands are the platforms whose full configuration is one command over SSH.
var cliCommands = map[string]string{
	"iosxe":      "show running-config",
	"ios":        "show running-config",
	"nxos":       "show running-config",
	"eos":        "show running-config",
	"aoscx":      "show running-config",
	"junos":      "show configuration",
	"fortios":    "",                            // by the API, see fortios
	"panos":      "",                            // by the API, see panos
	"bigip":      "tmsh -q show running-config", // over SSH, see bigip (a login whose shell is tmsh takes it without the "tmsh -q")
	"technitium": "",                            // by the HTTP API, see technitium.go
	"infoblox":   "",                            // by the WAPI, see infoblox.go: a readable export of the objects, and the database archive separately
}

// Supported says whether a platform has a collector.
func Supported(platform string) bool { _, ok := cliCommands[strings.ToLower(platform)]; return ok }

// Platforms lists them, for the pages.
func Platforms() []string {
	var out []string
	for p := range cliCommands {
		out = append(out, p)
	}
	sortStrings(out)
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// Collector pulls the full, unfiltered configuration of one device.
type Collector struct {
	KnownHosts string // the ssh known_hosts file of this node
	SSH        func(ctx context.Context, t SSHTarget, command string) (string, string, error)
	HTTP       func(insecure bool) *http.Client
}

// NewCollector is the collector with the real ssh and HTTP.
func NewCollector(knownHosts string) *Collector {
	c := &Collector{KnownHosts: knownHosts, SSH: SSHRun}
	c.HTTP = func(insecure bool) *http.Client {
		tr := &http.Transport{
			Proxy:               nil,
			DialContext:         (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
			TLSClientConfig:     &tls.Config{InsecureSkipVerify: insecure, MinVersion: tls.VersionTLS12}, //nolint:gosec // the device's own "insecure" choice, as in indir and netdir
			TLSHandshakeTimeout: 15 * time.Second,
			DisableKeepAlives:   true,
		}
		return &http.Client{Transport: tr, Timeout: 3 * time.Minute}
	}
	return c
}

var hostRE = regexp.MustCompile(`^[A-Za-z0-9._:\[\]-]{1,253}$`)

// Collect returns the configuration.
func (c *Collector) Collect(ctx context.Context, d Device, cr Cred) ([]byte, error) {
	if !hostRE.MatchString(d.Address) || strings.HasPrefix(d.Address, "-") {
		return nil, fmt.Errorf("%q is not a host name or an address", d.Address)
	}
	p := strings.ToLower(d.Platform)
	cmd, ok := cliCommands[p]
	if !ok {
		return nil, fmt.Errorf("no collector for platform %q", d.Platform)
	}
	var out []byte
	var err error
	switch p {
	case "fortios":
		out, err = c.fortios(ctx, d, cr)
	case "panos":
		out, err = c.panos(ctx, d, cr)
	case "bigip":
		out, err = c.bigip(ctx, d, cr)
	case "technitium":
		out, err = c.technitium(ctx, d, cr)
	case "infoblox":
		out, err = c.infoblox(ctx, d, cr, d.NoRecords)
	default:
		out, err = c.cli(ctx, d, cr, cmd)
	}
	if err != nil {
		return nil, err
	}
	return out, checkConfig(p, out)
}

var endLine = regexp.MustCompile(`(?m)^end[ \t\r]*$`)

// checkConfig refuses an answer that is an error message and not a configuration: storing it would bury the last good version.
func checkConfig(platform string, b []byte) error {
	s := strings.TrimSpace(string(b))
	if len(s) < 40 {
		return fmt.Errorf("the answer is too short to be a configuration (%d bytes): %.80q", len(s), s)
	}
	first := s
	if i := strings.IndexByte(s, '\n'); i > 0 {
		first = s[:i]
	}
	if strings.HasPrefix(first, "% ") || strings.HasPrefix(first, "Error") || strings.Contains(first, "Invalid input") {
		return fmt.Errorf("the device refused: %.120q", first)
	}
	switch platform {
	case "ios", "iosxe", "eos": // a whole configuration has the line "end": without it the answer was cut off
		if !endLine.MatchString(s) {
			if len(s) < 300 && strings.Contains(s, "% Invalid input") { // under a "^" marker, so not on the first line
				return errors.New("the device refused the command: a login that starts at \">\" needs an enable password")
			}
			return fmt.Errorf("the answer is cut off (%d bytes, no \"end\" line)", len(s))
		}
	case "panos": // the API answers errors as <response status="error">, and a login page as HTML
		if !strings.Contains(s, "<config") || strings.Contains(first, `status="error"`) {
			return fmt.Errorf("the answer is not a configuration: %.120q", s)
		}
	case "technitium":
		if !strings.Contains(s, "### settings\n") {
			return fmt.Errorf("the answer is not a Technitium export: %.120q", s)
		}
	case "infoblox":
		if !strings.Contains(s, "### grid\n") {
			return fmt.Errorf("the answer is not an Infoblox export: %.120q", s)
		}
	case "bigip": // tmsh's own refusals
		if strings.HasPrefix(first, "Syntax Error") || strings.HasPrefix(first, "Unexpected Error") || strings.Contains(first, "command not found") || strings.HasPrefix(first, "01") && strings.Contains(first, ":") {
			return fmt.Errorf("the device refused: %.120q", first)
		}
	}
	return nil
}

func (c *Collector) cli(ctx context.Context, d Device, cr Cred, command string) ([]byte, error) {
	if cr.Username == "" {
		return nil, errors.New("no login: set the credential " + strconv.Quote(d.Credential) + " (a user name and a password or SSH key)")
	}
	if strings.HasPrefix(cr.Username, "-") || !regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._@\\-]{0,63}$`).MatchString(cr.Username) {
		return nil, fmt.Errorf("%q is not a user name", cr.Username)
	}
	port := d.Port
	if port == 0 {
		port = 22
	}
	t := SSHTarget{Host: d.Address, Port: port, User: cr.Username, Pass: cr.Password, Insecure: d.Insecure, KnownHosts: c.KnownHosts}
	if strings.Contains(cr.Token, "PRIVATE KEY") {
		t.Key = cr.Token
	}
	platform := strings.ToLower(d.Platform)
	// Cisco IOS ends the session when it is told there is no more input, even while it is still "Building configuration..."
	t.HoldInput = platform == "ios" || platform == "iosxe"
	if enablePlatforms[platform] {
		t.Enable = cr.Enable
	}
	so, se, err := c.SSH(ctx, t, command)
	if ctx.Err() != nil {
		return nil, fmt.Errorf("ssh: out of time before the whole configuration had arrived (%d bytes had)", len(so))
	}
	if err != nil && strings.TrimSpace(so) == "" {
		return nil, sshErr(se, err)
	}
	return []byte(so), nil
}

func sshErr(stderr string, err error) error {
	for _, l := range strings.Split(strings.ReplaceAll(stderr, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "Warning: Permanently added") {
			return fmt.Errorf("ssh: %s", l)
		}
	}
	return fmt.Errorf("ssh: %v", err)
}

// fortios asks for the full backup as System ▸ Configuration ▸ Backup does: scope global is every VDOM in one file.  The credential's
// token is the REST API key.  Older releases answer a GET; 7.4 and later want a POST.
func (c *Collector) fortios(ctx context.Context, d Device, cr Cred) ([]byte, error) {
	if cr.Token == "" {
		return nil, errors.New("FortiOS needs a REST API key as the credential's token")
	}
	port := d.Port
	if port == 0 {
		port = 443
	}
	base := "https://" + net.JoinHostPort(strings.Trim(d.Address, "[]"), strconv.Itoa(port))
	do := func(method string, body io.Reader, path string) (int, []byte, error) {
		rq, err := http.NewRequestWithContext(ctx, method, base+path, body)
		if err != nil {
			return 0, nil, err
		}
		rq.Header.Set("Authorization", "Bearer "+cr.Token)
		rq.Header.Set("Accept", "*/*")
		if body != nil {
			rq.Header.Set("Content-Type", "application/json")
		}
		rs, err := c.HTTP(d.Insecure).Do(rq)
		if err != nil {
			return 0, nil, err
		}
		defer rs.Body.Close()
		b, err := io.ReadAll(io.LimitReader(rs.Body, 256<<20))
		return rs.StatusCode, b, err
	}
	q := "/api/v2/monitor/system/config/backup?" + url.Values{"scope": {"global"}}.Encode()
	code, b, err := do(http.MethodGet, nil, q)
	if err == nil && (code == http.StatusMethodNotAllowed || code == http.StatusNotFound) {
		code, b, err = do(http.MethodPost, strings.NewReader(`{"destination":"file","scope":"global"}`), "/api/v2/monitor/system/config/backup")
	}
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("fortios answered %d: %.120q", code, strings.TrimSpace(string(b)))
	}
	return b, nil
}

// SSHTarget is one ssh login.
type SSHTarget struct {
	Host       string
	Port       int
	User       string
	Pass       string
	Key        string // PEM
	Insecure   bool
	KnownHosts string
	HoldInput  bool   // keep the input open until the device ends the session
	Enable     string // not empty: an interactive session that enables first (enable.go)
}

var errNoSSH = errors.New("ssh is not installed on this node: install the OpenSSH client (openssh-clients, or openssh-client on Debian)")

// SSHRun runs one command through the OpenSSH client, as netdir does, because the program is standard library only.  A password goes to
// ssh through SSH_ASKPASS and never on a command line; a key is written to a private temporary file.  The host key is learned the first
// time and checked after that, unless the device is marked insecure.
func SSHRun(ctx context.Context, t SSHTarget, command string) (string, string, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
	}
	work, err := os.MkdirTemp("", "cfgdir-ssh-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(work)
	args := []string{"-T", "-o", "ConnectTimeout=15", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=4", "-o", "LogLevel=ERROR"}
	if t.Insecure || t.KnownHosts == "" {
		args = append(args, "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null")
	} else {
		_ = os.MkdirAll(filepath.Dir(t.KnownHosts), 0o700)
		args = append(args, "-o", "StrictHostKeyChecking=accept-new", "-o", "UserKnownHostsFile="+t.KnownHosts)
	}
	// network operating systems that only know old algorithms are common; these are offered after the modern ones, not instead
	args = append(args, "-o", "KexAlgorithms=+diffie-hellman-group14-sha1", "-o", "HostKeyAlgorithms=+ssh-rsa", "-o", "PubkeyAcceptedAlgorithms=+ssh-rsa")
	env := os.Environ()
	switch {
	case t.Key != "":
		kf := filepath.Join(work, "id")
		if err := os.WriteFile(kf, []byte(strings.TrimSpace(t.Key)+"\n"), 0o600); err != nil {
			return "", "", err
		}
		args = append(args, "-o", "BatchMode=yes", "-o", "IdentityFile="+kf, "-o", "IdentitiesOnly=yes", "-o", "PasswordAuthentication=no")
	case t.Pass != "":
		ap := filepath.Join(work, "askpass.sh")
		if err := os.WriteFile(ap, []byte("#!/bin/sh\nprintf '%s\\n' \"$CFGDIR_SSH_ASKPASS_VALUE\"\n"), 0o700); err != nil {
			return "", "", err
		}
		args = append(args, "-o", "BatchMode=no", "-o", "PubkeyAuthentication=no", "-o", "PreferredAuthentications=password,keyboard-interactive", "-o", "NumberOfPasswordPrompts=1")
		env = append(env, "SSH_ASKPASS="+ap, "SSH_ASKPASS_REQUIRE=force", "DISPLAY=none:0", "CFGDIR_SSH_ASKPASS_VALUE="+t.Pass)
	default:
		args = append(args, "-o", "BatchMode=yes")
	}
	bin := os.Getenv("CFGDIR_SSH")
	if bin == "" {
		bin = "ssh"
	}
	args = append(args, "-p", strconv.Itoa(t.Port), "-l", t.User)
	if t.Enable != "" {
		args[0] = "-tt" // in place of -T: the switch's own prompt, on a terminal
		so, se, err := sshEnable(ctx, bin, append(args, "--", t.Host), env, t.Enable, command)
		hide := func(s string) string {
			if t.Pass != "" {
				s = strings.ReplaceAll(s, t.Pass, "***")
			}
			return s
		}
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return "", "", errNoSSH
		}
		if err != nil { // a switch's refusal may repeat what it was sent
			err = errors.New(strings.ReplaceAll(hide(err.Error()), t.Enable, "***"))
			se = strings.ReplaceAll(hide(se), t.Enable, "***")
		}
		return hide(so), se, err
	}
	args = append(args, "--", t.Host, command)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if t.HoldInput {
		if _, err := cmd.StdinPipe(); err != nil { // never written to; Wait closes it once ssh has gone
			return "", "", err
		}
	}
	err = cmd.Run()
	so, se := out.String(), errb.String()
	if t.Pass != "" {
		so, se = strings.ReplaceAll(so, t.Pass, "***"), strings.ReplaceAll(se, t.Pass, "***")
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return "", "", errNoSSH
	}
	return so, se, err
}

// bigip is "tmsh show running-config": the whole configuration in tmsh's own text, as list prints it.  A login whose shell is tmsh
// does not know the word tmsh and wants the command alone, so when the first form is refused the second is asked.  Nothing is
// changed on the device: both are read-only.
func (c *Collector) bigip(ctx context.Context, d Device, cr Cred) ([]byte, error) {
	var last error
	for _, cmd := range []string{"tmsh -q show running-config", "show running-config"} {
		out, err := c.cli(ctx, d, cr, cmd)
		if err == nil {
			err = checkConfig("bigip", out)
		}
		if err == nil {
			return out, nil
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	return nil, last
}

var panKeyRE = regexp.MustCompile(`<key>([^<]+)</key>`)

// panos exports the running configuration (XML) through the XML API, as Device ▸ Setup ▸ Operations ▸ Export named configuration
// snapshot does for the running one.  The credential's token is the API key, sent in the X-PAN-KEY header and never in a URL.  Without
// a token but with a user name and a password the key is asked for (a POST: the password is in the body) and used for this run only.
func (c *Collector) panos(ctx context.Context, d Device, cr Cred) ([]byte, error) {
	port := d.Port
	if port == 0 {
		port = 443
	}
	base := "https://" + net.JoinHostPort(strings.Trim(d.Address, "[]"), strconv.Itoa(port))
	cl := c.HTTP(d.Insecure)
	key := cr.Token
	if key == "" {
		if cr.Username == "" || cr.Password == "" {
			return nil, errors.New("PAN-OS needs an API key as the credential's token, or a user name and a password")
		}
		form := url.Values{"type": {"keygen"}, "user": {cr.Username}, "password": {cr.Password}}.Encode()
		rq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/", strings.NewReader(form))
		if err != nil {
			return nil, err
		}
		rq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rs, err := cl.Do(rq)
		if err != nil {
			return nil, err
		}
		b, _ := io.ReadAll(io.LimitReader(rs.Body, 1<<20))
		rs.Body.Close()
		m := panKeyRE.FindSubmatch(b)
		if rs.StatusCode != http.StatusOK || m == nil {
			return nil, fmt.Errorf("PAN-OS gave no API key (%d): %.120q", rs.StatusCode, strings.TrimSpace(string(b)))
		}
		key = string(m[1])
	}
	rq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/?"+url.Values{"type": {"export"}, "category": {"configuration"}}.Encode(), nil)
	if err != nil {
		return nil, err
	}
	rq.Header.Set("X-PAN-KEY", key)
	rs, err := cl.Do(rq)
	if err != nil {
		return nil, err
	}
	defer rs.Body.Close()
	b, err := io.ReadAll(io.LimitReader(rs.Body, 256<<20))
	if err != nil {
		return nil, err
	}
	if rs.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("PAN-OS answered %d: %.120q", rs.StatusCode, strings.TrimSpace(string(b)))
	}
	return b, nil
}
