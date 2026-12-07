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
	"time"
)

// Infoblox NIOS has no configuration text.  Two things are taken through the WAPI of the grid master:
//
//   - a readable export of the grid's objects (members, zones, networks, ranges, fixed addresses, options, ... and the DNS records), one
//     JSON object per line, sorted, so that Compare shows what changed.  It cannot be restored from;
//   - the grid database archive (fileop getgriddata, type BACKUP), a file only NIOS reads.  It is the restorable one, and is large, so it
//     is streamed to disk and taken less often (Settings.ArchiveDays).
//
// The login is a user name and a password (HTTP basic); the user needs read access to the objects, and for the archive the permission to
// back up the grid.

// infobloxConfig are the object types of the export, in this order.
var infobloxConfig = []string{
	"grid", "member", "grid:dns", "grid:dhcpproperties", "network_view", "view", "nsgroup", "namedacl",
	"zone_auth", "zone_forward", "zone_delegated", "zone_stub",
	"networkcontainer", "network", "ipv6networkcontainer", "ipv6network", "range", "ipv6range", "sharednetwork",
	"fixedaddress", "ipv6fixedaddress", "roaminghost", "macfilteraddress",
	"dhcpoptionspace", "dhcpoptiondefinition", "filtermac", "filteroption", "filterrelayoption",
	"extensibleattributedef", "admingroup", "adminrole",
}

var infobloxRecords = []string{
	"record:host", "record:a", "record:aaaa", "record:cname", "record:ptr", "record:mx", "record:srv", "record:txt", "record:ns", "record:caa", "record:naptr",
}

const infobloxMax = 768 << 20 // the text export is built in memory

type wapiClient struct {
	c    *Collector
	d    Device
	cr   Cred
	base string // https://host:port
	ver  string
}

func (c *Collector) wapi(ctx context.Context, d Device, cr Cred) (*wapiClient, error) {
	if cr.Username == "" || cr.Password == "" {
		return nil, errors.New("Infoblox needs a user name and a password as the login")
	}
	port := d.Port
	if port == 0 {
		port = 443
	}
	w := &wapiClient{c: c, d: d, cr: cr, base: "https://" + net.JoinHostPort(strings.Trim(d.Address, "[]"), strconv.Itoa(port))}
	code, b, err := w.do(ctx, http.MethodGet, "/wapi/v1.0/?_schema", nil)
	if err != nil {
		return nil, err
	}
	switch {
	case code == http.StatusUnauthorized:
		return nil, errors.New("the grid master refused the login (401)")
	case code != http.StatusOK:
		return nil, fmt.Errorf("the WAPI answered %d to the schema request: %.120q", code, b)
	}
	var sc struct {
		Versions []string `json:"supported_versions"`
	}
	if json.Unmarshal(b, &sc) != nil || len(sc.Versions) == 0 {
		return nil, fmt.Errorf("the answer is not a WAPI schema: %.120q", b)
	}
	w.ver = highestVersion(sc.Versions)
	return w, nil
}

// highestVersion picks the newest of "1.0", "2.12.1", ...
func highestVersion(vs []string) string {
	parse := func(s string) []int {
		var n []int
		for _, p := range strings.Split(s, ".") {
			i, _ := strconv.Atoi(p)
			n = append(n, i)
		}
		return n
	}
	best := vs[0]
	for _, v := range vs[1:] {
		a, b := parse(v), parse(best)
		for i := 0; i < len(a) || i < len(b); i++ {
			x, y := 0, 0
			if i < len(a) {
				x = a[i]
			}
			if i < len(b) {
				y = b[i]
			}
			if x != y {
				if x > y {
					best = v
				}
				break
			}
		}
	}
	return best
}

func (w *wapiClient) do(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	return w.doWith(w.c.HTTP(w.d.Insecure), ctx, method, path, body)
}

func (w *wapiClient) doWith(cl *http.Client, ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	rq, err := http.NewRequestWithContext(ctx, method, w.base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	rq.SetBasicAuth(w.cr.Username, w.cr.Password)
	rq.Header.Set("Accept", "application/json")
	if body != nil {
		rq.Header.Set("Content-Type", "application/json")
	}
	rs, err := cl.Do(rq)
	if err != nil {
		return 0, nil, err
	}
	defer rs.Body.Close()
	b, err := io.ReadAll(io.LimitReader(rs.Body, 256<<20))
	return rs.StatusCode, b, err
}

// objects reads every object of a type, a page at a time.  A type this grid does not have (400, 404) or this login may not read (403) is
// "not available", not an error.
func (w *wapiClient) objects(ctx context.Context, typ string) (lines []string, note string, err error) {
	q := "?_paging=1&_return_as_object=1&_max_results=1000"
	page := ""
	for {
		p := "/wapi/v" + w.ver + "/" + url.PathEscape(typ) + q
		if page != "" {
			p += "&_page_id=" + url.QueryEscape(page)
		}
		code, b, err := w.do(ctx, http.MethodGet, p, nil)
		if err != nil {
			return nil, "", err
		}
		switch {
		case code == http.StatusUnauthorized:
			return nil, "", errors.New("the grid master refused the login (401)")
		case code == http.StatusBadRequest || code == http.StatusNotFound || code == http.StatusForbidden:
			if page == "" {
				return nil, fmt.Sprintf("not available (HTTP %d)", code), nil
			}
			return nil, "", fmt.Errorf("%s: HTTP %d on page after the first: %.120q", typ, code, b)
		case code != http.StatusOK:
			return nil, "", fmt.Errorf("%s: HTTP %d: %.120q", typ, code, b)
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		var rs struct {
			Result []map[string]any `json:"result"`
			Next   string           `json:"next_page_id"`
		}
		if err := dec.Decode(&rs); err != nil {
			return nil, "", fmt.Errorf("%s: the answer is not JSON: %.120q", typ, b)
		}
		for _, o := range rs.Result {
			l, _ := json.Marshal(o) // keys come out sorted
			lines = append(lines, string(l))
		}
		if rs.Next == "" {
			break
		}
		page = rs.Next
	}
	sort.Strings(lines)
	return lines, "", nil
}

// infoblox is the text export.
func (c *Collector) infoblox(ctx context.Context, d Device, cr Cred, noRecords bool) ([]byte, error) {
	w, err := c.wapi(ctx, d, cr)
	if err != nil {
		return nil, err
	}
	types := append([]string{}, infobloxConfig...)
	if !noRecords {
		types = append(types, infobloxRecords...)
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "# Infoblox NIOS objects, read through WAPI v%s.\n# A readable record of the configuration, for Compare. It cannot be restored from: the database archive can.\n", w.ver)
	got := 0
	for _, t := range types {
		lines, note, err := w.objects(ctx, t)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&out, "### %s", t)
		if note != "" {
			fmt.Fprintf(&out, " - %s\n", note)
			continue
		}
		got++
		out.WriteByte('\n')
		for _, l := range lines {
			out.WriteString(l)
			out.WriteByte('\n')
		}
		if out.Len() > infobloxMax {
			return nil, fmt.Errorf("the export is over %d MB at %s; turn on \"leave the DNS records out\" in Settings ▸ Backups ▸ Devices (the archive has them)", infobloxMax>>20, t)
		}
	}
	if got == 0 {
		return nil, errors.New("no object type could be read: the login may not be allowed to read the objects")
	}
	return out.Bytes(), nil
}

// InfobloxArchive takes the grid database archive and writes it to dst, returning its size.  The appliance's download address is used for
// its path only: the request goes to the address of the device, so the login is sent nowhere else.
func (c *Collector) InfobloxArchive(ctx context.Context, d Device, cr Cred, dst io.Writer) (int64, error) {
	if !hostRE.MatchString(d.Address) || strings.HasPrefix(d.Address, "-") {
		return 0, fmt.Errorf("%q is not a host name or an address", d.Address)
	}
	w, err := c.wapi(ctx, d, cr)
	if err != nil {
		return 0, err
	}
	long := *c.HTTP(d.Insecure)
	long.Timeout = 0 // the context bounds it: the appliance writes the backup before it answers, and the download is large
	code, b, err := w.doWith(&long, ctx, http.MethodPost, "/wapi/v"+w.ver+"/fileop?_function=getgriddata", []byte(`{"type":"BACKUP"}`))
	if err != nil {
		return 0, err
	}
	var ans struct {
		Token string `json:"token"`
		URL   string `json:"url"`
	}
	if code != http.StatusOK || json.Unmarshal(b, &ans) != nil || ans.Token == "" || ans.URL == "" {
		return 0, fmt.Errorf("the grid master did not start the backup (HTTP %d): %.160q", code, b)
	}
	defer func() { // tell the appliance it can drop the file, whatever happened
		cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		tok, _ := json.Marshal(map[string]string{"token": ans.Token})
		w.do(cctx, http.MethodPost, "/wapi/v"+w.ver+"/fileop?_function=downloadcomplete", tok)
	}()
	u, err := url.Parse(ans.URL)
	if err != nil || u.Path == "" {
		return 0, fmt.Errorf("the download address is not usable: %.120q", ans.URL)
	}
	p := u.EscapedPath()
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	rq, err := http.NewRequestWithContext(ctx, http.MethodGet, w.base+p, nil)
	if err != nil {
		return 0, err
	}
	rq.SetBasicAuth(cr.Username, cr.Password)
	rq.Header.Set("Content-Type", "application/force-download") // NIOS's file download asks for this, on a GET
	rq.Header.Set("Accept-Encoding", "identity")                // the file as it is: it is a gzip file, not a compressed answer
	rs, err := long.Do(rq)
	if err != nil {
		return 0, err
	}
	defer rs.Body.Close()
	if rs.StatusCode != http.StatusOK {
		eb, _ := io.ReadAll(io.LimitReader(rs.Body, 300))
		return 0, fmt.Errorf("the download answered HTTP %d: %.120q", rs.StatusCode, eb)
	}
	br := bufio.NewReaderSize(rs.Body, 1<<16)
	if m, _ := br.Peek(2); len(m) < 2 || m[0] != 0x1f || m[1] != 0x8b {
		return 0, errors.New("the download is not a database archive (it is not a gzip file)")
	}
	n, err := io.Copy(dst, io.LimitReader(br, 64<<30))
	if err != nil {
		return n, fmt.Errorf("the download broke after %d MB: %w", n>>20, err)
	}
	return n, nil
}

// Archive takes the platform's database archive and writes it to dst.
func (c *Collector) Archive(ctx context.Context, d Device, cr Cred, dst io.Writer) (int64, error) {
	switch strings.ToLower(d.Platform) {
	case "infoblox":
		return c.InfobloxArchive(ctx, d, cr, dst)
	case "technitium":
		return c.TechnitiumArchive(ctx, d, cr, dst)
	}
	return 0, fmt.Errorf("no database archive for platform %q", d.Platform)
}
