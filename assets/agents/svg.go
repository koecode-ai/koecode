// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agenticons

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

const svgNamespace = "http://www.w3.org/2000/svg"

// The two variants of every icon, the two top-level groups of its SVG.
const (
	lightGroup = "light"
	darkGroup  = "dark"
)

// Icon is one validated icon of the source: its id (the file name) and its two variants.
type Icon struct {
	ID        string
	gradients []gradient // in source order
	light     variant
	dark      variant
}

// variant is the whole icon for one appearance: the tile and the shapes of the brand.
type variant struct {
	tile   paint
	shapes []shape
}

// paint is a solid colour (#rrggbb) or a reference to a gradient of the icon.
type paint struct {
	color    string
	gradient string
}

// shape is one path of the brand.
type shape struct {
	path    pathData
	fill    paint
	opacity float64 // 1 when not given
	evenOdd bool
}

// gradient is a linear or radial gradient in user space.
type gradient struct {
	id             string
	radial         bool
	x1, y1, x2, y2 float64
	cx, cy, r      float64
	stops          []stop
}

type stop struct {
	offset  float64
	color   string
	opacity float64
}

// node is an element of the parsed SVG.
type node struct {
	name     string
	attrs    map[string]string
	order    []string // attribute names in source order, for deterministic messages
	children []*node
}

var (
	gradientIDPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
	hexColorPattern   = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
	urlPaintPattern   = regexp.MustCompile(`^url\(#([A-Za-z_][A-Za-z0-9_-]*)\)$`)
)

// parseXML reads the SVG into a tree of elements. Only elements of the SVG namespace, whitespace and comments are
// admitted: no text, no DOCTYPE, no attributes of other namespaces (an editor's own metadata must be removed).
func parseXML(data []byte) (*node, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []*node
	var root *node
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("not well-formed XML: %v", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Space != svgNamespace {
				return nil, fmt.Errorf("element <%s> is not in the SVG namespace", t.Name.Local)
			}
			n := &node{name: t.Name.Local, attrs: map[string]string{}}
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns") {
					continue
				}
				if a.Name.Space != "" {
					return nil, fmt.Errorf("attribute %s:%s of <%s> is not admitted", a.Name.Space, a.Name.Local, n.name)
				}
				n.attrs[a.Name.Local] = strings.TrimSpace(a.Value)
				n.order = append(n.order, a.Name.Local)
			}
			if len(stack) == 0 {
				if root != nil {
					return nil, fmt.Errorf("more than one root element")
				}
				root = n
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(bytes.TrimSpace(t)) > 0 {
				return nil, fmt.Errorf("text content is not admitted")
			}
		case xml.Directive:
			return nil, fmt.Errorf("XML directives (DOCTYPE, entities) are not admitted")
		case xml.Comment, xml.ProcInst:
		}
	}
	if root == nil {
		return nil, fmt.Errorf("empty document")
	}
	return root, nil
}

// checkAttrs rejects any attribute of n outside allowed, and any required one missing.
func checkAttrs(n *node, allowed []string, required ...string) error {
	for _, name := range n.order {
		ok := false
		for _, a := range allowed {
			if a == name {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("attribute %q is not admitted on <%s>", name, n.name)
		}
	}
	for _, r := range required {
		if _, ok := n.attrs[r]; !ok {
			return fmt.Errorf("<%s> needs the attribute %q", n.name, r)
		}
	}
	return nil
}

func parseNumber(n *node, attr string) (float64, error) {
	v, err := strconv.ParseFloat(n.attrs[attr], 64)
	if err != nil {
		return 0, fmt.Errorf("attribute %q of <%s> is not a number: %q", attr, n.name, n.attrs[attr])
	}
	return v, nil
}

// expectNumber checks that an optional attribute, if present, has the value want.
func expectNumber(n *node, attr string, want float64, present bool) error {
	if _, ok := n.attrs[attr]; !ok {
		if present {
			return fmt.Errorf("<%s> needs the attribute %q", n.name, attr)
		}
		return nil
	}
	v, err := parseNumber(n, attr)
	if err != nil {
		return err
	}
	if v != want {
		return fmt.Errorf("attribute %q of <%s> must be %s, not %s", attr, n.name, num(want), n.attrs[attr])
	}
	return nil
}

func parseOpacity(n *node, attr string) (float64, error) {
	if _, ok := n.attrs[attr]; !ok {
		return 1, nil
	}
	v, err := parseNumber(n, attr)
	if err != nil {
		return 0, err
	}
	if v < 0 || v > 1 {
		return 0, fmt.Errorf("attribute %q of <%s> must be between 0 and 1", attr, n.name)
	}
	return v, nil
}

// normalizeColor turns #rgb and #rrggbb into lower-case #rrggbb.
func normalizeColor(s string) (string, bool) {
	if !hexColorPattern.MatchString(s) {
		return "", false
	}
	s = strings.ToLower(s)
	if len(s) == 4 {
		s = "#" + strings.Repeat(s[1:2], 2) + strings.Repeat(s[2:3], 2) + strings.Repeat(s[3:4], 2)
	}
	return s, true
}

func parsePaint(n *node, attr string, gradients map[string]gradient) (paint, error) {
	v := n.attrs[attr]
	if c, ok := normalizeColor(v); ok {
		return paint{color: c}, nil
	}
	if m := urlPaintPattern.FindStringSubmatch(v); m != nil {
		if _, ok := gradients[m[1]]; !ok {
			return paint{}, fmt.Errorf("%s of <%s> refers to the unknown gradient %q", attr, n.name, m[1])
		}
		return paint{gradient: m[1]}, nil
	}
	return paint{}, fmt.Errorf("%s of <%s> must be a #rrggbb colour or url(#gradient), not %q", attr, n.name, v)
}

// parseIcon validates one source SVG against the common format and returns its model.
func parseIcon(id string, data []byte) (*Icon, error) {
	root, err := parseXML(data)
	if err != nil {
		return nil, err
	}
	if root.name != "svg" {
		return nil, fmt.Errorf("the root element must be <svg>, not <%s>", root.name)
	}
	if err := checkAttrs(root, []string{"viewBox", "width", "height"}, "viewBox"); err != nil {
		return nil, err
	}
	want := fmt.Sprintf("0 0 %d %d", Canvas, Canvas)
	if strings.Join(strings.Fields(strings.ReplaceAll(root.attrs["viewBox"], ",", " ")), " ") != want {
		return nil, fmt.Errorf("the canvas must be viewBox=%q, not %q", want, root.attrs["viewBox"])
	}
	if err := expectNumber(root, "width", Canvas, false); err != nil {
		return nil, err
	}
	if err := expectNumber(root, "height", Canvas, false); err != nil {
		return nil, err
	}

	icon := &Icon{ID: id}
	gradients := map[string]gradient{}
	groups := map[string]*node{}
	defsSeen := false
	for _, child := range root.children {
		switch child.name {
		case "defs":
			if defsSeen {
				return nil, fmt.Errorf("more than one <defs>")
			}
			defsSeen = true
			for _, g := range child.children {
				gr, err := parseGradient(g)
				if err != nil {
					return nil, err
				}
				if _, dup := gradients[gr.id]; dup {
					return nil, fmt.Errorf("two gradients with the id %q", gr.id)
				}
				gradients[gr.id] = gr
				icon.gradients = append(icon.gradients, gr)
			}
		case "g":
			if err := checkAttrs(child, []string{"id"}, "id"); err != nil {
				return nil, err
			}
			gid := child.attrs["id"]
			if gid != lightGroup && gid != darkGroup {
				return nil, fmt.Errorf("top-level group %q: the only groups are %q and %q", gid, lightGroup, darkGroup)
			}
			if groups[gid] != nil {
				return nil, fmt.Errorf("two groups with the id %q", gid)
			}
			groups[gid] = child
		default:
			return nil, fmt.Errorf("element <%s> is not admitted at the top level: only <defs>, <g id=%q> and <g id=%q>", child.name, lightGroup, darkGroup)
		}
	}
	for _, gid := range []string{lightGroup, darkGroup} {
		g := groups[gid]
		if g == nil {
			return nil, fmt.Errorf("no %s variant: the SVG needs a top-level <g id=%q>", gid, gid)
		}
		v, err := parseVariant(g, gradients)
		if err != nil {
			return nil, fmt.Errorf("%s variant: %w", gid, err)
		}
		if gid == lightGroup {
			icon.light = v
		} else {
			icon.dark = v
		}
	}
	return icon, nil
}

func parseGradient(n *node) (gradient, error) {
	var g gradient
	var err error
	switch n.name {
	case "linearGradient":
		if err = checkAttrs(n, []string{"id", "x1", "y1", "x2", "y2", "gradientUnits"}, "id", "x1", "y1", "x2", "y2", "gradientUnits"); err != nil {
			return g, err
		}
		for attr, dst := range map[string]*float64{"x1": &g.x1, "y1": &g.y1, "x2": &g.x2, "y2": &g.y2} {
			if *dst, err = parseNumber(n, attr); err != nil {
				return g, err
			}
		}
	case "radialGradient":
		if err = checkAttrs(n, []string{"id", "cx", "cy", "r", "gradientUnits"}, "id", "cx", "cy", "r", "gradientUnits"); err != nil {
			return g, err
		}
		g.radial = true
		for attr, dst := range map[string]*float64{"cx": &g.cx, "cy": &g.cy, "r": &g.r} {
			if *dst, err = parseNumber(n, attr); err != nil {
				return g, err
			}
		}
		if g.r <= 0 {
			return g, fmt.Errorf("radialGradient %q needs a positive radius", n.attrs["id"])
		}
	default:
		return g, fmt.Errorf("element <%s> is not admitted in <defs>: only linearGradient and radialGradient", n.name)
	}
	g.id = n.attrs["id"]
	if !gradientIDPattern.MatchString(g.id) {
		return g, fmt.Errorf("gradient id %q must be a plain name ([A-Za-z_][A-Za-z0-9_-]*)", g.id)
	}
	if n.attrs["gradientUnits"] != "userSpaceOnUse" {
		return g, fmt.Errorf("gradient %q must have gradientUnits=\"userSpaceOnUse\"", g.id)
	}
	last := 0.0
	for _, s := range n.children {
		if s.name != "stop" {
			return g, fmt.Errorf("element <%s> is not admitted in gradient %q: only <stop>", s.name, g.id)
		}
		if err := checkAttrs(s, []string{"offset", "stop-color", "stop-opacity"}, "offset", "stop-color"); err != nil {
			return g, err
		}
		var st stop
		raw := s.attrs["offset"]
		percent := strings.HasSuffix(raw, "%")
		v, perr := strconv.ParseFloat(strings.TrimSuffix(raw, "%"), 64)
		if perr != nil {
			return g, fmt.Errorf("offset %q of a stop of gradient %q is not a number", raw, g.id)
		}
		if percent {
			v /= 100
		}
		if v < 0 || v > 1 || v < last {
			return g, fmt.Errorf("the offsets of gradient %q must grow from 0 to 1", g.id)
		}
		last = v
		st.offset = v
		c, ok := normalizeColor(s.attrs["stop-color"])
		if !ok {
			return g, fmt.Errorf("stop-color %q of gradient %q must be #rrggbb", s.attrs["stop-color"], g.id)
		}
		st.color = c
		if st.opacity, err = parseOpacity(s, "stop-opacity"); err != nil {
			return g, err
		}
		g.stops = append(g.stops, st)
	}
	if len(g.stops) < 2 {
		return g, fmt.Errorf("gradient %q needs at least two stops", g.id)
	}
	return g, nil
}

func parseVariant(g *node, gradients map[string]gradient) (variant, error) {
	var v variant
	if len(g.children) == 0 || g.children[0].name != "rect" {
		return v, fmt.Errorf("the first element must be the tile, <rect width=\"%d\" height=\"%d\" rx=\"%d\" fill=…>", Canvas, Canvas, TileRadius)
	}
	tile := g.children[0]
	if err := checkAttrs(tile, []string{"x", "y", "width", "height", "rx", "ry", "fill"}, "width", "height", "rx", "fill"); err != nil {
		return v, fmt.Errorf("tile: %w", err)
	}
	for _, c := range []struct {
		attr     string
		want     float64
		required bool
	}{{"x", 0, false}, {"y", 0, false}, {"width", Canvas, true}, {"height", Canvas, true}, {"rx", TileRadius, true}, {"ry", TileRadius, false}} {
		if err := expectNumber(tile, c.attr, c.want, c.required); err != nil {
			return v, fmt.Errorf("tile: %w", err)
		}
	}
	tp, err := parsePaint(tile, "fill", gradients)
	if err != nil {
		return v, fmt.Errorf("tile: %w", err)
	}
	v.tile = tp
	for i, c := range g.children[1:] {
		where := fmt.Sprintf("shape %d", i+1)
		if c.name != "path" {
			return v, fmt.Errorf("%s: element <%s> is not admitted: after the tile only <path> (no transform, stroke, style, text, image, use, mask or clipPath)", where, c.name)
		}
		if len(c.children) > 0 {
			return v, fmt.Errorf("%s: <path> cannot have children", where)
		}
		if err := checkAttrs(c, []string{"id", "d", "fill", "fill-rule", "fill-opacity"}, "d", "fill"); err != nil {
			return v, fmt.Errorf("%s: %w", where, err)
		}
		var s shape
		if s.path, err = parsePath(c.attrs["d"]); err != nil {
			return v, fmt.Errorf("%s: %w", where, err)
		}
		for _, p := range s.path.points() {
			if p.x < SafeMin || p.x > SafeMax || p.y < SafeMin || p.y > SafeMax {
				return v, fmt.Errorf("%s reaches (%s, %s), outside the safe zone %d…%d", where, num(p.x), num(p.y), SafeMin, SafeMax)
			}
		}
		if s.fill, err = parsePaint(c, "fill", gradients); err != nil {
			return v, fmt.Errorf("%s: %w", where, err)
		}
		if s.opacity, err = parseOpacity(c, "fill-opacity"); err != nil {
			return v, fmt.Errorf("%s: %w", where, err)
		}
		switch c.attrs["fill-rule"] {
		case "", "nonzero":
		case "evenodd":
			s.evenOdd = true
		default:
			return v, fmt.Errorf("%s: fill-rule must be nonzero or evenodd", where)
		}
		v.shapes = append(v.shapes, s)
	}
	if len(v.shapes) == 0 {
		return v, fmt.Errorf("no brand: after the tile there must be at least one <path>")
	}
	return v, nil
}
