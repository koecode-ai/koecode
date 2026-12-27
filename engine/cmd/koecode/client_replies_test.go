// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// What a client sees of a reply streamed in chunks: `koecode serve` runs
// the Codex and OpenCode providers over their fakes, replaying a real
// recording whose answer is providertest.ChunkedReply in
// providertest.MinChunks deltas, and a KoeWire client keeps every chat change.
// The clients' voice reads an assistant item once, when it first appears,
// so it must appear whole and never change.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	cxfake "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	cxrec "koecode.ai/engine/internal/testutil/fakecodex/recordings"
	ocfake "koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	ocrec "koecode.ai/engine/internal/testutil/fakeopencode/recordings"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire"
)

// chunkedRecording writes a recording derived by retext (a recordings
// package's Retext) with providertest.ChunkedReply in chunks, and returns
// its path.
func chunkedRecording(t *testing.T, retext func(name, from string, chunks []string) ([]byte, error), name, from string) string {
	t.Helper()
	b, err := retext(name, from, providertest.Chunks(providertest.ChunkedReply, providertest.MinChunks))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "chunked.jsonl")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// checkReplyWhole sends a prompt to a new session of kind (model when not
// empty) over a KoeWire client and checks every chat change of the turn: each
// assistant item first appears with providertest.ChunkedReply, whole, and
// is never sent again with another text.
func checkReplyWhole(t *testing.T, more provider.Provider, kind koewire.AgentProvider, model string) {
	r := startServeWith(t, script.Script{}, more)
	ctx := testutil.Context(t, 30*time.Second)
	c, err := client.Dial(ctx, client.Options{Socket: r.sock, AppVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	proj, err := c.CreateProject(ctx, "Proyecto", r.cwd)
	if err != nil {
		t.Fatal(err)
	}
	params := koewire.SessionCreateParams{ProjectID: proj.ID, Provider: &kind}
	if model != "" {
		params.Model = &model
	}
	s, err := c.CreateSession(ctx, params, true)
	if err != nil {
		t.Fatal(err)
	}
	var seen []koewire.ChatItem // every assistant item sent, in order
	turn, err := c.SendPrompt(ctx, s, "Answer in three sentences.", true, func(f koewire.Frame) {
		if up, ok := f.Msg.(*koewire.ChatUpsert); ok && strings.EqualFold(up.Item.SessionID, s.ID) && up.Item.Assistant != nil {
			seen = append(seen, up.Item)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if turn.Outcome != client.OutcomeFinished {
		t.Fatalf("turn %+v", turn)
	}
	first := map[string]string{}
	for _, it := range seen {
		text, again := first[it.ID]
		switch {
		case !again && it.Assistant.Text != providertest.ChunkedReply:
			t.Errorf("assistant item %s first appeared with %q, want the whole reply %q", it.ID, it.Assistant.Text, providertest.ChunkedReply)
		case again && it.Assistant.Text != text:
			t.Errorf("assistant item %s changed from %q to %q", it.ID, text, it.Assistant.Text)
		}
		if !again {
			first[it.ID] = it.Assistant.Text
		}
	}
	if len(first) != 1 {
		t.Errorf("%d assistant items (%d changes), want one", len(first), len(seen))
	}
}

// TestClientCodexReplyWhole: a Codex reply streamed in chunks reaches the
// clients' chat whole, from its first appearance.
func TestClientCodexReplyWhole(t *testing.T) {
	cx, _ := cxfake.New(t, chunkedRecording(t, cxrec.Retext, "text", sm.TextReply()))
	checkReplyWhole(t, cx, koewire.AgentProviderCodex, "")
}

// TestClientOpenCodeReplyWhole: an OpenCode reply streamed in chunks
// reaches the clients' chat whole, from its first appearance.
func TestClientOpenCodeReplyWhole(t *testing.T) {
	rec, err := ocrec.Load("text")
	if err != nil {
		t.Fatal(err)
	}
	var reply strings.Builder
	for _, ev := range rec.Events() {
		var d struct{ SessionID, Delta string }
		if ev.Type == "session.text.delta" && json.Unmarshal(ev.Data, &d) == nil && d.SessionID == ocrec.Session {
			reply.WriteString(d.Delta)
		}
	}
	oc, _ := ocfake.New(t, chunkedRecording(t, ocrec.Retext, "text", reply.String()))
	checkReplyWhole(t, oc, koewire.AgentProviderOpencode, ocfake.Model)
}
