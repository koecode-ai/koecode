// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// repoRoot is the module root, seen from this package's directory.
const repoRoot = "../.."

// copySchema copies schema/ (without fixtures and docs) to a temp dir.
func copySchema(t *testing.T) string {
	t.Helper()
	src := filepath.Join(repoRoot, "..", "protocol", "schema")
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if base := filepath.Base(rel); base == "fixtures" || base == "docs" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !strings.HasSuffix(p, ".json") && !strings.HasSuffix(p, ".yaml") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// The invalid-input tables need only the files they edit, the fields the
// text catalog names and their dependencies. Keep using the real schema.
var ruleFiles = []string{
	"messages/auth_status", "messages/resync", "messages/loopback.ports_changed", "messages/engine.notice",
	"rpc/engine.ping", "rpc/engine.info", "rpc/device.list", "rpc/clipboard.copy",
	"defs/Project", "defs/RpcError", "defs/Capability", "defs/DeviceCapability",
	"defs/EngineInfo", "defs/LoopbackPort", "defs/Text", "defs/EngineDebugInfo",
	"defs/PairedDevice", "defs/ProjectImage", "defs/RpcErrorCode", "defs/EngineColor",
	"defs/EngineKind", "defs/MachineKind", "defs/ClientInfo",
	"defs/PushProvider", "defs/DeviceRoute", "defs/ClientKind", "defs/ChatWatch",
}

// copyKoeWire copies the whole schema by default, or just the named schemas
// with an empty text catalog for the validation tables.
func copyKoeWire(t *testing.T, files ...string) string {
	t.Helper()
	if len(files) == 0 {
		return filepath.Join(copySchema(t), "koewire")
	}
	dir := filepath.Join(t.TempDir(), "koewire")
	for _, sub := range schemaDirs {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range append(slices.Clone(files), "koecode.asyncapi.yaml") {
		if !strings.HasSuffix(name, ".yaml") {
			name += ".json"
		}
		b, err := os.ReadFile(filepath.Join(koewireDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTexts(t, dir, "")
	if _, err := Load(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// koewireDir is the committed KoeWire schema.
var koewireDir = filepath.Join(repoRoot, "..", "protocol", "schema", "koewire")

// edit replaces old with new exactly once in a schema file of dir.
func edit(t *testing.T, dir, file, old, new string) {
	t.Helper()
	p := filepath.Join(dir, file)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), old); n != 1 {
		t.Fatalf("%s: %q occurs %d times, want 1", file, old, n)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runKoegen(args ...string) (int, string) {
	var out, errOut bytes.Buffer
	code := Run(args, &out, &errOut)
	return code, out.String() + errOut.String()
}

// TestCheckPasses: the committed generated code matches the schema (CA3).
func TestCheckPasses(t *testing.T) {
	if code, out := runKoegen("-check", "-root", repoRoot); code != 0 {
		t.Fatalf("koegen -check = %d:\n%s", code, out)
	}
}

// TestDeterministic: two generations give identical bytes.
func TestDeterministic(t *testing.T) {
	gen := func() map[string][]byte {
		m, err := Load(koewireDir)
		if err != nil {
			t.Fatal(err)
		}
		files, _, err := generateAll(m)
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	a, b := gen(), gen()
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("generated %d and %d files", len(a), len(b))
	}
	for p := range a {
		if !bytes.Equal(a[p], b[p]) {
			t.Errorf("%s differs between two runs", p)
		}
	}
}

// TestGeneratedCodeHasNoPaths: no absolute paths leak into generated files,
// so a checkout anywhere generates the same bytes.
func TestGeneratedCodeHasNoPaths(t *testing.T) {
	dir := copyKoeWire(t)
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, _, err := generateAll(m)
	if err != nil {
		t.Fatal(err)
	}
	for p, b := range files {
		if bytes.Contains(b, []byte(dir)) {
			t.Errorf("%s contains the schema path %s", p, dir)
		}
	}
	if code, out := runKoegen("-check", "-root", repoRoot, "-schema", dir); code != 0 {
		t.Fatalf("koegen -check from a copy of the schema = %d:\n%s", code, out)
	}
}

// TestGeneratedFilesCarrySPDX: every generated file starts with its
// licence: GPLv3 for the engine's Go packages, MIT for the clients and the
// schema's docs. The AsyncAPI document is written by hand and carries its
// own.
func TestGeneratedFilesCarrySPDX(t *testing.T) {
	m, err := Load(filepath.Join(repoRoot, filepath.FromSlash(schemaFolder)))
	if err != nil {
		t.Fatal(err)
	}
	files, _, err := generateAll(m)
	if err != nil {
		t.Fatal(err)
	}
	for p, b := range files {
		want := spdxSchema
		if strings.HasPrefix(p, "internal/") {
			want = spdxEngine
		}
		head := string(b)
		if i := strings.Index(head, "\n\n"); i >= 0 {
			head = head[:i+1]
		}
		if !strings.Contains(head, "SPDX-License-Identifier: "+want+"\n") &&
			!strings.Contains(head, "SPDX-License-Identifier: "+want+" -->") {
			t.Errorf("%s does not start with SPDX-License-Identifier: %s:\n%s", p, want, head)
		}
	}
}

// TestCheckFailsAfterFieldChange: changing a field without regenerating makes
// -check fail with a non-zero code (CA3).
func TestCheckFailsAfterFieldChange(t *testing.T) {
	for _, tc := range []struct{ name, file, old, new string }{
		{"rename", "messages/auth_status.json", `"hostname": {`, `"host_name": {`},
		{"retype", "messages/resync.json", `"last_seq": {
      "type": "integer"`, `"last_seq": {
      "type": "string"`},
		{"required", "defs/EngineInfo.json", `"required": [
    "engine_id",`, `"required": [
    "engine_id",
    "machine",`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyKoeWire(t)
			edit(t, dir, tc.file, tc.old, tc.new)
			code, out := runKoegen("-check", "-root", repoRoot, "-schema", dir)
			if code == 0 {
				t.Fatalf("koegen -check passed after editing %s:\n%s", tc.file, out)
			}
			if !strings.Contains(out, "differs: internal/wire/koewire/") {
				t.Errorf("output does not name the differing file:\n%s", out)
			}
		})
	}
}

// TestCheckReportsStaleFiles: a generated file the schema no longer produces
// makes -check fail.
func TestCheckReportsStaleFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "engine")
	if err := os.MkdirAll(filepath.Join(root, "..", "protocol"), 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := Load(koewireDir)
	if err != nil {
		t.Fatal(err)
	}
	files, owned, err := generateAll(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := write(root, files, owned); err != nil {
		t.Fatal(err)
	}
	if diffs, err := compare(root, files, owned); err != nil || len(diffs) != 0 {
		t.Fatalf("fresh output: diffs %v, err %v", diffs, err)
	}
	if err := os.WriteFile(filepath.Join(root, goDir, "old_gen.go"), []byte("package koewire\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diffs, err := compare(root, files, owned)
	if err != nil || len(diffs) != 1 || diffs[0] != "stale: internal/wire/koewire/old_gen.go" {
		t.Fatalf("diffs %v, err %v", diffs, err)
	}
	if _, err := write(root, files, owned); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, goDir, "old_gen.go")); !os.IsNotExist(err) {
		t.Errorf("stale file not removed: %v", err)
	}
}

// TestInvalidSchema: koegen rejects what is outside the subset, naming the
// file and the field.
func TestInvalidSchema(t *testing.T) {
	for _, tc := range []struct {
		name, file, old, new string
		want                 []string
	}{
		{"oneOf", "messages/auth_status.json", `"reason": {`, `"reason": {
      "oneOf": [],`, []string{"messages/auth_status.json", "properties.reason", `"oneOf"`}},
		{"bad type", "messages/resync.json", `"last_seq": {
      "type": "integer"`, `"last_seq": {
      "type": "int"`, []string{"messages/resync.json", "properties.last_seq.type", `"int"`}},
		{"missing def", "messages/auth_status.json", `"$ref": "../defs/EngineInfo.json"`, `"$ref": "../defs/Engine.json"`,
			[]string{"messages/auth_status.json", "properties.engine.$ref", "Engine does not exist"}},
		{"required unknown", "defs/EngineInfo.json", `"required": [
    "engine_id",`, `"required": [
    "engine_ids",`, []string{"defs/EngineInfo.json", "required", "engine_ids is not a property"}},
		{"enum on integer", "messages/resync.json", `"last_seq": {
      "type": "integer"`, `"last_seq": {
      "enum": ["a"],
      "type": "integer"`, []string{"messages/resync.json", "properties.last_seq.enum"}},
		{"nested object", "messages/resync.json", `"last_seq": {
      "type": "integer"`, `"last_seq": {
      "properties": {},
      "type": "object"`, []string{"messages/resync.json", "properties.last_seq", "nested object"}},
		{"bad capability", "messages/loopback.ports_changed.json", `"x-capability": "localhost_tunnel"`, `"x-capability": "teleport"`,
			[]string{"messages/loopback.ports_changed.json", "x-capability", "teleport"}},
		{"bad direction", "messages/resync.json", `"x-direction": "c2s"`, `"x-direction": "up"`,
			[]string{"messages/resync.json", "x-direction"}},
		{"no description", "messages/resync.json", `"description": "After reconnecting`, `"x-description": "After reconnecting`,
			[]string{"messages/resync.json", "description: missing"}},
		{"method without area", "rpc/engine.ping.json", `"x-area": "engine",`, ``,
			[]string{"rpc/engine.ping.json", `x-area: unknown area ""`}},
		{"metaschema", "defs/EngineInfo.json", `"required": [
    "engine_id",`, `"required": [
    7,`, []string{"defs/EngineInfo.json", "JSON Schema 2020-12"}},
		{"deprecated without its reason", "defs/EngineInfo.json", `"machine": {`, `"machine": {"deprecated": true,`,
			[]string{"defs/EngineInfo.json", "properties.machine", `"deprecated" is true`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyKoeWire(t, ruleFiles...)
			edit(t, dir, tc.file, tc.old, tc.new)
			_, err := Load(dir)
			if err == nil {
				t.Fatal("Load accepted the invalid schema")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error does not mention %q:\n%v", w, err)
				}
			}
			if code, out := runKoegen("-check", "-root", repoRoot, "-schema", dir); code == 0 || !strings.Contains(out, err.Error()) {
				t.Errorf("koegen -check did not report the schema error: %s", out)
			}
		})
	}
}

func TestSplitWords(t *testing.T) {
	for in, want := range map[string]string{
		"session_state": "SessionState", "projectId": "ProjectId", "engine.info": "EngineInfo",
		"mac-app": "MacApp", "RpcErrorCode": "RpcErrorCode", "oldStart": "OldStart", "rss_bytes": "RssBytes",
	} {
		if got := splitWords(in).Pascal(); got != want {
			t.Errorf("splitWords(%q).Pascal() = %q, want %q", in, got, want)
		}
	}
	if got := goName(splitWords("session_id")); got != "SessionID" {
		t.Errorf("goName(session_id) = %q", got)
	}
}

// errorFrame is a message named like a Swift, Kotlin and Foundation type,
// which the generators must suffix.
const errorFrame = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://koecode.ai/schema/p5/messages/error.json",
  "title": "error",
  "description": "A frame named like a platform type.",
  "type": "object",
  "x-kind": "event",
  "x-direction": "s2c",
  "x-area": "engine",
  "properties": {}
}
`

// loadWithError loads a copy of the KoeWire schema with errorFrame added.
func loadWithError(t *testing.T) *Model {
	t.Helper()
	dir := copyKoeWire(t)
	if err := os.WriteFile(filepath.Join(dir, "messages", "error.json"), []byte(errorFrame), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestSwiftNames: Swift casing, keyword escaping and the suffix for types
// that would shadow a Swift or Foundation type.
func TestSwiftNames(t *testing.T) {
	for in, want := range map[string]string{
		"session_id": "sessionID", "rpc_result": "rpcResult", "isRunning": "isRunning",
		"default": "`default`", "tool_use_id": "toolUseID", "console_logs": "consoleLogs",
	} {
		if got := swiftMember(splitWords(in)); got != want {
			t.Errorf("swiftMember(%q) = %q, want %q", in, got, want)
		}
	}
	// A parameter named self would shadow the instance in the init's body.
	for in, want := range map[string][2]string{
		"self": {"self self_", "self_"}, "default": {"`default`", "`default`"}, "session_id": {"sessionID", "sessionID"},
	} {
		if param, local := swiftInitParam(splitWords(in)); param != want[0] || local != want[1] {
			t.Errorf("swiftInitParam(%q) = %q, %q, want %q, %q", in, param, local, want[0], want[1])
		}
	}
	m := loadWithError(t)
	g := newSwiftGen(m)
	if len(g.err) > 0 {
		t.Fatal(g.err)
	}
	for canonical, want := range map[string]string{"Error": "ErrorMessage", "RpcResult": "RPCResult", "RpcError": "RPCError", "Text": "TextType"} {
		if got := g.types[canonical]; got != want {
			t.Errorf("Swift type of %s = %q, want %q", canonical, got, want)
		}
	}
}

// TestKotlinNames: Kotlin casing, keyword escaping, string literals and the
// suffix for types that would shadow a Kotlin or JVM type.
func TestKotlinNames(t *testing.T) {
	for in, want := range map[string]string{
		"session_id": "sessionId", "rpc_result": "rpcResult", "isRunning": "isRunning",
		"object": "`object`", "tool_use_id": "toolUseId", "console_logs": "consoleLogs",
	} {
		if got := kotlinMember(splitWords(in)); got != want {
			t.Errorf("kotlinMember(%q) = %q, want %q", in, got, want)
		}
	}
	if got := kotlinQuote("a$b\"c\\\n\x01"); got != `"a\$b\"c\\\n\u0001"` {
		t.Errorf("kotlinQuote = %s", got)
	}
	// Only componentN() is a data class's own; plans have components and
	// componentId.
	for name, want := range map[string]bool{
		"component1": true, "component12": true,
		"component": false, "components": false, "componentId": false, "componentCount": false,
	} {
		if got := isDataComponent(name); got != want {
			t.Errorf("isDataComponent(%q) = %v, want %v", name, got, want)
		}
	}
	m := loadWithError(t)
	g := newKotlinGen(m)
	if len(g.err) > 0 {
		t.Fatal(g.err)
	}
	for canonical, want := range map[string]string{"Error": "ErrorMessage", "RpcResult": "RpcResult", "Session": "Session"} {
		if got := g.types[canonical]; got != want {
			t.Errorf("Kotlin type of %s = %q, want %q", canonical, got, want)
		}
	}
}

// TestTypeScriptNames: TypeScript casing, string literals and the suffix for
// types that would shadow a JavaScript or TypeScript global.
func TestTypeScriptNames(t *testing.T) {
	for in, want := range map[string]string{
		"session_id": "sessionId", "rpc_result": "rpcResult", "isRunning": "isRunning",
		"default": "default", "delete": "delete", "tool_use_id": "toolUseId",
	} {
		if got := tsMember(splitWords(in)); got != want {
			t.Errorf("tsMember(%q) = %q, want %q", in, got, want)
		}
	}
	if got := tsQuote("a\"b\\c\n<\u2028"); got != `"a\"b\\c\n<\u2028"` {
		t.Errorf("tsQuote = %s", got)
	}
	for in, want := range map[string]string{"MacApp": "MacApp", "1x": `"1x"`, "": `""`} {
		if got := tsKey(in); got != want {
			t.Errorf("tsKey(%q) = %s, want %s", in, got, want)
		}
	}
	m := loadWithError(t)
	g := newTSGen(m)
	if len(g.err) > 0 {
		t.Fatal(g.err)
	}
	for canonical, want := range map[string]string{"Error": "ErrorMessage", "RpcResult": "RpcResult", "Text": "Text", "Session": "Session"} {
		if got := g.types[canonical]; got != want {
			t.Errorf("TypeScript type of %s = %q, want %q", canonical, got, want)
		}
	}
	for _, name := range []string{"Map", "Set", "Record", "Object", "Promise", "Error", "Array", "String", "Date"} {
		if !tsShadowed[name] {
			t.Errorf("%s is not reserved", name)
		}
	}
}

// TestCheckTypeScriptPackage: a generated file of the TypeScript package
// edited by hand, or one too many in its generated folder, makes -check fail
// and name it.
func TestCheckTypeScriptPackage(t *testing.T) {
	root := filepath.Join(t.TempDir(), "engine")
	if err := os.MkdirAll(filepath.Join(root, "..", "protocol"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out := runKoegen("-root", root, "-schema", koewireDir); code != 0 {
		t.Fatalf("koegen = %d:\n%s", code, out)
	}
	if code, out := runKoegen("-check", "-root", root, "-schema", koewireDir); code != 0 {
		t.Fatalf("koegen -check on a fresh output = %d:\n%s", code, out)
	}
	dir := filepath.Join(root, filepath.FromSlash(typeScriptDir))
	defs := filepath.Join(dir, "defs.ts")
	b, err := os.ReadFile(defs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(defs, append(b, []byte("// edited\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old.ts"), []byte("export {};\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := runKoegen("-check", "-root", root, "-schema", koewireDir)
	if code == 0 {
		t.Fatalf("koegen -check passed with an edited and a stale file:\n%s", out)
	}
	for _, want := range []string{
		"differs: " + typeScriptDir + "/defs.ts",
		"stale: " + typeScriptDir + "/old.ts",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not say %q:\n%s", want, out)
		}
	}
}

// TestRules: the rules of the catalog's frames and fields.
func TestRules(t *testing.T) {
	for _, tc := range []struct{ name, file, old, new, want string }{
		{"ConnectionSettingsWrongBound", "defs/DirectAddress.json", `"maximum": 65535`, `"maxLength": 65535`, "invalid bound or incompatible field type"},
		{"ConnectionSettingsRange", "defs/DirectAddress.json", `"minimum": 1`, `"minimum": 65536`, "missing or inconsistent field bounds"},
		{"ephemeral", "messages/resync.json", `"x-kind": "control",`, `"x-kind": "control", "x-ephemeral": true,`, "x-ephemeral: not used in koewire"},
		{"kind", "messages/resync.json", `"x-kind": "control",`, `"x-kind": "query",`, "x-kind: must be control, event or stream"},
		{"client event", "messages/resync.json", `"x-kind": "control",`, `"x-kind": "event",`, "events go from the engine to the client"},
		{"seconds", "defs/Project.json", `"format": "unix-ms"`, `"format": "date-time-seconds"`, `format "date-time-seconds" is not supported`},
		{"area", "messages/resync.json", `"x-area": "connection"`, `"x-area": "auth"`, `unknown area "auth"`},
		{"number", "messages/resync.json", `"last_seq": {
      "type": "integer"`, `"last_seq": {
      "type": "number"`, "messages/resync.json: properties.last_seq.type: koewire has no floating-point fields"},
		{"internal message", "messages/resync.json", `"x-kind": "control",`, `"x-kind": "control", "x-internal": true,`, "messages/resync.json: x-internal: only methods and defs carry x-internal"},
		{"internal def in a public one", "defs/DirectAddress.json", `"type": "object",`, `"type": "object", "x-internal": true,`, "def DirectAddress is internal (x-internal) and this is not"},
		{"camelCase", "messages/resync.json", `"boot_id": {`, `"bootId": {`, "messages/resync.json: properties.bootId: property name must match"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyKoeWire(t)
			edit(t, dir, tc.file, tc.old, tc.new)
			_, err := Load(dir)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error with %q", err, tc.want)
			}
		})
	}
}

// TestMethodMeta: x-auth is required on every method and x-auth, x-callee
// and x-concurrency take only their values; x-device-capability is required
// on device rpcs, only there, and agrees with the enum and the description;
// the error names the file and the field. Only methods carry them.
func TestMethodMeta(t *testing.T) {
	const infoAuth = `  "x-auth": [
    "device",
    "cli",
    "desktop_app",
    "mac_app"
  ],
`
	for _, tc := range []struct{ name, file, old, new, want string }{
		{"missing x-auth", "rpc/engine.info.json", infoAuth, "", "rpc/engine.info.json: x-auth: missing"},
		{"empty x-auth", "rpc/engine.info.json", infoAuth, `  "x-auth": [],
`, "rpc/engine.info.json: x-auth: must be a non-empty array of roles"},
		{"x-auth not a list", "rpc/engine.info.json", infoAuth, `  "x-auth": "cli",
`, "rpc/engine.info.json: x-auth: must be a non-empty array of roles"},
		{"unknown role", "rpc/device.list.json", `"mac_app"`, `"admin"`, "rpc/device.list.json: x-auth[2]: unknown role admin"},
		{"role twice", "rpc/device.list.json", `"mac_app"`, `"cli"`, `rpc/device.list.json: x-auth[2]: role "cli" listed twice`},
		{"unknown callee", "rpc/engine.info.json", `"x-concurrency": "inline"`, `"x-concurrency": "inline", "x-callee": "phone"`, "rpc/engine.info.json: x-callee: must be engine, client"},
		{"unknown concurrency", "rpc/engine.info.json", `"x-concurrency": "inline"`, `"x-concurrency": "eager"`, "rpc/engine.info.json: x-concurrency: must be inline, ordered, parallel"},
		{"on a message", "messages/resync.json", `"x-kind": "control",`, `"x-kind": "control", "x-auth": ["cli"],`, "messages/resync.json: x-auth: only rpc methods carry x-auth"},
		{"on a def", "defs/Project.json", `"type": "object",`, `"type": "object", "x-concurrency": "inline",`, "defs/Project.json: x-concurrency: only rpc methods carry x-concurrency"},
		// A device rpc names its DeviceCapability (x-device-capability),
		// one of the enum's, and its description says the same: the
		// method→capability table the engine uses is generated from it.
		{"device rpc without its capability", "rpc/clipboard.copy.json", `  "x-device-capability": "clipboard",
`, "", "rpc/clipboard.copy.json: x-device-capability: missing"},
		{"unknown device capability", "rpc/clipboard.copy.json", `"x-device-capability": "clipboard"`, `"x-device-capability": "teleport"`,
			`rpc/clipboard.copy.json: x-device-capability: "teleport" is not a value of defs/DeviceCapability.json`},
		{"device capability not a string", "rpc/clipboard.copy.json", `"x-device-capability": "clipboard"`, `"x-device-capability": 3`,
			"rpc/clipboard.copy.json: x-device-capability: must be a string"},
		{"prose disagrees", "rpc/clipboard.copy.json", `"x-device-capability": "clipboard"`, `"x-device-capability": "share"`,
			"rpc/clipboard.copy.json: description: must say \"Device capability: `share`.\", as its x-device-capability does"},
		{"prose missing", "rpc/clipboard.copy.json", "Device capability: `clipboard`. ", "",
			"rpc/clipboard.copy.json: description: must say \"Device capability: `clipboard`.\""},
		{"device capability on an engine method", "rpc/engine.info.json", `"x-concurrency": "inline"`, `"x-concurrency": "inline", "x-device-capability": "clipboard"`,
			"rpc/engine.info.json: x-device-capability: only device rpcs (x-callee client) carry x-device-capability"},
		{"device capability on a message", "messages/resync.json", `"x-kind": "control",`, `"x-kind": "control", "x-device-capability": "clipboard",`,
			"messages/resync.json: x-device-capability: only rpc methods carry x-device-capability"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyKoeWire(t, ruleFiles...)
			edit(t, dir, tc.file, tc.old, tc.new)
			_, err := Load(dir)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error with %q", err, tc.want)
			}
			if code, out := runKoegen("-check", "-root", repoRoot, "-schema", dir); code == 0 || !strings.Contains(out, err.Error()) {
				t.Errorf("koegen -check did not report the schema error: %s", out)
			}
		})
	}
}

// TestGoRPCDescriptorNames: each method's descriptor RPC<Name> is a name
// koegen reserves, so a def spelled the same in Go is a collision.
func TestGoRPCDescriptorNames(t *testing.T) {
	m := loadWithError(t)
	g := newGoGen(m)
	if err := g.failed("Go name collisions"); err != nil {
		t.Fatal(err)
	}
	if by := g.taken["RPCEngineInfo"]; by != "rpc/engine.info.json" {
		t.Fatalf("RPCEngineInfo is taken by %q, want rpc/engine.info.json", by)
	}
	m.Defs = append(m.Defs, &Struct{Name: splitWords("RpcEngineInfo"), File: "defs/RpcEngineInfo.json"})
	err := newGoGen(m).failed("Go name collisions")
	if err == nil || !strings.Contains(err.Error(), "RPCEngineInfo is also declared by") {
		t.Fatalf("got %v, want a collision on RPCEngineInfo", err)
	}
}

// TestMethodsGen: methods_gen.go follows the schema's metadata, with the
// defaults filled in, and -check notices when it no longer does.
func TestMethodsGen(t *testing.T) {
	// A device rpc's description says its device capability, and the
	// description is in every client library's doc comments: proseDir has
	// that change alone, dir the metadata too.
	prose := func(dir string) {
		edit(t, dir, "rpc/device.list.json", `"The devices the engine trusts."`, `"The devices the engine trusts. Device capability: `+"`finder`"+`."`)
	}
	proseDir := copyKoeWire(t)
	prose(proseDir)
	dir := copyKoeWire(t)
	prose(dir)
	edit(t, dir, "rpc/device.list.json", `"x-auth": [
    "cli",`, `"x-callee": "client",
  "x-device-capability": "finder",
  "x-concurrency": "parallel",
  "x-auth": [
    "device",
    "cli",`)
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, _, err := generateAll(m)
	if err != nil {
		t.Fatal(err)
	}
	src := string(files["internal/wire/koewire/methods_gen.go"])
	// gofmt aligns the table to its longest name, which grows with every
	// method added: compare with runs of blanks collapsed.
	collapse := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	flat := collapse(src)
	for _, want := range []string{
		"MethodDeviceList: {Name: MethodDeviceList, Auth: []Role{RoleDevice, RoleCLI, RoleDesktopApp, RoleMacApp}, Callee: CalleeClient, Concurrency: ConcurrencyParallel, Capability: \"\"},",
		// Defaults: engine and ordered.
		"MethodChatHistory: {Name: MethodChatHistory, Auth: []Role{RoleDevice, RoleCLI, RoleDesktopApp, RoleMacApp}, Callee: CalleeEngine, Concurrency: ConcurrencyOrdered, Capability: \"\"},",
		"MethodEnginePing: {Name: MethodEnginePing, Auth: []Role{RoleUnauthenticated, RoleDevice, RoleCLI, RoleDesktopApp, RoleMacApp}, Callee: CalleeEngine, Concurrency: ConcurrencyInline, Capability: \"\"},",
		"RoleSession Role = \"session\"",
		// The device rpcs' table: the new one and today's.
		"MethodDeviceList: DeviceCapabilityFinder,",
		"MethodClipboardCopy: DeviceCapabilityClipboard,",
	} {
		if !strings.Contains(flat, collapse(want)) {
			t.Errorf("methods_gen.go lacks %q:\n%s", want, src)
		}
	}
	devices := flat[strings.Index(flat, "var DeviceCapabilities"):]
	for _, mt := range m.Methods {
		if !strings.Contains(flat, " Method"+goName(mt.Name)+": {Name:") {
			t.Errorf("methods_gen.go has no entry for %s", mt.Method)
		}
		inTable := strings.Contains(devices, " Method"+goName(mt.Name)+": DeviceCapability")
		if inTable != (mt.Callee == "client") {
			t.Errorf("%s (x-callee %s): in DeviceCapabilities = %t", mt.Method, mt.Callee, inTable)
		}
	}
	code, out := runKoegen("-check", "-root", repoRoot, "-schema", dir)
	if code == 0 || !strings.Contains(out, "differs: internal/wire/koewire/methods_gen.go") {
		t.Fatalf("koegen -check = %d after changing the metadata, want methods_gen.go to differ:\n%s", code, out)
	}
	// Changing the metadata changes no Swift or Kotlin file beyond what the
	// description changed; the TypeScript package carries the metadata in
	// its method descriptors.
	_, proseOut := runKoegen("-check", "-root", repoRoot, "-schema", proseDir)
	byProse := strings.Split(proseOut, "\n")
	for _, line := range strings.Split(out, "\n") {
		if (strings.Contains(line, "../protocol/clients/swift/") || strings.Contains(line, "../protocol/clients/kotlin/")) && !slices.Contains(byProse, line) {
			t.Errorf("a client library changed with the method metadata: %s", line)
		}
	}
	tsRPC := typeScriptDir + "/rpc.ts"
	if !strings.Contains(out, "differs: "+tsRPC) {
		t.Errorf("koegen -check does not name %s:\n%s", tsRPC, out)
	}
	for _, want := range []string{
		`DeviceList: rpcMethod<DeviceListParams, DeviceListResult>({
    name: "device.list",
    auth: ["device", "cli", "desktop_app", "mac_app"],
    callee: "client",
    concurrency: "parallel",`,
		`EnginePing: rpcMethod<EnginePingParams, EnginePingResult>({
    name: "engine.ping",
    auth: ["unauthenticated", "device", "cli", "desktop_app", "mac_app"],
    callee: "engine",
    concurrency: "inline",`,
		`export type Role = "unauthenticated" | "device" | "cli" | "desktop_app" | "mac_app" | "session";`,
	} {
		if !strings.Contains(string(files[tsRPC]), want) {
			t.Errorf("%s lacks %q", tsRPC, want)
		}
	}
}

// TestDocsIndexNamesProtocolAndLicense: the generated index says which
// protocol it documents and links the MIT license, and every link it adds
// resolves from where the index is written.
func TestDocsIndexNamesProtocolAndLicense(t *testing.T) {
	m, err := Load(koewireDir)
	if err != nil {
		t.Fatal(err)
	}
	out, err := generateDocs(m)
	if err != nil {
		t.Fatal(err)
	}
	index := docsDir + "/index.md"
	got := string(out.files[index])
	for _, w := range []string{
		"# KoeWire reference",
		"This is the reference of **KoeWire**, the protocol between the KoeCode engine and its clients.",
		"[MIT license](../../LICENSE)",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("%s lacks %q", index, w)
		}
	}
	for _, link := range []string{"../README.md", "../../LICENSE"} {
		if !strings.Contains(got, "]("+link+")") {
			t.Errorf("%s does not link %s", index, link)
			continue
		}
		p := filepath.Join(repoRoot, filepath.FromSlash(docsDir), filepath.FromSlash(link))
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: link %s does not resolve: %v", index, link, err)
		}
	}
}

// TestClientPackagesCarryMITLicense: clients/ and every generated client
// package (Swift, Kotlin and TypeScript) have a LICENSE equal to
// ../protocol/schema/LICENSE, since the generated code is MIT like the schema it comes
// from.
func TestClientPackagesCarryMITLicense(t *testing.T) {
	mit, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(schemaLicense)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(mit, []byte("MIT License")) {
		t.Fatalf("%s is not the MIT license", schemaLicense)
	}
	pkgs := []string{"../protocol/clients"}
	for _, dir := range []string{swiftDir, kotlinDir, typeScriptDir} {
		// The package is clients/<language>/<name>.
		parts := strings.SplitN(dir, "/", 6)
		pkgs = append(pkgs, strings.Join(parts[:5], "/"))
	}
	for _, pkg := range pkgs {
		got, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(pkg), "LICENSE"))
		if err != nil {
			t.Errorf("%s: %v", pkg, err)
			continue
		}
		if !bytes.Equal(got, mit) {
			t.Errorf("%s/LICENSE differs from %s", pkg, schemaLicense)
		}
	}
}

func TestKnownUnknownEnumValue(t *testing.T) {
	n := enumCaseName("unknown")
	if swiftDot(n) != "explicitlyUnknown" || n.Pascal() != "ExplicitlyUnknown" {
		t.Fatal(n)
	}
}
