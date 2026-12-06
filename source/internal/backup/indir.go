package backup

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// indirEndpoint turns what was typed (a host, host:port or a URL) into the URL of the MCP endpoint.
func indirEndpoint(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("no indir address")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("%q is not an indir address", s)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/mcp"
	}
	return u.String(), nil
}

type indirDevice struct {
	Name       string   `json:"name"`
	Platform   string   `json:"platform"`
	Address    string   `json:"address"`
	Port       int      `json:"port"`
	Credential string   `json:"credential"`
	Insecure   bool     `json:"insecure"`
	Disabled   bool     `json:"disabled"`
	Tags       []string `json:"tags"`
}

// FetchInventory asks indir (tool nms_inventory, with an MCP key as the bearer token) for its devices.  indir never sends a login's
// secret, only its name, which is why the logins of the devices are kept here, under the same names.
func FetchInventory(ctx context.Context, s Settings, token string) ([]indirDevice, error) {
	ep, err := indirEndpoint(s.IndirURL)
	if err != nil {
		return nil, err
	}
	if token == "" {
		return nil, errors.New("no MCP key for indir: make one in indir under Configure ▸ Monitoring ▸ MCP ▸ Keys and enter it here")
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "nms_inventory", "arguments": map[string]any{}}})
	rq, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	rq.Header.Set("Authorization", "Bearer "+token)
	rq.Header.Set("Content-Type", "application/json")
	rq.Header.Set("Accept", "application/json, text/event-stream")
	cl := &http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: s.IndirInsecure, MinVersion: tls.VersionTLS12}, //nolint:gosec // the operator's choice
	}}
	rs, err := cl.Do(rq)
	if err != nil {
		return nil, err
	}
	defer rs.Body.Close()
	b, err := io.ReadAll(io.LimitReader(rs.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if rs.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("indir answered %d: %.120q", rs.StatusCode, strings.TrimSpace(string(b)))
	}
	return parseInventory(b)
}

func parseInventory(b []byte) ([]indirDevice, error) {
	var r struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("indir's answer is not MCP JSON: %v", err)
	}
	if r.Error != nil {
		return nil, errors.New("indir: " + r.Error.Message)
	}
	if len(r.Result.Content) == 0 {
		return nil, errors.New("indir sent no content")
	}
	text := r.Result.Content[0].Text
	if r.Result.IsError {
		return nil, errors.New("indir: " + text)
	}
	// the list is at the top or under "answer", according to the version
	var v struct {
		Devices []indirDevice `json:"devices"`
		Answer  *struct {
			Devices []indirDevice `json:"devices"`
		} `json:"answer"`
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return nil, fmt.Errorf("indir's inventory is not JSON: %v", err)
	}
	if v.Answer != nil && len(v.Answer.Devices) > 0 {
		return v.Answer.Devices, nil
	}
	return v.Devices, nil
}

// Select picks the devices to back up from indir's list and the manual ones: a platform with a collector, not disabled, not excluded, and
// carrying the tag (or all of them).  Names are made safe for a folder, and two that become the same are told apart.
func Select(s Settings, in []indirDevice) []Device {
	skip := map[string]bool{}
	for _, n := range s.Exclude {
		skip[n] = true
	}
	var out []Device
	used := map[string]bool{}
	add := func(d Device) {
		base := SafeName(d.Name)
		if base == "" {
			return
		}
		n := base
		for i := 2; used[n]; i++ {
			n = fmt.Sprintf("%s-%d", base, i)
		}
		used[n] = true
		d.Name = n
		out = append(out, d)
	}
	for _, d := range in {
		if d.Disabled || skip[d.Name] || !Supported(d.Platform) || d.Address == "" {
			continue
		}
		if !s.All {
			has := false
			for _, t := range d.Tags {
				if t == s.tag() {
					has = true
				}
			}
			if !has {
				continue
			}
		}
		add(Device{Name: d.Name, Platform: strings.ToLower(d.Platform), Address: d.Address, Port: d.Port, Credential: d.Credential,
			Insecure: d.Insecure, Tags: d.Tags, Source: "indir"})
	}
	for _, d := range s.Manual {
		if skip[d.Name] || !Supported(d.Platform) || d.Address == "" {
			continue
		}
		d.Source, d.Platform = "manual", strings.ToLower(d.Platform)
		add(d)
	}
	return out
}
