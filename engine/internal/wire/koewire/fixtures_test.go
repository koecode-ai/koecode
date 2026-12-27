// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const fixturesDir = "../../../../protocol/schema/koewire/fixtures"

var update = flag.Bool("update", false, "write each fixture's .msgpack from its .json")

// fixtureNames lists the fixtures of ../protocol/schema/koewire/fixtures: <type>[@<variant>].
// Coverage of the catalog is checked in internal/schematest/schema_test.go.
func fixtureNames(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(fixturesDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no fixtures found")
	}
	names := make([]string, len(paths))
	for i, p := range paths {
		names[i] = strings.TrimSuffix(filepath.Base(p), ".json")
	}
	return names
}

func decodeFixture(t *testing.T, what string, b []byte, typ string) Frame {
	t.Helper()
	f, err := Decode(b)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if f.Type != typ {
		t.Fatalf("%s: type %q, want %q", what, f.Type, typ)
	}
	if u, ok := f.Msg.(*Unknown); ok {
		t.Fatalf("%s: decoded as unknown %q", what, u.Type)
	}
	if info, _ := LookupMessage(MessageType(typ)); (f.Seq != nil) != (info.Kind == KindEvent) {
		t.Fatalf("%s: seq present = %v on a %s frame; only events carry seq", what, f.Seq != nil, info.Kind)
	}
	return f
}

// TestFixtures reads every fixture's .json strictly, checks that its .msgpack
// holds exactly the canonical encoding of the same frame (with -update, writes
// it), decodes the .msgpack back, and round-trips both encodings. For rpc and
// rpc_result fixtures the variant is the method, or <method>@<case> for a
// second fixture of it, and the method's typed params or result must parse.
func TestFixtures(t *testing.T) {
	for _, name := range fixtureNames(t) {
		t.Run(name, func(t *testing.T) {
			typ, variant, _ := strings.Cut(name, "@")
			js, err := os.ReadFile(filepath.Join(fixturesDir, name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			want := decodeFixture(t, "json", js, typ)
			canonical, err := Encode(want)
			if err != nil {
				t.Fatal(err)
			}
			mpPath := filepath.Join(fixturesDir, name+".msgpack")
			if *update {
				if err := os.WriteFile(mpPath, canonical, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			mp, err := os.ReadFile(mpPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(mp, canonical) {
				t.Fatalf("%s.msgpack is not the canonical encoding of %s.json (run with -update)", name, name)
			}
			got := decodeFixture(t, "msgpack", mp, typ)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("msgpack and json differ:\nmsgpack: %#v\njson:    %#v", got.Msg, want.Msg)
			}
			rj, err := EncodeJSON(got)
			if err != nil {
				t.Fatal(err)
			}
			if again := decodeFixture(t, "re-encoded json", rj, typ); !reflect.DeepEqual(again, got) {
				t.Fatalf("json round trip differs:\nafter:  %#v\nbefore: %#v", again.Msg, got.Msg)
			}
			checkRPC(t, got, variant)
		})
	}
}

// variantMethod is the method an rpc or rpc_result variant names: the variant
// itself, or the part before the @ in <method>@<case>.
func variantMethod(variant string) string {
	method, _, _ := strings.Cut(variant, "@")
	return method
}

// isErrorVariant reports an error answer's variant: error or error_<case>
// (method names always have a dot).
func isErrorVariant(variant string) bool {
	return variant == "error" || strings.HasPrefix(variant, "error_")
}

func checkRPC(t *testing.T, f Frame, variant string) {
	t.Helper()
	switch m := f.Msg.(type) {
	case *RPC:
		if variantMethod(variant) != m.Method {
			t.Fatalf("rpc fixture variant %q must be its method %q or %q@<case>", variant, m.Method, m.Method)
		}
		rm, ok := RPCMethodByName(m.Method)
		if !ok {
			t.Fatalf("rpc fixture of %s, a method the schema does not list", m.Method)
		}
		if _, err := rm.ParseParamsAny(m); err != nil {
			t.Fatalf("typed params of %s: %v", m.Method, err)
		}
	case *RPCResult:
		if isErrorVariant(variant) {
			if m.Error == nil {
				t.Fatalf("rpc_result@%s has no error", variant)
			}
			return
		}
		method := variantMethod(variant)
		rm, ok := RPCMethodByName(method)
		if !ok {
			t.Fatalf("rpc_result fixture of %s, a method the schema does not list", method)
		}
		res, err := rm.ParseResultAny(m)
		if err != nil {
			t.Fatalf("typed result of %s: %v", method, err)
		}
		if res == nil {
			t.Fatal("nil result")
		}
	}
}

// An older engine may include its CLI version in the initial handshake.
func TestWelcomeWithRetiredEngineField(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(fixturesDir, "welcome@authenticated.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := decodeFixture(t, "current", b, "welcome")
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	raw["engine"].(map[string]any)["claude_version"] = "2.1"
	// Use the fixture's original integer widths in both encodings.
	old := bytes.Replace(b, []byte(`"engine_id":`), []byte(`"claude_version":"2.1","engine_id":`), 1)
	for _, key := range []string{"protocol_version", "last_seq", "max_frame_bytes"} {
		raw[key] = int64(raw[key].(float64))
	}
	for _, frame := range [][]byte{old, mp(t, raw)} {
		got := decodeFixture(t, "older", frame, "welcome")
		if !reflect.DeepEqual(got.Msg, want.Msg) {
			t.Fatalf("older welcome: %+v", got.Msg)
		}
	}
}
