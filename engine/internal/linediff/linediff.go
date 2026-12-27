// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package linediff is the engine's one line diff: the hunks between an
// edit's old and new text, as the chat shows them (koewire.DiffHunk), with
// Context lines of context around each change, as git writes them. Every
// provider that gets an edit as two texts (ACP's diff blocks) computes its
// diff here.
//
// The texts come from the agent, so they are not trusted: the work is
// bounded in time and memory whatever their size, and the result in bytes.
// The common lines at both ends are trimmed first, without splitting the
// texts; what is left is diffed with Myers' algorithm up to a bound of
// edits and work, and past it (or past maxLines lines) shown as all of the
// old lines removed and all of the new ones added, which is a correct diff,
// only not the shortest. The hunks then hold at most MaxBytes, each line at
// most MaxLineBytes; what does not fit is left out and Truncated says so.
//
// Nothing here opens a file: the texts are all there is.
package linediff

import (
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/wire/koewire"
)

const (
	// Context is how many unchanged lines a hunk shows around its changes.
	// Two changes with at most 2*Context unchanged lines between them are
	// one hunk.
	Context = 3
	// MaxBytes bounds the hunks' lines in bytes, with the MessagePack
	// overhead of each line and each hunk counted: a chat item with the
	// diff stays under 256 KiB encoded.
	MaxBytes = 192 << 10
	// MaxLineBytes bounds one line of a hunk, its prefix included: a longer
	// one keeps its start, and the diff is Truncated.
	MaxLineBytes = 4 << 10

	// lineCost and hunkCost are the MessagePack bytes a line and a hunk
	// take beside the line's own text: a str16 header (lines are shorter
	// than 64 KiB), and a hunk's map with its keys and four integers.
	lineCost = 3
	hunkCost = 128

	// maxLines is the most lines each side's changed part may have for
	// Myers; maxD the most edits it looks for and maxWork the most steps
	// it takes. Its memory is about maxD² ints (8 MB) for the trace and a
	// few words per line.
	maxLines = 100_000
	maxD     = 1000
	maxWork  = 10_000_000
)

// Result is a diff's hunks and its counts.
type Result struct {
	// Hunks are the hunks in order; empty (not nil) when nothing changed.
	Hunks []koewire.DiffHunk
	// IsNewFile: there was no old text.
	IsNewFile bool
	// Truncated: the hunks hold only the diff's first part, or a line was
	// cut.
	Truncated bool
	// Additions and Deletions are the + and - lines of Hunks: the lines
	// shown, also when the diff is Truncated.
	Additions, Deletions int
}

// Diff is the result as a chat item's diff of the file filePath (already
// relative to the session's folder or absolute, see provider.RelPath).
func (r Result) Diff(filePath string) *koewire.Diff {
	d := &koewire.Diff{FilePath: filePath, IsNewFile: r.IsNewFile, Hunks: r.Hunks}
	if r.Truncated {
		t := true
		d.Truncated = &t
	}
	return d
}

// Compute diffs oldText (nil for a new file: every line is added) and
// newText, by lines. A line is compared with its line break, so a last line
// that gains or loses its break is a changed line; it is shown without it.
func Compute(oldText *string, newText string) Result {
	r := Result{Hunks: []koewire.DiffHunk{}, IsNewFile: oldText == nil}
	old := ""
	if oldText != nil {
		old = *oldText
	}
	if old == newText {
		return r
	}

	// The common lines at both ends, by bytes and on line boundaries: the
	// same in both texts.
	p := commonPrefix(old, newText)
	p = strings.LastIndexByte(old[:p], '\n') + 1
	s := commonSuffix(old[p:], newText[p:])
	lo, ln := len(old)-s, len(newText)-s
	if !(lineStart(old, lo, p) && lineStart(newText, ln, p)) {
		if j := strings.IndexByte(old[lo:], '\n'); j < 0 {
			lo, ln = len(old), len(newText)
		} else {
			lo, ln = lo+j+1, ln+j+1
		}
	}
	oldMid, newMid := old[p:lo], newText[p:ln]

	// Up to Context lines on each side of the changed part: the first
	// hunk's leading and the last one's trailing context.
	cb := p
	for i := 0; i < Context && cb > 0; i++ {
		cb = strings.LastIndexByte(old[:cb-1], '\n') + 1
	}
	before := old[cb:p]
	after := old[lo:]
	ca := 0
	for i := 0; i < Context && ca < len(after); i++ {
		if j := strings.IndexByte(after[ca:], '\n'); j < 0 {
			ca = len(after)
		} else {
			ca += j + 1
		}
	}
	after = after[:ca]
	base := strings.Count(old[:cb], "\n")

	b := builder{oldNo: base, newNo: base}
	ops, cut := diffOps(before, oldMid, newMid, after)
	b.build(ops)
	r.Hunks, r.Additions, r.Deletions = b.hunks, b.adds, b.dels
	r.Truncated = b.truncated || cut
	return r
}

// commonPrefix is the length of the bytes a and b start with.
func commonPrefix(a, b string) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

// commonSuffix is the length of the bytes a and b end with.
func commonSuffix(a, b string) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[len(a)-1-i] == b[len(b)-1-i] {
		i++
	}
	return i
}

// lineStart tells whether i starts a line of t, where p (a line start) is
// the end of the common prefix.
func lineStart(t string, i, p int) bool { return i == p || t[i-1] == '\n' }

// op is one line of the edit script: ' ' kept, '-' removed, '+' added.
type op struct {
	kind byte
	line string
}

// diffOps is the edit script of the changed parts oldMid and newMid between
// the context lines before and after. cut: the script was cut short (only
// in the fallback, where its first part is all the hunks can hold).
func diffOps(before, oldMid, newMid, after string) (ops []op, cut bool) {
	ops = appendLines(ops, ' ', before, -1)
	if a, ok := splitLines(oldMid, maxLines); ok && oldMid != "" && newMid != "" {
		if bl, ok := splitLines(newMid, maxLines); ok {
			if mid, ok := myers(a, bl); ok {
				ops = append(ops, mid...)
				return appendLines(ops, ' ', after, -1), false
			}
		}
	}
	// All removed, then all added: past the bounds, or exact when one side
	// is empty. Only as many lines as MaxBytes can hold are taken.
	limit := MaxBytes/(lineCost+1) + 1
	var n int
	for _, part := range []struct {
		kind byte
		text string
	}{{'-', oldMid}, {'+', newMid}, {' ', after}} {
		had := len(ops)
		ops = appendLines(ops, part.kind, part.text, limit-n)
		n += len(ops) - had
		if n >= limit {
			return ops, true
		}
	}
	return ops, false
}

// appendLines appends the lines of text as ops of kind, at most max of them
// (no bound when max < 0).
func appendLines(ops []op, kind byte, text string, max int) []op {
	for n := 0; text != "" && n != max; n++ {
		j := strings.IndexByte(text, '\n') + 1
		if j == 0 {
			j = len(text)
		}
		ops = append(ops, op{kind, text[:j]})
		text = text[j:]
	}
	return ops
}

// splitLines is text's lines, each with its line break; false when it has
// more than max of them.
func splitLines(text string, max int) ([]string, bool) {
	if strings.Count(text, "\n") > max {
		return nil, false
	}
	var lines []string
	for text != "" {
		j := strings.IndexByte(text, '\n') + 1
		if j == 0 {
			j = len(text)
		}
		lines = append(lines, text[:j])
		text = text[j:]
	}
	return lines, true
}

// myers is the shortest edit script from a to b (Myers, 1986), false when
// it needs more than maxD edits or maxWork steps.
func myers(a, b []string) ([]op, bool) {
	ids := make(map[string]int, len(a)+len(b))
	intern := func(lines []string) []int {
		out := make([]int, len(lines))
		for i, l := range lines {
			id, ok := ids[l]
			if !ok {
				id = len(ids)
				ids[l] = id
			}
			out[i] = id
		}
		return out
	}
	x0, y0 := intern(a), intern(b)
	n, m := len(x0), len(y0)
	dmax := min(n+m, maxD)
	off := dmax + 1
	v := make([]int, 2*dmax+3)
	// trace[d] is v over the diagonals -d..d after step d.
	var trace [][]int
	work := 0
	for d := 0; d <= dmax; d++ {
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			xs := x
			for x < n && y < m && x0[x] == y0[y] {
				x++
				y++
			}
			work += x - xs + 1
			v[off+k] = x
			if x >= n && y >= m {
				return backtrack(a, b, trace, d), true
			}
		}
		if work > maxWork {
			return nil, false
		}
		trace = append(trace, append([]int(nil), v[off-d:off+d+1]...))
	}
	return nil, false
}

// backtrack walks myers' trace back from the end, which it reached at step
// d, and gives the edit script in order.
func backtrack(a, b []string, trace [][]int, d int) []op {
	at := func(d, k int) int { return trace[d][k+d] }
	ops := make([]op, 0, len(a)+d)
	x, y := len(a), len(b)
	for ; d > 0; d-- {
		k := x - y
		var pk int
		if k == -d || (k != d && at(d-1, k-1) < at(d-1, k+1)) {
			pk = k + 1
		} else {
			pk = k - 1
		}
		px := at(d-1, pk)
		py := px - pk
		for x > px && y > py {
			x--
			y--
			ops = append(ops, op{' ', a[x]})
		}
		if x == px {
			y--
			ops = append(ops, op{'+', b[y]})
		} else {
			x--
			ops = append(ops, op{'-', a[x]})
		}
	}
	for x > 0 {
		x--
		ops = append(ops, op{' ', a[x]})
	}
	for i, j := 0, len(ops)-1; i < j; i, j = i+1, j-1 {
		ops[i], ops[j] = ops[j], ops[i]
	}
	return ops
}

// builder groups an edit script into hunks within MaxBytes.
type builder struct {
	hunks      []koewire.DiffHunk
	used       int
	adds, dels int
	truncated  bool
	// oldNo and newNo are the lines of each side before the next op.
	oldNo, newNo int
}

// build turns ops into hunks: each change with up to Context kept lines
// around it, two changes Context*2 kept lines apart or closer in one hunk.
func (b *builder) build(ops []op) {
	i := 0
	for !b.truncated {
		c := i
		for c < len(ops) && ops[c].kind == ' ' {
			c++
		}
		if c == len(ops) {
			return
		}
		s := max(i, c-Context)
		b.skip(ops[i:s])
		e := c
		for {
			for e < len(ops) && ops[e].kind != ' ' {
				e++
			}
			r := e
			for r < len(ops) && ops[r].kind == ' ' {
				r++
			}
			if r < len(ops) && r-e <= 2*Context {
				e = r
				continue
			}
			e = min(e+Context, r)
			break
		}
		b.hunk(ops[s:e])
		i = e
	}
}

// skip counts kept lines that no hunk shows.
func (b *builder) skip(ops []op) {
	b.oldNo += len(ops)
	b.newNo += len(ops)
}

// hunk adds the hunk of ops, as much of it as fits.
func (b *builder) hunk(ops []op) {
	if b.used+hunkCost > MaxBytes {
		b.truncated = true
		return
	}
	b.used += hunkCost
	h := koewire.DiffHunk{Lines: make([]string, 0, len(ops))}
	oldStart, newStart := b.oldNo, b.newNo
	changed := false
	for _, o := range ops {
		line, cut := display(o)
		if b.used+len(line)+lineCost > MaxBytes {
			b.truncated = true
			break
		}
		b.used += len(line) + lineCost
		b.truncated = b.truncated || cut
		h.Lines = append(h.Lines, line)
		switch o.kind {
		case ' ':
			h.OldLines++
			h.NewLines++
		case '-':
			h.OldLines++
			b.dels++
			changed = true
		case '+':
			h.NewLines++
			b.adds++
			changed = true
		}
	}
	b.oldNo += int(h.OldLines)
	b.newNo += int(h.NewLines)
	if !changed {
		// Cut before its first change: only context, which says nothing.
		return
	}
	// As git numbers them: the first line, or the line before when the
	// hunk has none of that side.
	h.OldStart, h.NewStart = int64(oldStart), int64(newStart)
	if h.OldLines > 0 {
		h.OldStart++
	}
	if h.NewLines > 0 {
		h.NewStart++
	}
	b.hunks = append(b.hunks, h)
}

// display is an op's line as a hunk shows it: its prefix and its text
// without the line break, valid UTF-8, at most MaxLineBytes; cut when it
// was longer.
func display(o op) (string, bool) {
	line := strings.TrimSuffix(o.line, "\n")
	line = strings.TrimSuffix(line, "\r")
	cut := false
	if len(line)+1 > MaxLineBytes {
		n := MaxLineBytes - 1
		for n > 0 && !utf8.RuneStart(line[n]) {
			n--
		}
		line, cut = line[:n], true
	}
	if !utf8.ValidString(line) {
		line = strings.ToValidUTF8(line, "�")
		if len(line)+1 > MaxLineBytes {
			// Each replaced byte may grow to three: cut again.
			n := MaxLineBytes - 1
			for n > 0 && !utf8.RuneStart(line[n]) {
				n--
			}
			line, cut = line[:n], true
		}
	}
	return string(o.kind) + line, cut
}
