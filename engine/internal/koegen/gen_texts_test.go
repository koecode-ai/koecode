// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// kindsCatalog has a code with every argument kind, codes without arguments
// to nest, and an argument whose Go name is reserved.
const kindsCatalog = `
kinds_all:
  en: "{name} has {count} items, waited {wait}, since {since}; phase {phase}; missing {missing}."
  args: { name: string, count: int, wait: duration_ms, since: time_ms, phase: text, missing: text_list }
  where: [RpcError.detail]
phase_a:
  en: "Requirements"
phase_b:
  en: "Design"
reserved_param:
  en: "{type} at {time}"
  args: { type: string, time: time_ms }
`

// kindsTest calls the constructors generated from kindsCatalog.
const kindsTest = `package texts

import (
	"reflect"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
)

func roundTrip(t *testing.T, x koewire.Text) koewire.Text {
	t.Helper()
	res := koewire.NewRPCError("1", koewire.RPCErrorCodeConflict, "m")
	res.Error.Detail = &x
	b, err := koewire.Encode(koewire.NewFrame(res))
	if err != nil {
		t.Fatal(err)
	}
	f, err := koewire.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	return *f.Msg.(*koewire.RPCResult).Error.Detail
}

func TestKinds(t *testing.T) {
	since := time.Date(2026, 11, 13, 10, 5, 0, 0, time.FixedZone("CET", 3600))
	got := KindsAll("Koe", 3, 90*time.Second, since, PhaseA(), []koewire.Text{PhaseA(), PhaseB()})
	want := "Koe has 3 items, waited 1m 30s, since 2026-11-13 09:05:00 UTC; phase Requirements; missing Requirements, Design."
	if got.Code != "kinds_all" || got.Text != want {
		t.Errorf("got %q %q, want %q", got.Code, got.Text, want)
	}
	args := map[string]any{
		"name": "Koe", "count": int64(3), "wait": int64(90000), "since": since.UnixMilli(),
		"phase":   map[string]any{"code": "phase_a", "text": "Requirements"},
		"missing": []any{map[string]any{"code": "phase_a", "text": "Requirements"}, map[string]any{"code": "phase_b", "text": "Design"}},
	}
	if !reflect.DeepEqual(got.Args, args) {
		t.Errorf("args %#v\nwant %#v", got.Args, args)
	}
	if back := roundTrip(t, got); !reflect.DeepEqual(back, got) {
		t.Errorf("through the wire %#v\nbuilt %#v", back, got)
	}
	if l, ok := texttest.TextList(got, "missing"); !ok || !reflect.DeepEqual(l, []koewire.Text{PhaseA(), PhaseB()}) {
		t.Errorf("missing = %#v, %v", l, ok)
	}
}

func TestKindsEmptyList(t *testing.T) {
	got := KindsAll("Koe", 0, 0, time.UnixMilli(0), PhaseB(), nil)
	want := "Koe has 0 items, waited 0 ms, since 1970-01-01 00:00:00 UTC; phase Design; missing ."
	if got.Text != want {
		t.Errorf("text %q, want %q", got.Text, want)
	}
	if l, ok := got.Args["missing"].([]any); !ok || len(l) != 0 {
		t.Errorf("missing %#v, want an empty list", got.Args["missing"])
	}
	back := roundTrip(t, got)
	if l, ok := texttest.TextList(back, "missing"); !ok || len(l) != 0 || back.Text != want {
		t.Errorf("through the wire %#v", back)
	}
}

func TestReservedParam(t *testing.T) {
	got := ReservedParam("x", time.UnixMilli(1000))
	if got.Text != "x at 1970-01-01 00:00:01 UTC" {
		t.Errorf("text %q", got.Text)
	}
}
`

// TestGoTextConstructors generates the Go constructors of kindsCatalog in a
// package next to the texts package (with its fallback.go) and runs a test
// that calls them: text and text_list arguments, an empty list, and every
// kind's English fallback.
func TestGoTextConstructors(t *testing.T) {
	dir := copyKoeWire(t)
	if err := os.WriteFile(filepath.Join(dir, textsFile), []byte(kindsCatalog), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	src, err := goTextsFile(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"func KindsAll(name string, count int, wait time.Duration, since time.Time, phase koewire.Text, missing []koewire.Text) koewire.Text",
		"func ReservedParam(typeArg string, timeArg time.Time) koewire.Text",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("texts_gen.go lacks %q:\n%s", want, src)
		}
	}

	textsDir := filepath.Join(repoRoot, filepath.FromSlash(textsGoDir))
	fallback, err := os.ReadFile(filepath.Join(textsDir, "fallback.go"))
	if err != nil {
		t.Fatal(err)
	}
	// In testdata, so that ./... never sees it.
	testdata := filepath.Join(textsDir, "testdata")
	if err := os.MkdirAll(testdata, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg, err := os.MkdirTemp(testdata, "kinds")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(pkg)
		_ = os.Remove(testdata) // only when empty
	})
	for name, b := range map[string][]byte{
		"texts_gen.go": []byte(src), "fallback.go": fallback, "kinds_test.go": []byte(kindsTest),
	} {
		if err := os.WriteFile(filepath.Join(pkg, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rel, err := filepath.Rel(repoRoot, pkg)
	if err != nil {
		t.Fatal(err)
	}
	// go test puts its toolchain's bin first in the PATH of the tests.
	cmd := exec.Command("go", "test", "-count=1", "./"+filepath.ToSlash(rel))
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go test of the generated constructors: %v\n%s\n--- texts_gen.go:\n%s", err, out, src)
	}
}

// TestTextNamesTaken: a code or argument whose name a generated member
// already has is an error that names the code.
func TestTextNamesTaken(t *testing.T) {
	for _, tc := range []struct{ name, catalog, want string }{
		{"swift unknown case", "unknown:\n  en: \"x\"\n", "code unknown: Swift name unknown is taken"},
		{"kotlin code argument", "has_code:\n  en: \"{code}\"\n  args: { code: string }\n", "code has_code: argument code: Kotlin name code is taken"},
		{"go name collision", "a_ids:\n  en: \"x\"\na_i_ds:\n  en: \"y\"\n", "Go name AIDs is also the name of code"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyKoeWire(t)
			if err := os.WriteFile(filepath.Join(dir, textsFile), []byte(tc.catalog), 0o644); err != nil {
				t.Fatal(err)
			}
			m, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = generateAll(m)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want one with %q", err, tc.want)
			}
		})
	}
}

// TestTextsPage: docs/texts.md lists each code with its arguments, template
// and where, links the where fields, and the index links it.
func TestTextsPage(t *testing.T) {
	dir := copyKoeWire(t)
	if err := os.WriteFile(filepath.Join(dir, textsFile), []byte(kindsCatalog), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, _, err := generateAll(m)
	if err != nil {
		t.Fatal(err)
	}
	page := string(files[docsDir+"/texts.md"])
	for _, want := range []string{
		"| `kinds_all` | `name`: string, `count`: int, `wait`: duration_ms, `since`: time_ms, `phase`: text, `missing`: text_list | {name} has {count} items",
		"[`RpcError.detail`](defs/RpcError.md)",
		"| `phase_a` | — | Requirements | — |",
		"| `text_list` |",
		"joined with `, `",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("texts.md lacks %q:\n%s", want, page)
		}
	}
	if index := string(files[docsDir+"/index.md"]); !strings.Contains(index, "](texts.md)") {
		t.Error("index.md does not link texts.md")
	}
}

// TestCheckCoversTexts: -check reports a generated text file that is
// missing, that differs from the catalog or that the catalog no longer
// produces.
func TestCheckCoversTexts(t *testing.T) {
	root := t.TempDir()
	m, err := Load(koewireDir)
	if err != nil {
		t.Fatal(err)
	}
	files, owned, err := generateAll(m)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{
		textsGoDir + "/texts_gen.go",
		swiftDir + "/Texts.swift",
		kotlinDir + "/Texts.kt",
		docsDir + "/texts.md",
	}
	for _, p := range paths {
		if _, ok := files[p]; !ok {
			t.Fatalf("%s is not generated", p)
		}
	}
	if _, err := write(root, files, owned); err != nil {
		t.Fatal(err)
	}
	abs := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	if err := os.Remove(abs(paths[0])); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs(paths[1]), []byte("// edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stalePath := textsGoDir + "/old_gen.go"
	if err := os.WriteFile(abs(stalePath), []byte("package texts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diffs, err := compare(root, files, owned)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(diffs, "\n")
	for _, want := range []string{"missing: " + paths[0], "differs: " + paths[1], "stale: " + stalePath} {
		if !strings.Contains(got, want) {
			t.Errorf("diffs lack %q:\n%s", want, got)
		}
	}
	if len(diffs) != 3 {
		t.Errorf("diffs %v, want 3", diffs)
	}
}

// TestCatalogTextKinds: the Swift and Kotlin cases type each argument by
// its kind and read it with the matching runtime helper, and their argument
// tables give each code's argument names and kinds as texts.yaml declares
// them.
func TestCatalogTextKinds(t *testing.T) {
	dir := copyKoeWire(t)
	if err := os.WriteFile(filepath.Join(dir, textsFile), []byte(kindsCatalog), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, _, err := generateAll(m)
	if err != nil {
		t.Fatal(err)
	}
	for path, wants := range map[string][]string{
		swiftDir + "/Texts.swift": {
			"case kindsAll(name: String, count: Int64, wait: Int64, since: Int64, phase: CatalogText, missing: [CatalogText])",
			`let argMissing = t.argTextList("missing")?.map(CatalogText.init)`,
			`let argPhase = t.argText("phase").map(CatalogText.init)`,
			`let argWait = t.argInt("wait")`,
			"case phaseA\n",
			"case unknown(TextType)",
			// The argument table: names and kinds, in order.
			"case durationMs = \"duration_ms\"\n",
			`"kinds_all": [.init(name: "name", kind: .string), .init(name: "count", kind: .int), .init(name: "wait", kind: .durationMs), .init(name: "since", kind: .timeMs), .init(name: "phase", kind: .text), .init(name: "missing", kind: .textList)],`,
			`"phase_a": [],`,
			`"reserved_param": [.init(name: "type", kind: .string), .init(name: "time", kind: .timeMs)],`,
		},
		kotlinDir + "/Texts.kt": {
			"public data class KindsAll(val name: kotlin.String, val count: kotlin.Long, val wait: kotlin.Long, val since: kotlin.Long, val phase: CatalogText, val missing: kotlin.collections.List<CatalogText>) : CatalogText",
			`val argMissing = t.argTextList("missing")?.map(::of) ?: return null`,
			`val argName = t.argString("name") ?: return null`,
			"public data object PhaseA : CatalogText",
			"public data class Unknown(val text: Text) : CatalogText",
			`DURATION_MS("duration_ms"),`,
			`"kinds_all" to listOf(CatalogTextArgument("name", CatalogTextArgumentKind.STRING), CatalogTextArgument("count", CatalogTextArgumentKind.INT), CatalogTextArgument("wait", CatalogTextArgumentKind.DURATION_MS), CatalogTextArgument("since", CatalogTextArgumentKind.TIME_MS), CatalogTextArgument("phase", CatalogTextArgumentKind.TEXT), CatalogTextArgument("missing", CatalogTextArgumentKind.TEXT_LIST)),`,
			`"phase_a" to listOf<CatalogTextArgument>(),`,
		},
	} {
		src := string(files[path])
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("%s lacks %q:\n%s", path, want, src)
			}
		}
	}
}
