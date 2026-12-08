package backup

import (
	"bytes"
	"strings"
)

// Pretty lays out an XML configuration for reading and comparing: PAN-OS sends its own as one long line.  Only line breaks and
// indentation are added (or replaced) between the elements; every tag and every value is copied as it is.  What is not XML, or
// does not close as XML should, is returned unchanged.  The store, and a download, keep the text as the device gave it.
func Pretty(b []byte) []byte {
	s := bytes.TrimSpace(b)
	if len(s) == 0 || s[0] != '<' {
		return b
	}
	var out bytes.Buffer
	var open []string // the names of the elements that are open
	line := func(depth int, parts ...[]byte) {
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(strings.Repeat("  ", min(depth, 40)))
		for _, p := range parts {
			out.Write(p)
		}
	}
	roots := 0
	for i := 0; i < len(s); {
		if s[i] != '<' { // text that is not the whole content of an element (that case is taken with its opening tag)
			j := bytes.IndexByte(s[i:], '<')
			if j < 0 || len(open) == 0 {
				return b
			}
			if t := bytes.TrimSpace(s[i : i+j]); len(t) > 0 {
				line(len(open), t)
			}
			i += j
			continue
		}
		end := tagEnd(s, i)
		if end < 0 {
			return b
		}
		tag := s[i:end]
		i = end
		switch {
		case tag[1] == '!' || tag[1] == '?': // a comment, CDATA, DOCTYPE or the XML declaration
			line(len(open), tag)
		case tag[1] == '/':
			if len(open) == 0 || tagName(tag[2:]) != open[len(open)-1] {
				return b
			}
			open = open[:len(open)-1]
			line(len(open), tag)
		default:
			if len(open) == 0 {
				roots++
			}
			name := tagName(tag[1:])
			if name == "" {
				return b
			}
			if tag[len(tag)-2] == '/' {
				line(len(open), tag)
				continue
			}
			// <name>value</name> stays on one line
			if j := bytes.IndexByte(s[i:], '<'); j >= 0 && i+j+1 < len(s) && s[i+j+1] == '/' {
				if e := tagEnd(s, i+j); e >= 0 && tagName(s[i+j+2:e]) == name {
					line(len(open), tag, s[i:e])
					i = e
					continue
				}
			}
			line(len(open), tag)
			open = append(open, name)
		}
	}
	if len(open) != 0 || roots == 0 {
		return b
	}
	out.WriteByte('\n')
	return out.Bytes()
}

// tagEnd is the index past the tag, comment or section that starts at s[i], or -1 when it does not end.
func tagEnd(s []byte, i int) int {
	for _, p := range [...]struct{ from, to string }{{"<!--", "-->"}, {"<![CDATA[", "]]>"}} {
		if bytes.HasPrefix(s[i:], []byte(p.from)) {
			if j := bytes.Index(s[i+len(p.from):], []byte(p.to)); j >= 0 {
				return i + len(p.from) + j + len(p.to)
			}
			return -1
		}
	}
	var quote byte
	for j := i + 1; j < len(s); j++ {
		switch c := s[j]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '<':
			return -1
		case c == '>':
			if j == i+1 {
				return -1
			}
			return j + 1
		}
	}
	return -1
}

// tagName is the name at the start of what follows "<" or "</".
func tagName(t []byte) string {
	n := bytes.IndexAny(t, " \t\r\n/>")
	if n < 0 {
		n = len(t)
	}
	return string(t[:n])
}
