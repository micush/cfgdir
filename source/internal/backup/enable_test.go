package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeSwitch is an ssh that behaves like a switch's CLI: a banner with lines that look like prompts, ">" until enabled, and every
// line it was sent written to a file.
func fakeSwitch(t *testing.T, mode string) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "got")
	script := `#!/bin/bash
mode=` + mode + `
echo "$@" > ` + log + `.args
case " $* " in *" -tt "*) ;; *) printf '%% Invalid input detected\r\n'; exit 0 ;; esac
printf '#### Unauthorized access prohibited ####\r\n---->\r\n'
p='sw1>'; [ $mode = privileged ] && p='sw1#'
printf '%s' "$p"
while IFS= read -r -d $'\r' line; do
  echo "$line" >> ` + log + `
  printf '%s\r\n' "$line"
  case "$line" in
  enable)
    if [ $mode = nosecret ]; then printf '%% No password set\r\n%s' "$p"; continue; fi
    printf 'Password: '
    IFS= read -r -d $'\r' pw; echo "$pw" >> ` + log + `; printf '\r\n'
    if [ "$pw" = Zq9-enable ]; then p='sw1#'
    elif [ $mode = eos ]; then printf '%% Bad secret\r\n'
    else printf 'Password: '; continue; fi ;;
  "terminal length 0") ;;
  "show running-config")
    printf 'Building configuration...\r\n\r\n'; sleep 0.2
    printf 'hostname sw1\r\nbanner motd ^C\r\nsw1#\r\n^C\r\n'; sleep 0.2
    printf 'interface Gi0/1\r\n!\r\nend\r\n\r\n' ;;
  exit) exit 0 ;;
  esac
  printf '%s' "$p"
done
`
	ssh := filepath.Join(dir, "ssh")
	if err := os.WriteFile(ssh, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CFGDIR_SSH", ssh)
	q, l, s := cliQuiet, cliLongQuiet, cliStep
	cliQuiet, cliLongQuiet, cliStep = 100*time.Millisecond, 600*time.Millisecond, 5*time.Second
	t.Cleanup(func() { cliQuiet, cliLongQuiet, cliStep = q, l, s })
	return log
}

func enableCollect(t *testing.T, platform, enable string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return NewCollector("").Collect(ctx, Device{Name: "sw", Platform: platform, Address: "sw"}, Cred{Username: "u", Password: "Zq9-login", Enable: enable})
}

func TestEnablePassword(t *testing.T) {
	const want = "Building configuration...\n\nhostname sw1\nbanner motd ^C\nsw1#\n^C\ninterface Gi0/1\n!\nend\n\n"
	for _, c := range []struct{ mode, platform, sent string }{
		{"ios", "iosxe", "enable\nZq9-enable\nterminal length 0\nshow running-config\nexit\n"},
		{"eos", "eos", "enable\nZq9-enable\nterminal length 0\nshow running-config\nexit\n"},
		{"privileged", "ios", "terminal length 0\nshow running-config\nexit\n"}, // already at "#": the password is not sent
	} {
		log := fakeSwitch(t, c.mode)
		out, err := enableCollect(t, c.platform, "Zq9-enable")
		if err != nil || string(out) != want {
			t.Fatalf("%s: %v\n%q", c.mode, err, out)
		}
		if got, _ := os.ReadFile(log); string(got) != c.sent {
			t.Errorf("%s: sent %q", c.mode, got)
		}
		if args, _ := os.ReadFile(log + ".args"); strings.Contains(string(args), "Zq9") {
			t.Errorf("%s: a password on the command line: %s", c.mode, args)
		}
	}
}

func TestEnableRefused(t *testing.T) {
	for _, c := range []struct{ mode, want, sent string }{
		{"ios", "the enable password was refused", "enable\nZq9-wrong\n"},
		{"eos", "Bad secret", "enable\nZq9-wrong\n"},
		{"nosecret", "No password set", "enable\n"}, // not asked: the password is not sent
	} {
		log := fakeSwitch(t, c.mode)
		out, err := enableCollect(t, "ios", "Zq9-wrong")
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "Zq9") || len(out) != 0 {
			t.Fatalf("%s: %v %q", c.mode, err, out)
		}
		if got, _ := os.ReadFile(log); string(got) != c.sent {
			t.Errorf("%s: sent %q", c.mode, got)
		}
	}
}

// Without an enable password, and on a platform that has no use for one, the command is sent as before.
func TestEnableOnlyWhereItIsUsed(t *testing.T) {
	for _, c := range []struct{ platform, enable string }{{"ios", ""}, {"nxos", "Zq9-enable"}} {
		log := fakeSwitch(t, "ios")
		if _, err := enableCollect(t, c.platform, c.enable); err == nil {
			t.Errorf("%s: the stand-in refuses a plain command", c.platform)
		}
		if args, _ := os.ReadFile(log + ".args"); !strings.Contains(string(args), "-T ") || !strings.HasSuffix(strings.TrimSpace(string(args)), "show running-config") {
			t.Errorf("%s: %s", c.platform, args)
		}
	}
}

// What indir sends has no enable password: the one entered here is kept.
func TestSyncKeepsEnablePassword(t *testing.T) {
	root := t.TempDir()
	svc := NewService(Env{Root: func() string { return root }, Secret: func() []byte { return []byte("k") },
		Self: func() string { return "n" }, Alive: func() []string { return nil }})
	st, err := svc.Store()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCreds(map[string]Cred{"c": {Username: "u", Enable: "Zq9-enable"}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ send, want string }{{"", "Zq9-enable"}, {"Zq9-new", "Zq9-new"}} {
		if _, _, err := svc.Accept(nil, map[string]Cred{"c": {Username: "v", Enable: c.send}}); err != nil {
			t.Fatal(err)
		}
		m, _ := st.LoadCreds()
		if m["c"].Enable != c.want || m["c"].Username != "v" {
			t.Errorf("sent %q: %+v", c.send, m["c"])
		}
	}
}

func TestRefusedAtUserPromptSaysWhy(t *testing.T) {
	err := checkConfig("iosxe", []byte("       ^\r\n% Invalid input detected at '^' marker.\r\n"))
	if err == nil || !strings.Contains(err.Error(), "enable password") {
		t.Fatalf("%v", err)
	}
}
