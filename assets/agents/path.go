// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agenticons

import (
	"fmt"
	"strconv"
	"strings"
)

// point is a point of the canvas.
type point struct{ x, y float64 }

// segment is one command of a normalized path: absolute M, L, C, Q or Z, with its points (none for Z).
type segment struct {
	cmd byte
	pts []point
}

// pathData is a parsed path: its segments, all absolute, with H and V turned into L, S into C and T into Q.
type pathData []segment

// String writes the path data in its normalized form, which every platform reads alike (SVG d, VectorDrawable
// pathData).
func (p pathData) String() string {
	var b strings.Builder
	for _, s := range p {
		b.WriteByte(s.cmd)
		for i, pt := range s.pts {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(num(pt.x))
			b.WriteByte(' ')
			b.WriteString(num(pt.y))
		}
	}
	return b.String()
}

// points returns every point of the path: end points and control points. A Bézier curve lies inside the convex
// hull of its control points, so when all of them are inside a box the whole path is.
func (p pathData) points() []point {
	var all []point
	for _, s := range p {
		all = append(all, s.pts...)
	}
	return all
}

// pathScanner reads the tokens of SVG path data.
type pathScanner struct {
	s   string
	pos int
}

func (sc *pathScanner) skipSeparators() {
	for sc.pos < len(sc.s) {
		switch sc.s[sc.pos] {
		case ' ', '\t', '\n', '\r', '\f', ',':
			sc.pos++
		default:
			return
		}
	}
}

func (sc *pathScanner) done() bool {
	sc.skipSeparators()
	return sc.pos >= len(sc.s)
}

// command returns the next command letter, if the next token is one.
func (sc *pathScanner) command() (byte, bool) {
	sc.skipSeparators()
	if sc.pos < len(sc.s) {
		c := sc.s[sc.pos]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			if c == 'e' || c == 'E' {
				return 0, false
			}
			sc.pos++
			return c, true
		}
	}
	return 0, false
}

// hasNumber reports whether the next token is a number.
func (sc *pathScanner) hasNumber() bool {
	sc.skipSeparators()
	if sc.pos >= len(sc.s) {
		return false
	}
	c := sc.s[sc.pos]
	return c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9')
}

// number reads one number with the grammar of SVG path data, where "1.5.5" is 1.5 and .5, and "1-2" is 1 and -2.
func (sc *pathScanner) number() (float64, error) {
	sc.skipSeparators()
	start := sc.pos
	i := sc.pos
	if i < len(sc.s) && (sc.s[i] == '-' || sc.s[i] == '+') {
		i++
	}
	digits := 0
	for i < len(sc.s) && sc.s[i] >= '0' && sc.s[i] <= '9' {
		i++
		digits++
	}
	if i < len(sc.s) && sc.s[i] == '.' {
		i++
		for i < len(sc.s) && sc.s[i] >= '0' && sc.s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return 0, fmt.Errorf("expected a number at offset %d", start)
	}
	if i < len(sc.s) && (sc.s[i] == 'e' || sc.s[i] == 'E') {
		j := i + 1
		if j < len(sc.s) && (sc.s[j] == '-' || sc.s[j] == '+') {
			j++
		}
		k := j
		for k < len(sc.s) && sc.s[k] >= '0' && sc.s[k] <= '9' {
			k++
		}
		if k > j {
			i = k
		}
	}
	v, err := strconv.ParseFloat(sc.s[start:i], 64)
	if err != nil {
		return 0, fmt.Errorf("bad number %q at offset %d", sc.s[start:i], start)
	}
	sc.pos = i
	return v, nil
}

// numbers reads n numbers.
func (sc *pathScanner) numbers(n int) ([]float64, error) {
	out := make([]float64, n)
	for i := range out {
		v, err := sc.number()
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// parsePath parses SVG path data into its normalized, absolute form. Arcs are not admitted: whoever adds a logo
// converts them to curves once with their tool, so every platform draws the same geometry.
func parsePath(d string) (pathData, error) {
	sc := &pathScanner{s: d}
	var out pathData
	var cur, start, lastCubic, lastQuad point
	var prev byte
	cmd, ok := sc.command()
	if !ok {
		return nil, fmt.Errorf("path data must start with a moveto command")
	}
	if cmd != 'M' && cmd != 'm' {
		return nil, fmt.Errorf("path data must start with a moveto command, not %q", string(cmd))
	}
	for {
		rel := cmd >= 'a' && cmd <= 'z'
		abs := func(x, y float64) point {
			if rel {
				return point{cur.x + x, cur.y + y}
			}
			return point{x, y}
		}
		upper := cmd &^ 0x20
		switch upper {
		case 'Z':
			out = append(out, segment{cmd: 'Z'})
			cur = start
			prev = 'Z'
		case 'M', 'L', 'H', 'V', 'C', 'S', 'Q', 'T':
			first := true
			for {
				if !first && !sc.hasNumber() {
					break
				}
				var seg segment
				switch upper {
				case 'M', 'L':
					v, err := sc.numbers(2)
					if err != nil {
						return nil, err
					}
					p := abs(v[0], v[1])
					if upper == 'M' && first {
						seg = segment{cmd: 'M', pts: []point{p}}
						start = p
					} else {
						seg = segment{cmd: 'L', pts: []point{p}}
					}
				case 'H':
					v, err := sc.numbers(1)
					if err != nil {
						return nil, err
					}
					p := point{v[0], cur.y}
					if rel {
						p.x += cur.x
					}
					seg = segment{cmd: 'L', pts: []point{p}}
				case 'V':
					v, err := sc.numbers(1)
					if err != nil {
						return nil, err
					}
					p := point{cur.x, v[0]}
					if rel {
						p.y += cur.y
					}
					seg = segment{cmd: 'L', pts: []point{p}}
				case 'C':
					v, err := sc.numbers(6)
					if err != nil {
						return nil, err
					}
					seg = segment{cmd: 'C', pts: []point{abs(v[0], v[1]), abs(v[2], v[3]), abs(v[4], v[5])}}
				case 'S':
					v, err := sc.numbers(4)
					if err != nil {
						return nil, err
					}
					c1 := cur
					if prev == 'C' {
						c1 = point{2*cur.x - lastCubic.x, 2*cur.y - lastCubic.y}
					}
					seg = segment{cmd: 'C', pts: []point{c1, abs(v[0], v[1]), abs(v[2], v[3])}}
				case 'Q':
					v, err := sc.numbers(4)
					if err != nil {
						return nil, err
					}
					seg = segment{cmd: 'Q', pts: []point{abs(v[0], v[1]), abs(v[2], v[3])}}
				case 'T':
					v, err := sc.numbers(2)
					if err != nil {
						return nil, err
					}
					c := cur
					if prev == 'Q' {
						c = point{2*cur.x - lastQuad.x, 2*cur.y - lastQuad.y}
					}
					seg = segment{cmd: 'Q', pts: []point{c, abs(v[0], v[1])}}
				}
				out = append(out, seg)
				cur = seg.pts[len(seg.pts)-1]
				switch seg.cmd {
				case 'C':
					lastCubic = seg.pts[1]
				case 'Q':
					lastQuad = seg.pts[0]
				}
				prev = seg.cmd
				first = false
			}
		case 'A':
			return nil, fmt.Errorf("arc commands are not admitted: convert the arcs to curves")
		default:
			return nil, fmt.Errorf("unknown path command %q", string(cmd))
		}
		if sc.done() {
			break
		}
		next, ok := sc.command()
		if !ok {
			return nil, fmt.Errorf("unexpected data at offset %d", sc.pos)
		}
		cmd = next
	}
	return out, nil
}
