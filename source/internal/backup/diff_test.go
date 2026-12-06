package backup

import (
	"math/rand"
	"strings"
	"testing"
)

// apply rebuilds b from a and a diff made with all the context, to prove the script is right.
func rebuild(d Diff, a []string) []string {
	var out []string
	for _, h := range d.Hunks {
		for _, l := range h.Lines {
			if l.T != "-" {
				out = append(out, l.S)
			}
		}
	}
	return out
}

func TestCompareBasics(t *testing.T) {
	a := "a\nb\nc\nd\ne\n"
	b := "a\nB\nc\nd\ne\nf\n"
	d := Compare([]byte(a), []byte(b), false, 1)
	if d.Added != 2 || d.Removed != 1 || d.Same {
		t.Fatalf("got %+v", d)
	}
	if !Compare([]byte(a), []byte(a), false, 3).Same {
		t.Fatal("same text is not same")
	}
	if d := Compare(nil, []byte("x\ny\n"), false, 3); d.Added != 2 || d.Removed != 0 {
		t.Fatalf("empty to text: %+v", d)
	}
}

func TestCompareNoise(t *testing.T) {
	a := "! Last configuration change at 10:00:00 UTC Mon Jan 1 2026\nhostname sw\n"
	b := "! Last configuration change at 11:30:00 UTC Tue Jan 2 2026\nhostname sw\n"
	if !Compare([]byte(a), []byte(b), true, 3).Same {
		t.Fatal("noise should be hidden")
	}
	if Compare([]byte(a), []byte(b), false, 3).Same {
		t.Fatal("noise must show when asked")
	}
}

func TestCompareRandom(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 300; i++ {
		var a, b []string
		for j := 0; j < r.Intn(60); j++ {
			a = append(a, string(rune('a'+r.Intn(6))))
		}
		for j := 0; j < r.Intn(60); j++ {
			b = append(b, string(rune('a'+r.Intn(6))))
		}
		d := Compare([]byte(strings.Join(a, "\n")), []byte(strings.Join(b, "\n")), false, 1<<20)
		got := rebuild(d, a)
		want := split([]byte(strings.Join(b, "\n")), false)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("case %d: rebuilt %v want %v (a=%v)", i, got, want, a)
		}
		// the number of removed lines + kept lines is a's length
		if d.Removed+countSame(d) != len(split([]byte(strings.Join(a, "\n")), false)) && len(d.Hunks) > 0 {
			t.Fatalf("case %d: counts off", i)
		}
	}
}

func countSame(d Diff) int {
	n := 0
	for _, h := range d.Hunks {
		for _, l := range h.Lines {
			if l.T == " " {
				n++
			}
		}
	}
	return n
}

func TestCompareLarge(t *testing.T) {
	var a, b []string
	for i := 0; i < 50000; i++ {
		a = append(a, "line "+string(rune('a'+i%26))+strings.Repeat("x", i%7))
	}
	b = append(b, a...)
	b[100], b[40000] = "changed", "changed too"
	d := Compare([]byte(strings.Join(a, "\n")), []byte(strings.Join(b, "\n")), false, 3)
	if d.Added != 2 || d.Removed != 2 || len(d.Hunks) != 2 || d.Coarse {
		t.Fatalf("%+v", d.Added)
	}
}

func TestSealer(t *testing.T) {
	s, err := NewSealer([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := s.Seal([]byte("enable secret 5 abc"), "sw/1")
	if strings.Contains(string(c), "enable") {
		t.Fatal("plain text in the sealed file")
	}
	if p, err := s.Open(c, "sw/1"); err != nil || string(p) != "enable secret 5 abc" {
		t.Fatal(err)
	}
	if _, err := s.Open(c, "sw/2"); err == nil {
		t.Fatal("a file moved to another name must not open")
	}
	if _, err := NewSealer(nil); err == nil {
		t.Fatal("empty secret")
	}
}
