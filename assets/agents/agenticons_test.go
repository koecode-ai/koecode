// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agenticons

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// iconSVG builds a valid icon with the given brand paths in both variants.
func iconSVG(brand string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">
<g id="light"><rect width="64" height="64" rx="14" fill="#ffffff"/>` + brand + `</g>
<g id="dark"><rect width="64" height="64" rx="14" fill="#000"/>` + brand + `</g>
</svg>`
}

const square = `<path d="M20 20H44V44H20Z" fill="#123456"/>`

func attribution(decision Decision) Attribution {
	return Attribution{
		Holder: "Holder", SourceURL: "https://example.com/logo", GuidelinesURL: "https://example.com/brand",
		License: "Trademark of its holder", Retrieved: "2026-11-23", Decision: decision, Reason: "Because.",
	}
}

// sourceFS builds a source folder with the generic icon, the given icons and attributions (generic's is added).
func sourceFS(t *testing.T, svgs map[string]string, attrs map[string]Attribution) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{"generic.svg": {Data: []byte(iconSVG(square))}}
	all := map[string]Attribution{GenericID: attribution(Own)}
	for id, a := range attrs {
		all[id] = a
	}
	for id, svg := range svgs {
		fsys[id+".svg"] = &fstest.MapFile{Data: []byte(svg)}
	}
	data, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	fsys[AttributionsFile] = &fstest.MapFile{Data: data}
	return fsys
}

func mustLoad(t *testing.T, fsys fstest.MapFS) *Source {
	t.Helper()
	src, err := Load(fsys)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return src
}

func TestRepositorySourceIsValid(t *testing.T) {
	src, err := Load(Icons)
	if err != nil {
		t.Fatalf("the source in icons/ is not valid:\n%v", err)
	}
	if !src.HasIcon(GenericID) {
		t.Fatal("the source has no generic icon")
	}
}

func TestRejectsSVGOutsideTheFormat(t *testing.T) {
	tile := `<rect width="64" height="64" rx="14" fill="#fff"/>`
	cases := map[string]struct{ svg, reason string }{
		"canvas": {strings.Replace(iconSVG(square), `viewBox="0 0 64 64"`, `viewBox="0 0 24 24"`, 1), "the canvas must be"},
		"no dark variant": {`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><g id="light">` + tile + square + `</g></svg>`,
			"no dark variant"},
		"outside the safe zone": {iconSVG(`<path d="M5 20H44V44H20Z" fill="#123456"/>`), "outside the safe zone"},
		"curve control point":   {iconSVG(`<path d="M20 20C20 0 44 0 44 20Z" fill="#123456"/>`), "outside the safe zone"},
		"transform":             {iconSVG(`<path d="M20 20H44V44H20Z" fill="#123456" transform="scale(2)"/>`), `attribute "transform" is not admitted`},
		"stroke":                {iconSVG(`<path d="M20 20H44V44H20Z" fill="#123456" stroke="#000"/>`), `attribute "stroke" is not admitted`},
		"style":                 {iconSVG(`<path d="M20 20H44V44H20Z" fill="#123456" style="fill:red"/>`), `attribute "style" is not admitted`},
		"text":                  {iconSVG(`<text/>`), "element <text> is not admitted"},
		"use":                   {iconSVG(`<use href="#a"/>`), "element <use> is not admitted"},
		"clipPath":              {iconSVG(`<clipPath><path d="M20 20H44V44H20Z"/></clipPath>`), "element <clipPath> is not admitted"},
		"image":                 {iconSVG(`<image href="logo.png"/>`), "element <image> is not admitted"},
		"arc":                   {iconSVG(`<path d="M20 20A5 5 0 0 1 30 30Z" fill="#123456"/>`), "arc commands are not admitted"},
		"named colour":          {iconSVG(`<path d="M20 20H44V44H20Z" fill="red"/>`), "must be a #rrggbb colour"},
		"no brand":              {iconSVG(``), "no brand"},
		"tile radius":           {strings.ReplaceAll(iconSVG(square), `rx="14"`, `rx="8"`), `"rx" of <rect> must be 14`},
		"tile not first":        {`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><g id="light">` + square + tile + `</g><g id="dark">` + tile + square + `</g></svg>`, "the first element must be the tile"},
		"other namespace":       {strings.Replace(iconSVG(square), `<svg `, `<svg xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" inkscape:version="1" `, 1), "is not admitted"},
		"gradient units": {strings.Replace(iconSVG(`<path d="M20 20H44V44H20Z" fill="url(#g)"/>`), `<g id="light">`,
			`<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1" gradientUnits="objectBoundingBox"><stop offset="0" stop-color="#000"/><stop offset="1" stop-color="#fff"/></linearGradient></defs><g id="light">`, 1),
			`gradientUnits="userSpaceOnUse"`},
		"unknown gradient": {iconSVG(`<path d="M20 20H44V44H20Z" fill="url(#missing)"/>`), `unknown gradient "missing"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			fsys := sourceFS(t, map[string]string{"bad": c.svg}, map[string]Attribution{"bad": attribution(Official)})
			_, err := Load(fsys)
			if err == nil {
				t.Fatal("Load accepted an SVG outside the format")
			}
			if !strings.Contains(err.Error(), "bad.svg: ") || !strings.Contains(err.Error(), c.reason) {
				t.Fatalf("the error does not name the file and the reason %q:\n%v", c.reason, err)
			}
		})
	}
}

func TestAcceptsGradientsAndEveryPathCommand(t *testing.T) {
	brand := `<path d="m20 20 h10 v4 l2 2 c1 1 2 2 3 3 s2 2 3 3 q2 2 3 3 t2 2 Z M40.5.5" fill="url(#g)" fill-rule="evenodd" fill-opacity=".5"/>`
	svg := strings.Replace(iconSVG(strings.Replace(brand, " M40.5.5", "", 1)), `<g id="light">`,
		`<defs><radialGradient id="g" cx="32" cy="32" r="20" gradientUnits="userSpaceOnUse"><stop offset="0%" stop-color="#000"/><stop offset="100%" stop-color="#fff" stop-opacity="0.25"/></radialGradient></defs><g id="light">`, 1)
	src := mustLoad(t, sourceFS(t, map[string]string{"grad": svg}, map[string]Attribution{"grad": attribution(Official)}))
	android, err := Generate(src, Android)
	if err != nil {
		t.Fatal(err)
	}
	xml := string(android.Files[AndroidRes+"/drawable/agent_icon_grad.xml"])
	for _, want := range []string{`android:type="radial"`, `android:color="#40FFFFFF"`, `android:fillType="evenOdd"`, `android:fillAlpha="0.5"`} {
		if !strings.Contains(xml, want) {
			t.Errorf("the VectorDrawable lacks %s:\n%s", want, xml)
		}
	}
	apple, _ := Generate(src, Apple)
	svgOut := string(apple.Files[AppleDir+"/grad.imageset/grad.light.svg"])
	if !strings.Contains(svgOut, `<radialGradient id="g"`) || !strings.Contains(svgOut, `fill="url(#g)"`) {
		t.Errorf("the SVG lost its gradient:\n%s", svgOut)
	}
}

func TestParsePathNormalizes(t *testing.T) {
	cases := map[string]string{
		"M10 10h5v5H10V10z":         "M10 10L15 10L15 15L10 15L10 10Z",
		"m10 10 5 5":                "M10 10L15 15",
		"M1.5.5 1-2":                "M1.5 0.5L1 -2",
		"M1e1 2E0":                  "M10 2",
		"M0 0C1 1 2 2 3 3S5 5 6 6":  "M0 0C1 1 2 2 3 3C4 4 5 5 6 6",
		"M0 0Q1 1 2 2T4 4":          "M0 0Q1 1 2 2Q3 3 4 4",
		"M0 0S1 1 2 2":              "M0 0C0 0 1 1 2 2",
		"M10,10 L20,20 Z m1 1 l1 1": "M10 10L20 20ZM11 11L12 12",
	}
	for in, want := range cases {
		p, err := parsePath(in)
		if err != nil {
			t.Errorf("parsePath(%q): %v", in, err)
			continue
		}
		if got := p.String(); got != want {
			t.Errorf("parsePath(%q) = %q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{"", "L1 1", "M1", "M1 1 X", "M1 1A1 1 0 0 1 2 2"} {
		if _, err := parsePath(bad); err == nil {
			t.Errorf("parsePath(%q) accepted bad path data", bad)
		}
	}
}

func TestAttributionsMatchTheIconsOneToOne(t *testing.T) {
	missingField := attribution(Official)
	missingField.GuidelinesURL = ""
	badDate := attribution(Official)
	badDate.Retrieved = "23/11/2026"
	cases := map[string]struct {
		svgs   map[string]string
		attrs  map[string]Attribution
		reason string
	}{
		"SVG without entry":       {map[string]string{"a": iconSVG(square)}, nil, "a.svg has no entry"},
		"official without SVG":    {nil, map[string]Attribution{"a": attribution(Official)}, `"a" is official but has no a.svg`},
		"generic with its SVG":    {map[string]string{"a": iconSVG(square)}, map[string]Attribution{"a": attribution(Generic)}, `"a" draws the generic icon but has its own a.svg`},
		"missing field":           {map[string]string{"a": iconSVG(square)}, map[string]Attribution{"a": missingField}, `"a" has no guidelines_url`},
		"bad date":                {map[string]string{"a": iconSVG(square)}, map[string]Attribution{"a": badDate}, "retrieved must be a date"},
		"unknown decision":        {nil, map[string]Attribution{"a": attribution("maybe")}, `the decision "maybe"`},
		"generic icon is generic": {nil, map[string]Attribution{GenericID: attribution(Generic)}, "is the generic icon itself"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(sourceFS(t, c.svgs, c.attrs))
			if err == nil || !strings.Contains(err.Error(), c.reason) {
				t.Fatalf("want an error with %q, got: %v", c.reason, err)
			}
		})
	}
	t.Run("unknown field", func(t *testing.T) {
		fsys := sourceFS(t, nil, nil)
		fsys[AttributionsFile] = &fstest.MapFile{Data: []byte(`{"generic": {"holder": "x", "colour": "red"}}`)}
		if _, err := Load(fsys); err == nil || !strings.Contains(err.Error(), "colour") {
			t.Fatalf("want an error naming the unknown field, got: %v", err)
		}
	})
	t.Run("missing generic", func(t *testing.T) {
		fsys := sourceFS(t, nil, nil)
		delete(fsys, "generic.svg")
		if _, err := Load(fsys); err == nil || !strings.Contains(err.Error(), "generic.svg: missing") {
			t.Fatalf("want an error for the missing generic icon, got: %v", err)
		}
	})
	t.Run("generic by brand covers its id", func(t *testing.T) {
		src := mustLoad(t, sourceFS(t, nil, map[string]Attribution{"brand": attribution(Generic)}))
		if !src.Covers("brand") || src.HasIcon("brand") {
			t.Fatal("an id that draws the generic icon by its brand must be covered, without an icon of its own")
		}
		if src.Covers("user-agent") {
			t.Fatal("an id without SVG or entry must not be covered")
		}
	})
}

func TestRejectsAndroidNameCollisions(t *testing.T) {
	_, err := Load(sourceFS(t,
		map[string]string{"foo-bar": iconSVG(square), "foo_bar": iconSVG(square)},
		map[string]Attribution{"foo-bar": attribution(Official), "foo_bar": attribution(Official)}))
	if err == nil || !strings.Contains(err.Error(), "agent_icon_foo_bar") {
		t.Fatalf("want an error for two ids with the same Android name, got: %v", err)
	}
	if got := AndroidResourceName("User-Agent.x"); got != "agent_icon_user_agent_x" {
		t.Fatalf("AndroidResourceName = %q", got)
	}
}

func testSource(t *testing.T) *Source {
	return mustLoad(t, sourceFS(t,
		map[string]string{"alpha": iconSVG(square), "beta": iconSVG(`<path d="M20 20H40V40Z" fill="#abcdef"/>`)},
		map[string]Attribution{"alpha": attribution(Official), "beta": attribution(Official), "gamma": attribution(Generic)}))
}

func TestGenerateIsDeterministic(t *testing.T) {
	src := testSource(t)
	for _, p := range Platforms {
		a, _ := Generate(src, p)
		b, _ := Generate(testSource(t), p)
		if len(a.Files) != len(b.Files) {
			t.Fatalf("%s: two generations differ in their files", p)
		}
		for path, data := range a.Files {
			if !bytes.Equal(data, b.Files[path]) {
				t.Fatalf("%s: two generations of %s differ", p, path)
			}
		}
	}
	android, _ := Generate(src, Android)
	table := string(android.Files[AndroidTable])
	if !strings.Contains(table, `"alpha" to R.drawable.agent_icon_alpha,`) || strings.Contains(table, `"gamma"`) || strings.Contains(table, `"generic" to`) {
		t.Fatalf("the Android table lists the wrong ids:\n%s", table)
	}
	if !strings.HasPrefix(table, "// SPDX-License-Identifier: GPL-3.0-or-later\n// Copyright ") {
		t.Fatal("the Android table lacks the licence header")
	}
	apple, _ := Generate(src, Apple)
	if !strings.Contains(string(apple.Files[AppleDir+"/Contents.json"]), `"provides-namespace" : true`) {
		t.Fatal("the Apple folder must give its icons a namespace")
	}
}

func TestCheckFindsMissingStaleAndExtraFiles(t *testing.T) {
	root := t.TempDir()
	src := testSource(t)
	for _, p := range Platforms {
		out, _ := Generate(src, p)
		problems, err := Check(root, out)
		if err != nil {
			t.Fatal(err)
		}
		if len(problems) != len(out.Files) {
			t.Fatalf("%s: before writing, every file must be missing: %v", p, problems)
		}
		if err := Write(root, out); err != nil {
			t.Fatal(err)
		}
		if problems, _ := Check(root, out); len(problems) != 0 {
			t.Fatalf("%s: after writing, Check found %v", p, problems)
		}
	}

	stale := map[Platform]string{
		Apple:   AppleDir + "/beta.imageset/beta.dark.svg",
		Android: AndroidRes + "/drawable-night/agent_icon_beta.xml",
		Desktop: DesktopDir + "/beta.light.svg",
	}
	for p, file := range stale {
		if err := os.WriteFile(filepath.Join(root, file), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, _ := Generate(src, p)
		problems, _ := Check(root, out)
		if len(problems) != 1 || problems[0].Kind != "stale" || problems[0].ID != "beta" || problems[0].Platform != p {
			t.Fatalf("%s: want beta stale, got %v", p, problems)
		}
		if !strings.HasPrefix(problems[0].String(), string(p)+": beta: ") {
			t.Fatalf("the problem must name the platform and the id: %s", problems[0])
		}
	}

	// An icon removed from the source: its files are extra until regenerated, and Write deletes them.
	smaller := mustLoad(t, sourceFS(t,
		map[string]string{"alpha": iconSVG(square)},
		map[string]Attribution{"alpha": attribution(Official)}))
	for _, p := range Platforms {
		out, _ := Generate(smaller, p)
		problems, _ := Check(root, out)
		extra := 0
		for _, pr := range problems {
			if pr.Kind == "extra" && pr.ID == "beta" {
				extra++
			} else if !(p == Android && pr.Path == AndroidTable && pr.Kind == "stale") {
				t.Errorf("%s: unexpected problem %s", p, pr)
			}
		}
		if extra == 0 {
			t.Fatalf("%s: the removed icon's files must be extra: %v", p, problems)
		}
		if err := Write(root, out); err != nil {
			t.Fatal(err)
		}
		if problems, _ := Check(root, out); len(problems) != 0 {
			t.Fatalf("%s: after writing, Check found %v", p, problems)
		}
	}
	if _, err := os.Stat(filepath.Join(root, AppleDir, "beta.imageset")); !os.IsNotExist(err) {
		t.Fatal("the removed icon's image set must be deleted")
	}
}
