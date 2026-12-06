package backup

import (
	"regexp"
	"strings"
)

// Line is one line of a diff: T is " " (same), "-" (only in a) or "+" (only in b); A and B are 1-based line numbers (0: none).
type Line struct {
	T string `json:"t"`
	S string `json:"s"`
	A int    `json:"a,omitempty"`
	B int    `json:"b,omitempty"`
}

// Hunk is a run of changes with its context.
type Hunk struct {
	Lines []Line `json:"lines"`
}

// Diff is the result of comparing two texts.
type Diff struct {
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Same    bool   `json:"same"`
	Hunks   []Hunk `json:"hunks"`
	Coarse  bool   `json:"coarse,omitempty"` // the texts differ too much for a line by line diff: shown as one removal and one addition
}

// noise are the lines that change by themselves: a time stamp, a byte count.  They are hidden in the view only; what is stored is whole.
var noise = []*regexp.Regexp{
	regexp.MustCompile(`^! Last configuration change at `),
	regexp.MustCompile(`^! NVRAM config last updated at `),
	regexp.MustCompile(`^! No configuration change since last restart`),
	regexp.MustCompile(`^Building configuration\.\.\.`),
	regexp.MustCompile(`^Current configuration : \d+ bytes`),
	regexp.MustCompile(`^ntp clock-period `),
	regexp.MustCompile(`^!Time: `),
	regexp.MustCompile(`^! Time: `),
	regexp.MustCompile(`^#conf_file_ver=`),
	regexp.MustCompile(`^! Running configuration last done at: `),
	regexp.MustCompile(`^! Startup-config last modified at `),
}

func isNoise(l string) bool {
	for _, re := range noise {
		if re.MatchString(l) {
			return true
		}
	}
	return false
}

func split(b []byte, hideNoise bool) []string {
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	ls := strings.Split(s, "\n")
	if !hideNoise {
		return ls
	}
	out := ls[:0:0]
	for _, l := range ls {
		if !isNoise(l) {
			out = append(out, l)
		}
	}
	return out
}

const maxEdit = 3000 // beyond this many edits the middle is not searched (the memory of the search grows with its square)

// Compare diffs a against b with context lines around each change.
func Compare(a, b []byte, hideNoise bool, context int) Diff {
	x, y := split(a, hideNoise), split(b, hideNoise)
	if context < 0 {
		context = 0
	}
	// the same start and end need no search
	pre := 0
	for pre < len(x) && pre < len(y) && x[pre] == y[pre] {
		pre++
	}
	suf := 0
	for suf < len(x)-pre && suf < len(y)-pre && x[len(x)-1-suf] == y[len(y)-1-suf] {
		suf++
	}
	mx, my := x[pre:len(x)-suf], y[pre:len(y)-suf]
	ops, ok := myers(mx, my)
	d := Diff{}
	if !ok {
		d.Coarse = true
		ops = ops[:0]
		for range mx {
			ops = append(ops, '-')
		}
		for range my {
			ops = append(ops, '+')
		}
	}
	// the full script of lines
	var all []Line
	for i := 0; i < pre; i++ {
		all = append(all, Line{T: " ", S: x[i], A: i + 1, B: i + 1})
	}
	ia, ib := pre, pre
	for _, o := range ops {
		switch o {
		case '=':
			all = append(all, Line{T: " ", S: x[ia], A: ia + 1, B: ib + 1})
			ia++
			ib++
		case '-':
			all = append(all, Line{T: "-", S: x[ia], A: ia + 1})
			ia++
			d.Removed++
		case '+':
			all = append(all, Line{T: "+", S: y[ib], B: ib + 1})
			ib++
			d.Added++
		}
	}
	for i := 0; i < suf; i++ {
		all = append(all, Line{T: " ", S: x[ia+i], A: ia + i + 1, B: ib + i + 1})
	}
	d.Same = d.Added == 0 && d.Removed == 0
	// cut into hunks: a change and `context` lines either side; hunks that touch are one
	var cur *Hunk
	last := -1 // index of the last line put in a hunk
	for i, l := range all {
		if l.T == " " {
			continue
		}
		from := i - context
		if from < 0 {
			from = 0
		}
		if cur != nil && from <= last+1 {
			from = last + 1
		} else {
			if cur != nil {
				d.Hunks = append(d.Hunks, *cur)
			}
			cur = &Hunk{}
		}
		for j := from; j <= i; j++ {
			cur.Lines = append(cur.Lines, all[j])
		}
		last = i
		// trailing context after this change, up to the next change
		for j := i + 1; j < len(all) && j <= i+context && all[j].T == " "; j++ {
			if j > last {
				cur.Lines = append(cur.Lines, all[j])
				last = j
			}
		}
	}
	if cur != nil {
		d.Hunks = append(d.Hunks, *cur)
	}
	return d
}

// myers returns the edit script ('=', '-', '+') from x to y; ok is false when more than maxEdit edits are needed.
func myers(x, y []string) (ops []byte, ok bool) {
	n, m := len(x), len(y)
	if n == 0 {
		return []byte(strings.Repeat("+", m)), true
	}
	if m == 0 {
		return []byte(strings.Repeat("-", n)), true
	}
	max := n + m
	if max > maxEdit {
		max = maxEdit
	}
	off := max + 1
	v := make([]int32, 2*max+3)
	// trace[d] is v as it was before round d, only the part round d reads: k from -d-1 to d+1
	var trace [][]int32
	for d := 0; d <= max; d++ {
		snap := make([]int32, 2*d+3)
		copy(snap, v[off-d-1:off+d+2])
		trace = append(trace, snap)
		for k := -d; k <= d; k += 2 {
			var px int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				px = int(v[off+k+1])
			} else {
				px = int(v[off+k-1]) + 1
			}
			py := px - k
			for px < n && py < m && x[px] == y[py] {
				px++
				py++
			}
			v[off+k] = int32(px)
			if px >= n && py >= m {
				return backtrack(n, m, trace), true
			}
		}
	}
	return nil, false
}

// backtrack walks the saved search back from the end (n, m) to the start.
func backtrack(n, m int, trace [][]int32) []byte {
	x, y := n, m
	var rev []byte
	for d := len(trace) - 1; d >= 0; d-- {
		v := trace[d]
		at := func(k int) int { return int(v[k+d+1]) }
		k := x - y
		var pk int
		if k == -d || (k != d && at(k-1) < at(k+1)) {
			pk = k + 1
		} else {
			pk = k - 1
		}
		px := 0
		if d > 0 {
			px = at(pk)
		}
		py := px - pk
		if d == 0 {
			px, py = 0, 0
		}
		for x > px && y > py {
			rev = append(rev, '=')
			x--
			y--
		}
		if d > 0 {
			if x == px {
				rev = append(rev, '+')
				y--
			} else {
				rev = append(rev, '-')
				x--
			}
		}
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}
