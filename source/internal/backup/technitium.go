package backup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Technitium DNS Server has an HTTP API, and two things are taken through it, as for Infoblox (infoblox.go):
//
//   - a readable record: the settings, every zone as an RFC 1035 zone file, the block and allow lists, the DHCP scopes and the installed
//     apps, so that Compare shows what changed.  It is not made to be restored from;
//   - the server's own backup (settings/backup: a zip with the settings, zones, lists, scopes and apps), which its Restore takes.  It is
//     taken less often, streamed to disk, and is the one to restore from.
//
// The login is an API token (the credential's token; create it under Administration ▸ Sessions, it does not expire) or a user name and a
// password, with which a session is opened for the run and closed again.  Requests are POSTs with the parameters in the body, so the token
// is never in a URL.  The port decides the scheme: 5380, the server's own default, is plain HTTP (the token and the backup go in clear;
// use it on a trusted network only); any other port, and none (53443), is HTTPS.  The account needs View on settings, zones, the lists
// and DHCP, and Delete on settings for the backup archive (Technitium's own rule for that call).

type techClient struct {
	c      *Collector
	d      Device
	base   string
	token  string
	logout bool
}

func (c *Collector) techLogin(ctx context.Context, d Device, cr Cred) (*techClient, error) {
	port := d.Port
	if port == 0 {
		port = 53443
	}
	scheme := "https"
	if port == 5380 {
		scheme = "http"
	}
	t := &techClient{c: c, d: d, base: scheme + "://" + net.JoinHostPort(strings.Trim(d.Address, "[]"), strconv.Itoa(port))}
	if cr.Token != "" {
		t.token = cr.Token
		return t, nil
	}
	if cr.Username == "" || cr.Password == "" {
		return nil, errors.New("Technitium needs an API token, or a user name and a password, as the login")
	}
	m, err := t.json(ctx, "/api/user/login", url.Values{"user": {cr.Username}, "pass": {cr.Password}, "includeInfo": {"false"}}, false)
	if err != nil {
		return nil, err
	}
	tok, _ := m["token"].(string)
	if tok == "" {
		return nil, errors.New("the login answered without a token")
	}
	t.token, t.logout = tok, true
	return t, nil
}

func (t *techClient) close() {
	if t.logout {
		ctx, cancel := context.WithTimeout(context.Background(), 15*1e9)
		defer cancel()
		t.post(ctx, "/api/user/logout", url.Values{}, true)
	}
}

func (t *techClient) post(ctx context.Context, path string, v url.Values, withToken bool) (*http.Response, error) {
	if withToken {
		v.Set("token", t.token)
	}
	rq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.base+path, strings.NewReader(v.Encode()))
	if err != nil {
		return nil, err
	}
	rq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cl := t.c.HTTP(t.d.Insecure)
	return cl.Do(rq)
}

// envelope turns the API's JSON answer into a map, or an error for a status that is not "ok".
func techEnvelope(b []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("the answer is not from a Technitium server: %.120q", b)
	}
	switch m["status"] {
	case "ok":
		if r, ok := m["response"].(map[string]any); ok {
			return r, nil // the data of most calls are under "response"; the login's are at the top
		}
		return m, nil
	case "invalid-token":
		return nil, errors.New("the server refused the token or the session has run out (invalid-token)")
	case "2fa-required":
		return nil, errors.New("the account needs a two-factor code: use an API token instead")
	}
	msg, _ := m["errorMessage"].(string)
	return nil, fmt.Errorf("the server answered an error: %.200s", msg)
}

// json makes a call whose answer is a JSON object, and returns the object.
func (t *techClient) json(ctx context.Context, path string, v url.Values, withToken bool) (map[string]any, error) {
	rs, err := t.post(ctx, path, v, withToken)
	if err != nil {
		return nil, err
	}
	defer rs.Body.Close()
	b, err := io.ReadAll(io.LimitReader(rs.Body, 256<<20))
	if err != nil {
		return nil, err
	}
	return techEnvelope(b)
}

// text makes a call whose answer is a file (a zone, a list); an error comes back as JSON and is told by its type.
func (t *techClient) text(ctx context.Context, path string, v url.Values) ([]byte, error) {
	rs, err := t.post(ctx, path, v, true)
	if err != nil {
		return nil, err
	}
	defer rs.Body.Close()
	b, err := io.ReadAll(io.LimitReader(rs.Body, 256<<20))
	if err != nil {
		return nil, err
	}
	if strings.Contains(rs.Header.Get("Content-Type"), "json") {
		if _, err := techEnvelope(b); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("unexpected JSON answer: %.120q", b)
	}
	if rs.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %.120q", rs.StatusCode, b)
	}
	return b, nil
}

// pretty writes a JSON object with sorted keys, indented, so that a change shows as the lines it is.
func techPretty(m map[string]any, drop ...string) []byte {
	delete(m, "status")
	for _, k := range drop {
		delete(m, k)
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return append(b, '\n')
}

// technitium is the readable record.
func (c *Collector) technitium(ctx context.Context, d Device, cr Cred) ([]byte, error) {
	t, err := c.techLogin(ctx, d, cr)
	if err != nil {
		return nil, err
	}
	defer t.close()
	var out bytes.Buffer
	set, err := t.json(ctx, "/api/settings/get", url.Values{}, true)
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	ver, _ := set["version"].(string)
	fmt.Fprintf(&out, "# Technitium DNS Server %s, read through its HTTP API.\n# A readable record of the configuration, for Compare. It cannot be restored from: the backup archive can.\n", ver)
	out.WriteString("### settings\n")
	out.Write(techPretty(set, "uptimestamp")) // the time the server started changes with each restart and says nothing about the configuration

	// zones, a page at a time
	type zone struct{ name, typ string }
	var zones []zone
	for page := 1; ; page++ {
		m, err := t.json(ctx, "/api/zones/list", url.Values{"pageNumber": {strconv.Itoa(page)}, "zonesPerPage": {"200"}}, true)
		if err != nil {
			return nil, fmt.Errorf("zones: %w", err)
		}
		resp := m
		if r, ok := m["response"].(map[string]any); ok {
			resp = r
		}
		list, _ := resp["zones"].([]any)
		for _, z := range list {
			zm, _ := z.(map[string]any)
			n, _ := zm["name"].(string)
			ty, _ := zm["type"].(string)
			if n != "" {
				if dis, _ := zm["disabled"].(bool); dis {
					ty += ", disabled"
				}
				zones = append(zones, zone{n, ty})
			}
		}
		total := 1
		if tp, ok := resp["totalPages"].(json.Number); ok {
			total, _ = strconv.Atoi(tp.String())
		}
		if page >= total || len(list) == 0 {
			break
		}
	}
	sort.Slice(zones, func(i, j int) bool { return zones[i].name < zones[j].name })
	for _, z := range zones {
		fmt.Fprintf(&out, "### zone %s (%s)", z.name, z.typ)
		b, err := t.text(ctx, "/api/zones/export", url.Values{"zone": {z.name}})
		if err != nil {
			fmt.Fprintf(&out, " - not available (%s)\n", err)
			continue
		}
		out.WriteByte('\n')
		out.Write(bytes.TrimRight(b, "\n"))
		out.WriteByte('\n')
		if out.Len() > infobloxMax {
			return nil, fmt.Errorf("the export is over %d MB at zone %s", infobloxMax>>20, z.name)
		}
	}
	for _, l := range []struct{ title, path string }{{"blocked", "/api/blocked/export"}, {"allowed", "/api/allowed/export"}} {
		fmt.Fprintf(&out, "### %s", l.title)
		b, err := t.text(ctx, l.path, url.Values{})
		if err != nil {
			fmt.Fprintf(&out, " - not available (%s)\n", err)
			continue
		}
		out.WriteByte('\n')
		out.Write(bytes.TrimRight(b, "\n"))
		out.WriteByte('\n')
	}
	// DHCP scopes
	if m, err := t.json(ctx, "/api/dhcp/scopes/list", url.Values{}, true); err != nil {
		fmt.Fprintf(&out, "### dhcp - not available (%s)\n", err)
	} else {
		resp := m
		if r, ok := m["response"].(map[string]any); ok {
			resp = r
		}
		var names []string
		for _, s := range asList(resp["scopes"]) {
			if n, _ := s["name"].(string); n != "" {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(&out, "### dhcp scope %s", n)
			sm, err := t.json(ctx, "/api/dhcp/scopes/get", url.Values{"name": {n}}, true)
			if err != nil {
				fmt.Fprintf(&out, " - not available (%s)\n", err)
				continue
			}
			if r, ok := sm["response"].(map[string]any); ok {
				sm = r
			}
			out.WriteByte('\n')
			out.Write(techPretty(sm))
		}
	}
	// installed apps (names and versions; the update flags change by themselves)
	if m, err := t.json(ctx, "/api/apps/list", url.Values{}, true); err != nil {
		fmt.Fprintf(&out, "### apps - not available (%s)\n", err)
	} else {
		resp := m
		if r, ok := m["response"].(map[string]any); ok {
			resp = r
		}
		var lines []string
		for _, a := range asList(resp["apps"]) {
			l, _ := json.Marshal(map[string]any{"name": a["name"], "version": a["version"]})
			lines = append(lines, string(l))
		}
		sort.Strings(lines)
		out.WriteString("### apps\n")
		for _, l := range lines {
			out.WriteString(l + "\n")
		}
	}
	return out.Bytes(), nil
}

func asList(v any) []map[string]any {
	var out []map[string]any
	l, _ := v.([]any)
	for _, x := range l {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// TechnitiumArchive takes the server's own backup (a zip) and writes it to dst.  The statistics and the query logs are left out (they
// are large and are not configuration), and so are the downloaded block list files (the server fetches them again; their addresses are
// in the settings).
func (c *Collector) TechnitiumArchive(ctx context.Context, d Device, cr Cred, dst io.Writer) (int64, error) {
	if !hostRE.MatchString(d.Address) || strings.HasPrefix(d.Address, "-") {
		return 0, fmt.Errorf("%q is not a host name or an address", d.Address)
	}
	t, err := c.techLogin(ctx, d, cr)
	if err != nil {
		return 0, err
	}
	defer t.close()
	v := url.Values{}
	for _, k := range []string{"authConfig", "clusterConfig", "webServiceSettings", "dnsSettings", "logSettings", "zones", "allowedZones", "blockedZones", "apps", "scopes"} {
		v.Set(k, "true")
	}
	for _, k := range []string{"blockLists", "logs", "stats"} {
		v.Set(k, "false")
	}
	rs, err := t.post(ctx, "/api/settings/backup", v, true)
	if err != nil {
		return 0, err
	}
	defer rs.Body.Close()
	br := bufio.NewReaderSize(rs.Body, 1<<16)
	if m, _ := br.Peek(4); len(m) < 4 || string(m) != "PK\x03\x04" {
		eb, _ := io.ReadAll(io.LimitReader(br, 1<<16))
		if _, err := techEnvelope(eb); err != nil {
			return 0, err
		}
		return 0, fmt.Errorf("the answer is not a backup (HTTP %d): %.120q", rs.StatusCode, eb)
	}
	n, err := io.Copy(dst, io.LimitReader(br, 64<<30))
	if err != nil {
		return n, fmt.Errorf("the download broke after %d MB: %w", n>>20, err)
	}
	return n, nil
}
