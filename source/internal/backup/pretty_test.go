package backup

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestPretty(t *testing.T) {
	in := `<config version="11.2.0" note="a>b"><users><entry name="admin"><phash>$5$abc</phash><yes/></entry></users><shared></shared><d>a &amp; b</d><!-- <x> --></config>`
	want := `<config version="11.2.0" note="a>b">
  <users>
    <entry name="admin">
      <phash>$5$abc</phash>
      <yes/>
    </entry>
  </users>
  <shared></shared>
  <d>a &amp; b</d>
  <!-- <x> -->
</config>
`
	got := Pretty([]byte(in))
	if string(got) != want {
		t.Fatalf("got:\n%s", got)
	}
	if string(Pretty(got)) != want {
		t.Error("laying out twice changes it")
	}
	if m := string(Mask(got)); strings.Contains(m, "$5$abc") || !strings.Contains(m, "      <phash><hidden></phash>\n") {
		t.Errorf("masked:\n%s", m)
	}
	// the same tokens, apart from the white space added
	toks := func(b []byte) (s string) {
		d := xml.NewDecoder(bytes.NewReader(b))
		for {
			tk, err := d.RawToken()
			if err == io.EOF {
				return s
			}
			if err != nil {
				t.Fatal(err)
			}
			switch v := tk.(type) {
			case xml.StartElement:
				s += "<" + v.Name.Local
				for _, a := range v.Attr {
					s += " " + a.Name.Local + "=" + a.Value
				}
			case xml.EndElement:
				s += "/" + v.Name.Local
			case xml.CharData:
				s += "[" + strings.TrimSpace(string(v)) + "]"
			}
		}
	}
	if a, b := strings.ReplaceAll(toks([]byte(in)), "[]", ""), strings.ReplaceAll(toks(got), "[]", ""); a != b {
		t.Errorf("content changed:\n%s\n%s", a, b)
	}
	// not XML, or broken: left alone
	for _, s := range []string{"", "hostname sw1\n!\n", "<a><b></a>", "<a>", "</a>", "<a", "<hidden private key>\nx\n", "< not a tag", "<a></a> tail"} {
		if got := string(Pretty([]byte(s))); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}
