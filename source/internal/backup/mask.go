package backup

import (
	"regexp"
	"strings"
)

// Mask hides the secrets in a configuration.  The store keeps the text whole and the pages show it whole to the people who may sign in to
// them; Mask is for the callers that must not see secrets (MCP, and so whoever drives it).  It works by lines and by the words that
// introduce a secret, as netdir's filters do for show commands, and it errs on the side of hiding.
var maskLine = regexp.MustCompile(`(?i)^(\s*(?:set\s+)?(?:\S+\s+)*?(?:password|passwd|encrypted-password|passphrase|secret|community(?:-name)?|key-string|pre-shared-key|psksecret|psk|auth-password|priv-password|auth-pwd|priv-pwd|private-key|shared-secret|server-key|api-key|token|enc|md5|authentication-key|sha1|sha256)\s+(?:\d\s+)?)\S.*$`)
var maskKey = regexp.MustCompile(`(?i)^\s*(?:set\s+)?(?:\S+\s+)*?(?:key|username\s+\S+\s+(?:privilege\s+\d+\s+)?secret)\s+(?:\d\s+)?\S`)

// xmlSecret is a PAN-OS element that holds a secret: its text is hidden, the tag is kept.
var xmlSecret = regexp.MustCompile(`(?i)(<(?:phash|password|passphrase|secret|key|private-key|community|auth-password|priv-password|pre-shared-key|shared-secret|api-key|client-secret|authentication-key|enc-key|md5|sha1)(?:\s[^>]*)?>)[^<]+(</)`)

// jsonSecret is a field of a JSON object (an Infoblox export line) whose name says it holds a secret: its string value is hidden.
var jsonSecret = regexp.MustCompile(`(?i)("[a-z0-9_:-]*(?:password|passwd|secret|key|token|community|psk|credential)[a-z0-9_:-]*"\s*:\s*)"(?:[^"\\]|\\.)*"`)

// Mask returns text with the value of every secret replaced by <hidden>.
func Mask(b []byte) []byte {
	lines := strings.Split(string(b), "\n")
	inKey := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "-----BEGIN") && strings.Contains(t, "PRIVATE KEY"):
			inKey = true
			lines[i] = "<hidden private key>"
			continue
		case inKey:
			if strings.HasPrefix(t, "-----END") {
				inKey = false
			}
			lines[i] = ""
			continue
		}
		if strings.HasPrefix(t, "{\"") || (strings.HasPrefix(t, "\"") && strings.Contains(t, "\":")) { // a line of JSON
			lines[i] = jsonSecret.ReplaceAllString(l, `${1}"<hidden>"`)
			continue
		}
		if strings.Contains(l, "</") {
			if r := xmlSecret.ReplaceAllString(l, "${1}<hidden>${2}"); r != l {
				lines[i] = r
				continue
			}
		}
		if m := maskLine.FindStringSubmatch(l); m != nil {
			lines[i] = m[1] + "<hidden>"
		} else if maskKey.MatchString(l) && strings.Contains(strings.ToLower(l), "key ") {
			if f := strings.Fields(l); len(f) > 1 {
				lines[i] = l[:strings.LastIndex(l, f[len(f)-1])] + "<hidden>"
			}
		}
	}
	return []byte(strings.Join(lines, "\n"))
}
