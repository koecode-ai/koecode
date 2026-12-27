// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAsyncAPISectionsCheck: an edit inside a generated section of the
// AsyncAPI document makes -check fail, and koegen puts the section back.
func TestAsyncAPISectionsCheck(t *testing.T) {
	const file = "koewire/koecode.asyncapi.yaml"
	root := filepath.Join(t.TempDir(), "engine")
	if err := os.MkdirAll(filepath.Join(root, "..", "protocol"), 0o755); err != nil {
		t.Fatal(err)
	}
	schema := filepath.Join(root, "..", "protocol", "schema")
	if err := os.Rename(copySchema(t), schema); err != nil {
		t.Fatal(err)
	}
	edit(t, schema, file, "      - $ref: '#/channels/websocketUnix/messages/welcome'\n", "")
	code, out := runKoegen("-check", "-root", root)
	if want := "differs: ../protocol/schema/" + file; code == 0 || !strings.Contains(out, want) {
		t.Fatalf("koegen -check = %d, want a failure with %q:\n%s", code, want, out)
	}
	if code, out := runKoegen("-root", root); code != 0 {
		t.Fatalf("koegen: %s", out)
	}
	got, err := os.ReadFile(filepath.Join(schema, file))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(repoRoot, "..", "protocol", "schema", file))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("koegen did not restore the generated section")
	}
}

// TestAsyncAPIErrors: wrong markers and documents that no longer carry every
// message where its direction says are reported with the file.
func TestAsyncAPIErrors(t *testing.T) {
	const send = "# koegen:begin send-messages websocketTcp"
	for _, tc := range []struct{ name, old, new, want string }{
		{"unknown section", send, "# koegen:begin sent-messages websocketTcp", `unknown generated section "sent-messages"`},
		{"unknown channel", send, "# koegen:begin send-messages websocketHttp", `unknown channel "websocketHttp"`},
		{"missing channel", send, "# koegen:begin send-messages", `takes 1 argument(s), got 0`},
		{"not closed", send + "\n", send + "\n      # koegen:begin channel-messages\n", "is not closed before line"},
		{"end alone", "    action: receive\n    description: Frames a client sends to the engine.\n    channel:\n      $ref: '#/channels/websocketTcp'\n",
			"    action: receive\n    description: Frames a client sends to the engine.\n    # koegen:end\n    channel:\n      $ref: '#/channels/websocketTcp'\n", "# koegen:end without # koegen:begin"},
		{"rpc operation gone", "  deviceRpcTcp:\n    action: send", "  deviceRpcTcp:\n    action: receive",
			"channel websocketTcp: rpc (both) is sent=false received=true"},
		{"channel gone", "  websocketUnix:\n    address: /", "  websocketPipe:\n    address: /", "channels: websocketUnix is missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyKoeWire(t)
			edit(t, dir, "koecode.asyncapi.yaml", tc.old, tc.new)
			m, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			_, err = AsyncAPI(m)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "koecode.asyncapi.yaml") {
				t.Fatalf("got %v, want an error with %q", err, tc.want)
			}
		})
	}
}
