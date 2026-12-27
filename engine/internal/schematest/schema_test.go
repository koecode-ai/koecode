// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package schematest checks the published KoeWire schema. Its conventions
// (README.md), the JSON Schema 2020-12 metaschema and the AsyncAPI document
// are checked by koegen's loader (internal/koegen), the only checker; these
// tests run it on ../protocol/schema/koewire and add what is not a convention: the pinned
// version, the invariants between some defs, and the fixtures.
package schematest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"koecode.ai/engine/internal/koegen"
)

var uuidRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// load checks the schema in dir with koegen and returns its model.
func load(t *testing.T, dir string) *koegen.Model {
	t.Helper()
	m, err := koegen.CheckSchema(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestSchema runs every koegen check on KoeWire: the conventions, the metaschema
// and the AsyncAPI document. KoeWire is version 4.
func TestSchema(t *testing.T) {
	m := load(t, "../../../protocol/schema/koewire")
	if m.ProtocolVersion != 5 || m.MinProtocolVersion != 5 {
		t.Errorf("info versions = %d/%d, want 5/5", m.ProtocolVersion, m.MinProtocolVersion)
	}
	if len(m.Messages) < 15 || len(m.Methods) < 25 {
		t.Errorf("only %d frames and %d methods; expected the whole catalog", len(m.Messages), len(m.Methods))
	}
}

// TestTextsUsed: every code of texts.yaml is used by the engine,
// the module two folders up.
func TestTextsUsed(t *testing.T) {
	if err := koegen.CheckTextUse(filepath.Join("..", ".."), load(t, "../../../protocol/schema/koewire")); err != nil {
		t.Fatal(err)
	}
}

func enumValues(t *testing.T, def string) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("../../../protocol/schema/koewire/defs", def+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var d struct{ Enum []string }
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, v := range d.Enum {
		out[v] = true
	}
	return out
}

func props(t *testing.T, def string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("../../../protocol/schema/koewire/defs", def+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Properties map[string]any
		Required   []string
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d.Properties
}

// TestTaggedPayloads: a ChatItem's kind names its payload property. Every
// value of ChatItemKind has an optional property of the same name.
func TestTaggedPayloads(t *testing.T) {
	p := props(t, "ChatItem")
	for kind := range enumValues(t, "ChatItemKind") {
		if _, ok := p[kind]; !ok {
			t.Errorf("ChatItem has no payload property %q for kind %q", kind, kind)
		}
	}
}

// TestSessionChanges: SessionChanges has every field of Session but id and
// rev, with the same schema, all optional.
func TestSessionChanges(t *testing.T) {
	session, changes := props(t, "Session"), props(t, "SessionChanges")
	for k, v := range session {
		if k == "id" || k == "rev" {
			if _, ok := changes[k]; ok {
				t.Errorf("SessionChanges must not have %q", k)
			}
			continue
		}
		if !reflect.DeepEqual(changes[k], v) {
			t.Errorf("SessionChanges.%s differs from Session.%s", k, k)
		}
	}
	if len(changes) != len(session)-2 {
		t.Errorf("SessionChanges has %d fields, Session %d", len(changes), len(session))
	}
	b, _ := os.ReadFile(filepath.Join("../../../protocol/schema/koewire/defs", "SessionChanges.json"))
	if strings.Contains(string(b), `"required"`) {
		t.Error("SessionChanges fields are all optional")
	}
}

// fixture is one reference frame of fixtures/: <type>[@<variant>].json with
// its .msgpack twin. For rpc and rpc_result the variant is the method, or
// <method>@<case> for a second fixture of it (method names have a dot, cases
// do not), or, for an error answer, error or error_<case>.
type fixture struct{ name, typ, variant string }

// method is the method an rpc or rpc_result fixture names: the variant up to
// its second @.
func (f fixture) method() string {
	method, _, _ := strings.Cut(f.variant, "@")
	return method
}

func loadFixtures(t *testing.T, dir string) []fixture {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "fixtures", "*"))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]map[string]bool{}
	for _, p := range paths {
		base := filepath.Base(p)
		ext := filepath.Ext(base)
		if ext != ".json" && ext != ".msgpack" {
			t.Errorf("%s: fixtures/ holds only .json and .msgpack files", p)
			continue
		}
		name := strings.TrimSuffix(base, ext)
		if names[name] == nil {
			names[name] = map[string]bool{}
		}
		names[name][ext] = true
	}
	var out []fixture
	for name, exts := range names {
		if !exts[".json"] || !exts[".msgpack"] {
			t.Errorf("fixtures/%s: needs both .json and .msgpack", name)
		}
		typ, variant, _ := strings.Cut(name, "@")
		out = append(out, fixture{name, typ, variant})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// TestFixtureCoverage: every frame type has a fixture, every method has an
// rpc@<method> and an rpc_result@<method> fixture, and every fixture names
// a frame of the catalog.
func TestFixtureCoverage(t *testing.T) {
	checkFixtureCoverage(t, "../../../protocol/schema/koewire", load(t, "../../../protocol/schema/koewire"))
}

func checkFixtureCoverage(t *testing.T, dir string, m *koegen.Model) {
	t.Helper()
	frames := map[string]bool{}
	for _, msg := range m.Messages {
		frames[msg.Type] = true
	}
	have := map[string]bool{}
	for _, f := range loadFixtures(t, dir) {
		have[f.name] = true
		have[f.typ] = true
		if !frames[f.typ] {
			t.Errorf("fixtures/%s: no frame type %s", f.name, f.typ)
		}
	}
	for _, msg := range m.Messages {
		if !have[msg.Type] {
			t.Errorf("frame %s has no fixture", msg.Type)
		}
	}
	for _, mt := range m.Methods {
		for _, f := range []string{"rpc@" + mt.Method, "rpc_result@" + mt.Method} {
			if !have[f] {
				t.Errorf("method %s has no fixture %s", mt.Method, f)
			}
		}
	}
	if !have["rpc_result@error"] {
		t.Error("fixture rpc_result@error is missing")
	}
}

// TestFixturesMatchSchema validates every fixture's fields against its frame
// schema and the params/result of rpc fixtures against their method, checks
// that only events carry seq, and that every uuid-format value is lower case.
func TestFixturesMatchSchema(t *testing.T) {
	checkFixturesMatchSchema(t, "../../../protocol/schema/koewire", load(t, "../../../protocol/schema/koewire"))
}

func checkFixturesMatchSchema(t *testing.T, dir string, m *koegen.Model) {
	t.Helper()
	c, _, err := koegen.Compiler(dir)
	if err != nil {
		t.Fatal(err)
	}
	compile := func(url string) *jsonschema.Schema {
		s, err := c.Compile(url)
		if err != nil {
			t.Fatalf("%s: %v", url, err)
		}
		return s
	}
	kinds := map[string]string{}
	for _, msg := range m.Messages {
		kinds[msg.Type] = msg.Kind
	}
	idBase := koegen.IDBase
	for _, f := range loadFixtures(t, dir) {
		path := filepath.Join(dir, "fixtures", f.name+".json")
		r, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		inst, err := jsonschema.UnmarshalJSON(r)
		r.Close()
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		frame, ok := inst.(map[string]any)
		if !ok {
			t.Errorf("%s: not an object", path)
			continue
		}
		if frame["type"] != f.typ {
			t.Errorf("%s: type %v, want %s (from the file name)", path, frame["type"], f.typ)
		}
		if _, hasSeq := frame["seq"]; hasSeq != (kinds[f.typ] == "event") {
			t.Errorf("%s: seq present = %v on a %s frame", path, hasSeq, kinds[f.typ])
		}
		fields := map[string]any{}
		for k, v := range frame {
			if k != "type" && k != "seq" {
				fields[k] = v
			}
		}
		if err := compile(idBase + "messages/" + f.typ + ".json").Validate(fields); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		checkUUIDs(t, path, fields)
		var method, part string
		switch {
		case f.typ == "rpc":
			method, part = f.method(), "params"
			if frame["method"] != method {
				t.Errorf("%s: method %v, want %s (from the file name)", path, frame["method"], method)
			}
		case f.typ == "rpc_result" && f.variant != "error" && !strings.HasPrefix(f.variant, "error_"):
			method, part = f.method(), "result"
		default:
			continue
		}
		v, ok := frame[part]
		if !ok {
			v = map[string]any{}
		}
		s := compile(idBase + "rpc/" + method + ".json#/properties/" + part)
		if err := s.Validate(v); err != nil {
			t.Errorf("%s: %s of %s: %v", path, part, method, err)
		}
	}
}

// checkUUIDs: KoeWire writes UUIDs in lower case. Any string that looks like a
// UUID in either case must be lower case.
func checkUUIDs(t *testing.T, path string, v any) {
	t.Helper()
	switch x := v.(type) {
	case string:
		if uuidRE.MatchString(strings.ToLower(x)) && x != strings.ToLower(x) {
			t.Errorf("%s: UUID %s is not lower case", path, x)
		}
	case map[string]any:
		for _, e := range x {
			checkUUIDs(t, path, e)
		}
	case []any:
		for _, e := range x {
			checkUUIDs(t, path, e)
		}
	}
}

// TestNoRelayTrustInKoeWire: a client can select a relay URL but never
// supply a raw DERP configuration or disable certificate checks.
func TestNoRelayTrustInKoeWire(t *testing.T) {
	forbidden := regexp.MustCompile(`(?i)derp|insecure`)
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch v := v.(type) {
		case map[string]any:
			if p, ok := v["properties"].(map[string]any); ok {
				for name := range p {
					if forbidden.MatchString(name) {
						t.Errorf("%s: field %q exposes relay trust through KoeWire", path, name)
					}
				}
			}
			for k, sub := range v {
				walk(path+"/"+k, sub)
			}
		case []any:
			for _, sub := range v {
				walk(path, sub)
			}
		}
	}
	files := 0
	for _, dir := range []string{"rpc", "messages", "defs"} {
		paths, err := filepath.Glob(filepath.Join("../../../protocol/schema/koewire", dir, "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range paths {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			var doc any
			if err := json.Unmarshal(b, &doc); err != nil {
				t.Fatalf("%s: %v", p, err)
			}
			walk(p, doc)
			files++
		}
	}
	if files == 0 {
		t.Fatal("no schema files")
	}
}
