// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package schematest

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vmihailenco/msgpack/v5"

	"koecode.ai/engine/internal/koegen"
)

// addedFrame is a KoeWire frame that is not in the catalog: a new event.
const addedFrame = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://koecode.ai/schema/p5/messages/test.added.json",
  "title": "test.added",
  "description": "A frame added by TestAddFrame. Only its JSON and its fixture are written.",
  "type": "object",
  "x-kind": "event",
  "x-direction": "s2c",
  "x-area": "engine",
  "properties": {
    "note": {
      "type": "string",
      "description": "Any text."
    }
  },
  "required": [
    "note"
  ]
}
`

// TestAddFrame: adding a frame is writing its JSON and its fixture and
// running koegen. In a copy of the schema, the new frame fails the checks
// until koegen runs; after it, koegen -check and every schema check pass,
// with the frame in the generated sections of the AsyncAPI document, which
// nobody edited by hand.
func TestAddFrame(t *testing.T) {
	root := filepath.Join(t.TempDir(), "engine")
	if err := os.MkdirAll(filepath.Join(root, "..", "protocol"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(root, "..", "protocol", "schema"), os.DirFS("../../../protocol/schema")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "..", "protocol", "schema", "koewire")
	write := func(rel string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, rel), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	frame := map[string]any{"type": "test.added", "seq": 1, "note": "hello"}
	pack, err := msgpack.Marshal(frame)
	if err != nil {
		t.Fatal(err)
	}
	write("messages/test.added.json", []byte(addedFrame))
	write("fixtures/test.added.json", []byte(`{"type": "test.added", "seq": 1, "note": "hello"}`+"\n"))
	write("fixtures/test.added.msgpack", pack)

	if _, err := koegen.CheckSchema(dir); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("before koegen runs, CheckSchema = %v, want the AsyncAPI document out of date", err)
	}
	run := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		if code := koegen.Run(append(args, "-root", root), &out, &out); code != 0 {
			t.Fatalf("koegen %v = %d:\n%s", args, code, out.String())
		}
	}
	run()
	run("-check")

	m := load(t, dir)
	checkFixtureCoverage(t, dir, m)
	checkFixturesMatchSchema(t, dir, m)
	doc, err := os.ReadFile(filepath.Join(dir, "koecode.asyncapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"      test.added:\n        $ref: '#/components/messages/test.added'\n",
		"      - $ref: '#/channels/websocketTcp/messages/test.added'\n",
		"      - $ref: '#/channels/websocketUnix/messages/test.added'\n",
		"    test.added:\n      name: test.added\n",
		"      $ref: 'messages/test.added.json'\n",
	} {
		if !strings.Contains(string(doc), want) {
			t.Errorf("the AsyncAPI document lacks %q", want)
		}
	}
	if n := strings.Count(string(doc), "'#/components/messages/test.added'"); n != 2 {
		t.Errorf("test.added is on %d channels, want 2", n)
	}
}
