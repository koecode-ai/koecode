// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package homeart is the one source of the illustrations of the empty home (README.md): one line drawing for each
// of its three ways in, light and dark, full and compact. `Load` checks the files against the README's rules; the
// Apple apps generate their image sets from them (generate.go), and
// the desktop imports the files where they are.
package homeart

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Ways are the home's ways in, in the order the home shows them: each has a drawing.
var Ways = []string{"project", "voice", "phone"}

// Appearances are the appearances every drawing has a file for.
var Appearances = []string{"light", "dark"}

// Size is a drawing's size: its viewBox, which is also the size it is shown at, 1:1.
type Size struct {
	Width, Height int
}

// The two sizes of every drawing: full, and compact for a narrow window.
var (
	FullSize    = Size{240, 128}
	CompactSize = Size{120, 64}
)

// The app's blue, the one colour of a drawing that is not a grey, in each appearance.
var Blue = map[string]string{"light": "#007AFF", "dark": "#0A84FF"}

// Drawing is one way's drawing at one size: its file in each appearance.
type Drawing struct {
	Way     string
	Compact bool
	Size    Size
	// Files are the file names by appearance.
	Files map[string]string
}

// Name is the drawing's name without its appearance: "<way>" or "<way>-compact".
func (d Drawing) Name() string {
	if d.Compact {
		return d.Way + "-compact"
	}
	return d.Way
}

// Source is the validated folder: every way's drawing at both sizes.
type Source struct {
	Drawings []Drawing
}

// The elements a drawing may use: basic shapes, which every app draws alike (the Apple asset catalogue's SVG
// rendering among them). No text (nothing to translate inside an image), filter, mask, pattern, gradient or image.
var allowedElements = map[string]bool{
	"svg": true, "g": true, "path": true, "rect": true, "circle": true, "ellipse": true, "line": true,
	"polyline": true, "polygon": true,
}

// The attributes a drawing's elements may carry.
var allowedAttributes = map[string]bool{
	"xmlns": true, "width": true, "height": true, "viewBox": true,
	"d": true, "x": true, "y": true, "rx": true, "ry": true, "cx": true, "cy": true, "r": true,
	"x1": true, "y1": true, "x2": true, "y2": true, "points": true,
	"fill": true, "stroke": true, "stroke-width": true, "stroke-linecap": true, "stroke-linejoin": true,
}

var (
	colourPattern = regexp.MustCompile(`#[0-9A-Fa-f]{6}`)
	exactColour   = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

// Load reads and checks the drawings in fsys (the source folder) against the README's rules, and returns every
// broken rule it finds.
func Load(fsys fs.FS) (*Source, error) {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	expected := map[string]bool{}
	s := &Source{}
	for _, way := range Ways {
		for _, compact := range []bool{false, true} {
			d := Drawing{Way: way, Compact: compact, Size: FullSize, Files: map[string]string{}}
			if compact {
				d.Size = CompactSize
			}
			for _, appearance := range Appearances {
				name := d.Name() + "-" + appearance + ".svg"
				d.Files[appearance] = name
				expected[name] = true
			}
			s.Drawings = append(s.Drawings, d)
		}
	}

	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() && path.Ext(entry.Name()) == ".svg" && !expected[entry.Name()] {
			add("%s: no way of the home has this file (the drawings are %s, each <way>[-compact]-<light|dark>.svg)",
				entry.Name(), strings.Join(Ways, ", "))
		}
	}

	for _, d := range s.Drawings {
		texts := map[string]string{}
		for _, appearance := range Appearances {
			file := d.Files[appearance]
			data, err := fs.ReadFile(fsys, file)
			if errors.Is(err, fs.ErrNotExist) {
				add("%s is missing", file)
				continue
			}
			if err != nil {
				return nil, err
			}
			for _, problem := range checkDrawing(data, d.Size) {
				add("%s: %s", file, problem)
			}
			if !strings.Contains(strings.ToUpper(string(data)), Blue[appearance]) {
				add("%s: no %s, the app's blue in the %s appearance, for the one thing the drawing is about", file,
					Blue[appearance], appearance)
			}
			texts[appearance] = string(data)
		}
		if len(texts) == len(Appearances) {
			for _, problem := range checkSwap(texts["light"], texts["dark"]) {
				add("%s and %s: %s", d.Files["light"], d.Files["dark"], problem)
			}
		}
	}

	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "\n"))
	}
	return s, nil
}

// checkDrawing checks one file: its size, its elements and attributes, its colours and its strokes.
func checkDrawing(data []byte, size Size) []string {
	var problems []string
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	// Each open element's inherited presentation attributes.
	type inherited struct{ stroke, width, cap, join string }
	stack := []inherited{{}}
	root := true
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return append(problems, "not valid XML: "+err.Error())
		}
		switch t := token.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if !allowedElements[name] {
				problems = append(problems, fmt.Sprintf("<%s> is not one of the basic shapes a drawing may use", name))
			}
			attrs := map[string]string{}
			for _, a := range t.Attr {
				key := a.Name.Local
				if a.Name.Space != "" {
					key = a.Name.Space + ":" + key
				}
				if !allowedAttributes[key] {
					problems = append(problems, fmt.Sprintf("<%s> has %s, which a drawing may not use", name, key))
				}
				attrs[key] = a.Value
			}
			for _, key := range []string{"fill", "stroke"} {
				if v, ok := attrs[key]; ok && v != "none" && !exactColour.MatchString(v) {
					problems = append(problems, fmt.Sprintf("<%s> %s=%q is not none nor a colour #RRGGBB", name, key, v))
				}
			}
			if root {
				root = false
				if name != "svg" {
					problems = append(problems, "the root is not <svg>")
				}
				want := fmt.Sprintf("0 0 %d %d", size.Width, size.Height)
				if attrs["viewBox"] != want || attrs["width"] != fmt.Sprint(size.Width) || attrs["height"] != fmt.Sprint(size.Height) {
					problems = append(problems, fmt.Sprintf("its size is width %q height %q viewBox %q, not %d × %d (viewBox %q): a drawing is shown 1:1",
						attrs["width"], attrs["height"], attrs["viewBox"], size.Width, size.Height, want))
				}
			}
			top := stack[len(stack)-1]
			if v, ok := attrs["stroke"]; ok {
				top.stroke = v
			}
			if v, ok := attrs["stroke-width"]; ok {
				top.width = v
			}
			if v, ok := attrs["stroke-linecap"]; ok {
				top.cap = v
			}
			if v, ok := attrs["stroke-linejoin"]; ok {
				top.join = v
			}
			stack = append(stack, top)
			if name != "svg" && name != "g" && top.stroke != "" && top.stroke != "none" {
				if top.width != "2" || top.cap != "round" || top.join != "round" {
					problems = append(problems, fmt.Sprintf("<%s> is stroked %s wide with %s caps and %s joins, not 2 with round caps and joins",
						name, or(top.width, "1"), or(top.cap, "butt"), or(top.join, "miter")))
				}
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				problems = append(problems, fmt.Sprintf("has text %q: a drawing has nothing to translate", strings.TrimSpace(string(t))))
			}
		}
	}
	return problems
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// checkSwap checks that the dark file is the light one with its colours swapped and nothing else: the same text
// once every colour is blanked, each light colour always becoming the same dark one, the blue becoming the blue.
func checkSwap(light, dark string) []string {
	if colourPattern.ReplaceAllString(light, "#") != colourPattern.ReplaceAllString(dark, "#") {
		return []string{"the dark file is not the light one with its colours swapped: the shapes differ"}
	}
	lights := colourPattern.FindAllString(light, -1)
	darks := colourPattern.FindAllString(dark, -1)
	swap := map[string]map[string]bool{}
	for i := range lights {
		l, d := strings.ToUpper(lights[i]), strings.ToUpper(darks[i])
		if swap[l] == nil {
			swap[l] = map[string]bool{}
		}
		swap[l][d] = true
	}
	var problems []string
	for _, l := range sortedKeys(swap) {
		if len(swap[l]) > 1 {
			problems = append(problems, fmt.Sprintf("%s becomes %s in the dark file: one colour, one swap", l,
				strings.Join(sortedKeys(swap[l]), " and ")))
		}
	}
	if to := swap[Blue["light"]]; to != nil && !to[Blue["dark"]] {
		problems = append(problems, fmt.Sprintf("the light blue %s becomes %s, not the dark blue %s", Blue["light"],
			strings.Join(sortedKeys(to), " and "), Blue["dark"]))
	}
	return problems
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
