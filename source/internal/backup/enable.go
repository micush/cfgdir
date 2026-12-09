package backup

// A switch whose login lands at the ">" prompt needs "enable" and its password before it gives the configuration.  An ssh command
// cannot do that, so for a login with an enable password the session is an interactive one: each line is sent when the switch has
// asked for it.  The enable password is written only in answer to a "Password:" prompt, once: sent at any other moment it would be
// run as a command, and could end up in the switch's history or its accounting.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// enablePlatforms are the platforms where a login's enable password is used.
var enablePlatforms = map[string]bool{"ios": true, "iosxe": true, "eos": true}

var (
	cliPrompt   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/()@-]{0,62}[>#] ?$`)
	cliPassword = regexp.MustCompile(`(?i)^password: ?$`)
	cliRefusal  = regexp.MustCompile(`(?m)^% ?(?:Bad |Access denied|No password|Error in authentication|Authorization failed).*$`)
	crEnds      = regexp.MustCompile(`\r+\n`)
	ansiSeq     = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
)

// How long the switch has to be silent for what it last sent to count as a prompt (a banner line can look like one while it is still
// arriving), and how long each step may take before the session is given up.  Variables for the tests.
var (
	cliQuiet     = 400 * time.Millisecond
	cliLongQuiet = 5 * time.Second // a prompt after output that has no "end" line yet
	cliStep      = 45 * time.Second
)

type cliSession struct {
	in     io.Writer
	data   chan []byte
	buf    bytes.Buffer // what has arrived since the last line was sent
	closed bool
}

// text is the buffer without carriage returns and terminal escapes: for looking at, never for storing.
func (s *cliSession) text() string {
	return ansiSeq.ReplaceAllString(strings.ReplaceAll(s.buf.String(), "\r", ""), "")
}

func lastLine(s string) string { return s[strings.LastIndexByte(s, '\n')+1:] }

// wait reads until done likes what has arrived and the switch has been silent for the time done asks for.  limit 0: only ctx ends it.
func (s *cliSession) wait(ctx context.Context, limit time.Duration, done func(text string) (time.Duration, bool)) error {
	var over <-chan time.Time
	if limit > 0 {
		t := time.NewTimer(limit)
		defer t.Stop()
		over = t.C
	}
	for {
		var quiet <-chan time.Time
		if d, ok := done(s.text()); ok {
			quiet = time.After(d)
		}
		select {
		case b, ok := <-s.data:
			if !ok {
				s.closed = true
				return errors.New("the switch ended the session")
			}
			s.buf.Write(b)
		case <-quiet:
			return nil
		case <-over:
			return errors.New("no answer from the switch")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *cliSession) send(line string) error {
	s.buf.Reset()
	_, err := io.WriteString(s.in, line+"\r")
	return err
}

func atPrompt(text string) (time.Duration, bool) {
	return cliQuiet, cliPrompt.MatchString(lastLine(text))
}

// run logs in at the prompt that is there, enables, and returns what command printed.
func (s *cliSession) run(ctx context.Context, enable, command string) (string, error) {
	if err := s.wait(ctx, cliStep, atPrompt); err != nil {
		return "", fmt.Errorf("no prompt after the login: %w", err)
	}
	prompt := strings.TrimSpace(lastLine(s.text()))
	if strings.HasSuffix(prompt, ">") {
		if err := s.send("enable"); err != nil {
			return "", err
		}
		asked := func(t string) (time.Duration, bool) {
			l := lastLine(t)
			return cliQuiet, cliPassword.MatchString(l) || cliPrompt.MatchString(l)
		}
		if err := s.wait(ctx, cliStep, asked); err != nil {
			return "", fmt.Errorf("enable: %w", err)
		}
		if cliPassword.MatchString(lastLine(s.text())) {
			if err := s.send(enable); err != nil {
				return "", err
			}
			if err := s.wait(ctx, cliStep, asked); err != nil {
				return "", fmt.Errorf("the enable password was not accepted: %w", err)
			}
		}
		t := s.text()
		prompt = strings.TrimSpace(lastLine(t))
		if why := cliRefusal.FindString(t); why != "" {
			return "", fmt.Errorf("enable was refused: %.120q", why)
		}
		if cliPassword.MatchString(lastLine(t)) {
			return "", errors.New("the enable password was refused")
		}
		if !strings.HasSuffix(prompt, "#") {
			return "", errors.New("enable was refused: still at the " + prompt + " prompt")
		}
	}
	back := func(t string) bool { return strings.TrimSpace(lastLine(t)) == prompt }
	if err := s.send("terminal length 0"); err != nil {
		return "", err
	}
	if err := s.wait(ctx, cliStep, func(t string) (time.Duration, bool) { return cliQuiet, back(t) }); err != nil {
		return "", fmt.Errorf("terminal length 0: %w", err)
	}
	if err := s.send(command); err != nil {
		return "", err
	}
	if err := s.wait(ctx, 0, func(t string) (time.Duration, bool) {
		if endLine.MatchString(t) {
			return cliQuiet, back(t)
		}
		return cliLongQuiet, back(t)
	}); err != nil {
		return "", fmt.Errorf("%s: %w", command, err)
	}
	out := s.buf.String()
	// without the echo of the command and without the prompt that follows the answer: what an ssh command would have given
	if i := strings.Index(out, command); i >= 0 && i < 200 {
		out = out[i+len(command):]
		out = strings.TrimLeft(out, "\r")
		out = strings.TrimPrefix(out, "\n")
	}
	if i := strings.LastIndex(out, prompt); i >= 0 {
		out = out[:i]
	}
	return crEnds.ReplaceAllString(out, "\n"), nil // a terminal ends lines with CR LF, some with two CRs
}

// sshEnable runs command in an interactive session of the ssh client whose arguments are given (without a command).  It answers as
// SSHRun does: the output, what ssh itself said, and why it failed; there is no output when it failed.
func sshEnable(ctx context.Context, bin string, args, env []string, enable, command string) (string, string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	cmd.WaitDelay = 2 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", "", err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", err
	}
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		return "", "", err
	}
	s := &cliSession{in: in, data: make(chan []byte, 64)}
	go func() {
		defer close(s.data)
		for {
			b := make([]byte, 32<<10)
			n, err := out.Read(b)
			if n > 0 {
				select {
				case s.data <- b[:n]:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	got, err := s.run(ctx, enable, command)
	if err == nil {
		_ = s.send("exit")
	}
	_ = in.Close()
	if err != nil && !s.closed { // waiting for more: end the session
		cancel()
	}
	end := time.After(2 * time.Second) // after "exit" the switch closes the session itself
drain:
	for { // read to the end before Wait
		select {
		case _, ok := <-s.data:
			if !ok {
				break drain
			}
		case <-end:
			cancel()
			break drain
		}
	}
	_ = cmd.Wait()
	if err != nil {
		return "", errb.String(), err
	}
	return got, errb.String(), nil
}
