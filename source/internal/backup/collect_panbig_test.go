package backup

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

const panConfig = `<config version="10.2.0" urldb="paloaltonetworks"><mgt-config><users><entry name="admin"><phash>$1$abcdefgh$XYZ</phash></entry></users></mgt-config><devices><entry name="localhost.localdomain"><deviceconfig><system><hostname>fw1</hostname></system></deviceconfig></entry></devices></config>`

func panServer(t *testing.T, seen *[]string) (Device, *Collector) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "s3cret") || strings.Contains(r.URL.RawQuery, "KEY123") {
			t.Errorf("a secret is in the URL: %s", r.URL)
		}
		switch {
		case r.Method == http.MethodPost && r.FormValue("type") == "keygen":
			if r.FormValue("user") != "admin" || r.FormValue("password") != "s3cret" {
				_, _ = w.Write([]byte(`<response status="error" code="403"><msg>Invalid credentials.</msg></response>`))
				return
			}
			*seen = append(*seen, "keygen")
			_, _ = w.Write([]byte(`<response status="success"><result><key>KEY123</key></result></response>`))
		case r.URL.Query().Get("type") == "export" && r.URL.Query().Get("category") == "configuration":
			if r.Header.Get("X-PAN-KEY") != "KEY123" {
				_, _ = w.Write([]byte(`<response status="error" code="403"><msg>Invalid Credential</msg></response>`))
				return
			}
			*seen = append(*seen, "export")
			_, _ = w.Write([]byte(panConfig))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	host, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	pn, _ := strconv.Atoi(port)
	c := NewCollector("")
	c.HTTP = func(bool) *http.Client { return srv.Client() }
	return Device{Name: "fw1", Platform: "panos", Address: host, Port: pn, Insecure: true}, c
}

func TestCollectPANOS(t *testing.T) {
	var seen []string
	d, c := panServer(t, &seen)
	out, err := c.Collect(context.Background(), d, Cred{Token: "KEY123"})
	if err != nil || !strings.Contains(string(out), "<hostname>fw1</hostname>") || strings.Join(seen, ",") != "export" {
		t.Fatalf("with an API key: %v %v %.80s", err, seen, out)
	}
	// no key: one is asked for with the user name and the password, in a POST body
	seen = nil
	out, err = c.Collect(context.Background(), d, Cred{Username: "admin", Password: "s3cret"})
	if err != nil || strings.Join(seen, ",") != "keygen,export" || !strings.Contains(string(out), "<config") {
		t.Fatalf("with a login: %v %v", err, seen)
	}
	// a wrong key is an error, never a stored configuration
	if _, err = c.Collect(context.Background(), d, Cred{Token: "WRONG"}); err == nil || !strings.Contains(err.Error(), "not a configuration") {
		t.Fatalf("a wrong key: %v", err)
	}
	if _, err = c.Collect(context.Background(), d, Cred{Username: "admin", Password: "bad"}); err == nil {
		t.Fatal("a wrong password gave a configuration")
	}
	if _, err = c.Collect(context.Background(), d, Cred{}); err == nil {
		t.Fatal("no login at all gave a configuration")
	}
}

func TestCollectBigIP(t *testing.T) {
	const tm = "ltm virtual vs1 {\n    destination 10.0.0.1:443\n    pool p1\n}\nauth user admin {\n    encrypted-password $6$salt$hash\n}\n"
	var asked []string
	c := NewCollector("")
	c.SSH = func(ctx context.Context, t SSHTarget, cmd string) (string, string, error) {
		asked = append(asked, cmd)
		if strings.HasPrefix(cmd, "tmsh") { // a login whose shell is tmsh does not know the word
			return "Syntax Error: unexpected argument \"tmsh\"\n", "", nil
		}
		return tm, "", nil
	}
	out, err := c.Collect(context.Background(), Device{Name: "lb1", Platform: "bigip", Address: "10.1.1.1"}, Cred{Username: "admin", Password: "x"})
	if err != nil || string(out) != tm || len(asked) != 2 || asked[1] != "show running-config" {
		t.Fatalf("%v %v", err, asked)
	}
	c.SSH = func(ctx context.Context, t SSHTarget, cmd string) (string, string, error) {
		return "Syntax Error: no such command\n", "", nil
	}
	if _, err = c.Collect(context.Background(), Device{Name: "lb1", Platform: "bigip", Address: "10.1.1.1"}, Cred{Username: "admin", Password: "x"}); err == nil {
		t.Fatal("tmsh's refusal was kept as a configuration")
	}
}

func TestMaskPANOSAndBigIP(t *testing.T) {
	out := string(Mask([]byte(panConfig + "\n<entry><key>SECRETKEY</key><pre-shared-key>PSK1</pre-shared-key></entry>\nauth user admin {\n    encrypted-password $6$salt$hash\n    description keep\n}\nsys sshd { inactivity-timeout 600 }\n")))
	for _, leak := range []string{"$1$abcdefgh", "SECRETKEY", "PSK1", "$6$salt$hash"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q leaked:\n%s", leak, out)
		}
	}
	for _, keep := range []string{"<hostname>fw1</hostname>", "<phash><hidden></phash>", "description keep", "inactivity-timeout 600"} {
		if !strings.Contains(out, keep) {
			t.Errorf("%q was removed:\n%s", keep, out)
		}
	}
	_ = fmt.Sprint
}
