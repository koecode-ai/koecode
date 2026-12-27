// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package linediff

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

func ptr(s string) *string { return &s }

// numbered is lines first..last, "l<n>\n" each.
func numbered(first, last int) string {
	var b strings.Builder
	for i := first; i <= last; i++ {
		fmt.Fprintf(&b, "l%d\n", i)
	}
	return b.String()
}

func TestCompute(t *testing.T) {
	ten := numbered(1, 10)
	cases := []struct {
		name       string
		old        *string
		new        string
		want       []koewire.DiffHunk
		adds, dels int
		newFile    bool
	}{
		{
			name: "one hunk",
			old:  ptr(ten),
			new:  strings.Replace(ten, "l5\n", "five\n", 1),
			want: []koewire.DiffHunk{{OldStart: 2, OldLines: 7, NewStart: 2, NewLines: 7,
				Lines: []string{" l2", " l3", " l4", "-l5", "+five", " l6", " l7", " l8"}}},
			adds: 1, dels: 1,
		},
		{
			name: "two hunks",
			old:  ptr(numbered(1, 20)),
			new:  strings.Replace(strings.Replace(numbered(1, 20), "l2\n", "two\n", 1), "l18\n", "", 1),
			want: []koewire.DiffHunk{
				{OldStart: 1, OldLines: 5, NewStart: 1, NewLines: 5,
					Lines: []string{" l1", "-l2", "+two", " l3", " l4", " l5"}},
				{OldStart: 15, OldLines: 6, NewStart: 15, NewLines: 5,
					Lines: []string{" l15", " l16", " l17", "-l18", " l19", " l20"}},
			},
			adds: 1, dels: 2,
		},
		{
			name: "changes close together are one hunk",
			old:  ptr(ten),
			new:  strings.Replace(strings.Replace(ten, "l2\n", "two\n", 1), "l9\n", "nine\n", 1),
			want: []koewire.DiffHunk{{OldStart: 1, OldLines: 10, NewStart: 1, NewLines: 10,
				Lines: []string{" l1", "-l2", "+two", " l3", " l4", " l5", " l6", " l7", " l8", "-l9", "+nine", " l10"}}},
			adds: 2, dels: 2,
		},
		{
			name: "new file",
			old:  nil,
			new:  "a\nb\n",
			want: []koewire.DiffHunk{{OldStart: 0, OldLines: 0, NewStart: 1, NewLines: 2, Lines: []string{"+a", "+b"}}},
			adds: 2, newFile: true,
		},
		{
			name: "new empty file",
			old:  nil,
			new:  "",
			want: []koewire.DiffHunk{}, newFile: true,
		},
		{
			name: "no changes",
			old:  ptr(ten),
			new:  ten,
			want: []koewire.DiffHunk{},
		},
		{
			name: "lines added at the end",
			old:  ptr("a\nb\n"),
			new:  "a\nb\nc\n",
			want: []koewire.DiffHunk{{OldStart: 1, OldLines: 2, NewStart: 1, NewLines: 3, Lines: []string{" a", " b", "+c"}}},
			adds: 1,
		},
		{
			name: "everything removed",
			old:  ptr("a\nb\n"),
			new:  "",
			want: []koewire.DiffHunk{{OldStart: 1, OldLines: 2, NewStart: 0, NewLines: 0, Lines: []string{"-a", "-b"}}},
			dels: 2,
		},
		{
			name: "last line gains its break",
			old:  ptr("a\nb"),
			new:  "a\nb\n",
			want: []koewire.DiffHunk{{OldStart: 1, OldLines: 2, NewStart: 1, NewLines: 2, Lines: []string{" a", "-b", "+b"}}},
			adds: 1, dels: 1,
		},
		{
			name: "a change inside a line",
			old:  ptr("x\nhello world\ny\n"),
			new:  "x\nhello there\ny\n",
			want: []koewire.DiffHunk{{OldStart: 1, OldLines: 3, NewStart: 1, NewLines: 3,
				Lines: []string{" x", "-hello world", "+hello there", " y"}}},
			adds: 1, dels: 1,
		},
		{
			name: "CRLF lines are shown without their break",
			old:  ptr("a\r\nb\r\n"),
			new:  "a\r\nc\r\n",
			want: []koewire.DiffHunk{{OldStart: 1, OldLines: 2, NewStart: 1, NewLines: 2, Lines: []string{" a", "-b", "+c"}}},
			adds: 1, dels: 1,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Compute(c.old, c.new)
			if !reflect.DeepEqual(r.Hunks, c.want) {
				t.Errorf("hunks\n got %+v\nwant %+v", r.Hunks, c.want)
			}
			if r.Additions != c.adds || r.Deletions != c.dels {
				t.Errorf("counts +%d -%d, want +%d -%d", r.Additions, r.Deletions, c.adds, c.dels)
			}
			if r.IsNewFile != c.newFile || r.Truncated {
				t.Errorf("new file %v truncated %v", r.IsNewFile, r.Truncated)
			}
			checkCounts(t, r)
		})
	}
}

// checkCounts checks that each hunk's line counts and the result's counts
// are those of its lines.
func checkCounts(t *testing.T, r Result) {
	t.Helper()
	adds, dels := 0, 0
	for _, h := range r.Hunks {
		var o, n int64
		for _, l := range h.Lines {
			switch l[0] {
			case ' ':
				o++
				n++
			case '-':
				o++
				dels++
			case '+':
				n++
				adds++
			default:
				t.Fatalf("line without prefix %q", l)
			}
		}
		if o != h.OldLines || n != h.NewLines {
			t.Errorf("hunk %+v counts %d/%d, its lines %d/%d", h, h.OldLines, h.NewLines, o, n)
		}
	}
	if adds != r.Additions || dels != r.Deletions {
		t.Errorf("counts +%d -%d, the hunks' lines +%d -%d", r.Additions, r.Deletions, adds, dels)
	}
}

// apply is old with the hunks applied, old and the result as lines without
// their breaks.
func apply(t *testing.T, old []string, hunks []koewire.DiffHunk) []string {
	t.Helper()
	var out []string
	at := 0 // next old line, 0-based
	for _, h := range hunks {
		start := int(h.OldStart) - 1
		if h.OldLines == 0 {
			start = int(h.OldStart)
		}
		if start < at {
			t.Fatalf("hunk %+v overlaps the one before", h)
		}
		out = append(out, old[at:start]...)
		at = start
		for _, l := range h.Lines {
			switch l[0] {
			case ' ':
				if old[at] != l[1:] {
					t.Fatalf("context %q, old line %d is %q", l, at+1, old[at])
				}
				out = append(out, l[1:])
				at++
			case '-':
				if old[at] != l[1:] {
					t.Fatalf("removed %q, old line %d is %q", l, at+1, old[at])
				}
				at++
			case '+':
				out = append(out, l[1:])
			}
		}
	}
	return append(out, old[at:]...)
}

// Random edits of a text of few distinct lines (many equal lines, the hard
// case for a line diff): the hunks applied to the old text give the new one.
func TestComputeApplies(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	words := []string{"a", "b", "c", "{", "}", ""}
	gen := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = words[rng.Intn(len(words))]
		}
		return out
	}
	join := func(lines []string) string {
		if len(lines) == 0 {
			return ""
		}
		return strings.Join(lines, "\n") + "\n"
	}
	for i := 0; i < 500; i++ {
		old := gen(rng.Intn(40))
		next := append([]string(nil), old...)
		for e := rng.Intn(6); e > 0; e-- {
			at := 0
			if len(next) > 0 {
				at = rng.Intn(len(next))
			}
			switch rng.Intn(3) {
			case 0:
				next = append(next[:at], append(gen(1+rng.Intn(3)), next[at:]...)...)
			case 1:
				if len(next) > 0 {
					next = append(next[:at], next[at+1:]...)
				}
			case 2:
				if len(next) > 0 {
					next[at] = words[rng.Intn(len(words))]
				}
			}
		}
		r := Compute(ptr(join(old)), join(next))
		checkCounts(t, r)
		got := apply(t, old, r.Hunks)
		if strings.Join(got, "\n") != strings.Join(next, "\n") || len(got) != len(next) {
			t.Fatalf("old %q new %q: applied %q (hunks %+v)", old, next, got, r.Hunks)
		}
	}
}

// encodedItem is the size of a chat.upsert of a tool item with the diff, in
// MessagePack.
func encodedItem(t *testing.T, d *koewire.Diff) int {
	t.Helper()
	kind := koewire.ChatToolKindEdit
	item := koewire.ChatItem{ID: "item", SessionID: "session", Rev: 1, Ts: 1, Kind: koewire.ChatItemKindTool,
		Tool: &koewire.ChatTool{ToolUseID: "call", Name: "edit", State: koewire.ChatToolStateSucceeded, Kind: &kind, Diff: d}}
	b, err := koewire.Encode(koewire.Frame{Msg: &koewire.ChatUpsert{Item: item}})
	if err != nil {
		t.Fatal(err)
	}
	return len(b)
}

// An agent's diff of any size: the work is bounded, and the item published
// with it stays under 256 KiB, its diff cut.
func TestComputeHuge(t *testing.T) {
	const mib = 1 << 20
	rng := rand.New(rand.NewSource(2))
	randomLines := func(size int) string {
		var b strings.Builder
		for b.Len() < size {
			fmt.Fprintf(&b, "%x\n", rng.Int63())
		}
		return b.String()
	}
	repeat := func(s string, size int) string { return strings.Repeat(s, size/len(s)) }
	hundredK := numbered(1, 100000)
	cases := []struct {
		name      string
		old, new  string
		truncated bool
	}{
		{"5 MiB of different lines", randomLines(5 * mib), randomLines(5 * mib), true},
		{"100000 lines all changed", hundredK, strings.ReplaceAll(hundredK, "l", "m"), true},
		{"100000 lines every tenth changed", hundredK, strings.ReplaceAll(hundredK, "0\n", "0!\n"), true},
		{"5 MiB of line breaks", repeat("\n", 5*mib), repeat("x\n", 5*mib), true},
		{"one line of 5 MiB", repeat("a", 5*mib), repeat("b", 5*mib), true},
		// 80000 lines, few edits: Myers finds them exactly.
		{"repeated lines swapped", repeat("a\nb\n", 4*40000), repeat("b\na\n", 4*40000), false},
		// 30000 lines each, too many edits for Myers: the fallback.
		{"many equal lines, many edits", strings.Repeat("a\n", 30000), strings.Repeat("a\nb\n", 15000), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			r := Compute(ptr(c.old), c.new)
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("took %v", d)
			}
			if r.Truncated != c.truncated {
				t.Errorf("truncated %v", r.Truncated)
			}
			if len(r.Hunks) == 0 {
				t.Errorf("no hunks")
			}
			checkCounts(t, r)
			d := r.Diff("big.txt")
			if (d.Truncated != nil && *d.Truncated) != c.truncated {
				t.Errorf("Diff.truncated %v", d.Truncated)
			}
			if !c.truncated {
				old := strings.Split(strings.TrimSuffix(c.old, "\n"), "\n")
				got := apply(t, old, r.Hunks)
				if strings.Join(got, "\n")+"\n" != c.new {
					t.Errorf("the hunks applied do not give the new text")
				}
			}
			if n := encodedItem(t, d); n > 256<<10 {
				t.Errorf("item is %d bytes", n)
			}
		})
	}
	t.Run("new file of 5 MiB", func(t *testing.T) {
		r := Compute(nil, randomLines(5*mib))
		if !r.Truncated || !r.IsNewFile || r.Deletions != 0 {
			t.Errorf("truncated %v new %v deletions %d", r.Truncated, r.IsNewFile, r.Deletions)
		}
		if n := encodedItem(t, r.Diff("big.txt")); n > 256<<10 {
			t.Errorf("item is %d bytes", n)
		}
	})
}

// A small change in a big file is found exactly, not cut.
func TestComputeSmallChangeInBigFile(t *testing.T) {
	old := numbered(1, 100000)
	r := Compute(ptr(old), strings.Replace(old, "l50000\n", "fifty thousand\n", 1))
	want := []koewire.DiffHunk{{OldStart: 49997, OldLines: 7, NewStart: 49997, NewLines: 7,
		Lines: []string{" l49997", " l49998", " l49999", "-l50000", "+fifty thousand", " l50001", " l50002", " l50003"}}}
	if r.Truncated || !reflect.DeepEqual(r.Hunks, want) {
		t.Errorf("truncated %v hunks %+v", r.Truncated, r.Hunks)
	}
}

// A long line keeps its start and marks the diff cut; a line that is not
// UTF-8 comes out valid.
func TestComputeLongLine(t *testing.T) {
	long := strings.Repeat("é", MaxLineBytes)
	r := Compute(ptr("a\n"), "a\n"+long+"\n\xff\xfe\n")
	if !r.Truncated || len(r.Hunks) != 1 {
		t.Fatalf("truncated %v hunks %d", r.Truncated, len(r.Hunks))
	}
	lines := r.Hunks[0].Lines
	if len(lines[1]) > MaxLineBytes || !strings.HasPrefix(lines[1], "+éé") || strings.ContainsRune(lines[1], '�') {
		t.Errorf("long line cut to %d bytes, %q…", len(lines[1]), lines[1][:10])
	}
	if lines[2] != "+�" {
		t.Errorf("invalid line is %q", lines[2])
	}
}
