// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// A write brings its whole file in the call's input: the chat's events and
// pages carry the start of it, marked, and chat.item the whole. One larger
// than a frame is cut there too, and the chat still opens.
func TestToolInputTravelsClipped(t *testing.T) {
	file := strings.Repeat("línea\n", 10<<10)
	huge := strings.Repeat("x", server.KoeWireMaxFrameBytes+200<<10)
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{{
		{Tool: &script.ToolCall{Name: "Write", Input: map[string]any{"file_path": "/tmp/a", "content": file}}},
		{Tool: &script.ToolCall{Name: "Write", Input: map[string]any{"file_path": "/tmp/b", "content": huge}}},
		{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}}},
		script.Say("hecho"), script.Stop(),
	}}})
	w, id := f.questionSession(t)
	w.send(t, id, "M1", "escribe")
	expectReply(t, w, id, "hecho")

	calls := map[string]koewire.ChatItem{}
	check := func(from string, items []koewire.ChatItem) {
		t.Helper()
		n := 0
		for _, it := range items {
			if it.Tool == nil {
				continue
			}
			n++
			path, _ := it.Tool.Input["file_path"].(string)
			content, _ := it.Tool.Input["content"].(string)
			cut := it.Tool.InputTruncated != nil && *it.Tool.InputTruncated
			if path == "" && cut || path != "" && (!cut || len(content) > 5<<10 || !strings.HasSuffix(content, "…")) {
				t.Fatalf("%s: input of %s %q, %d bytes, truncated %v", from, it.Tool.Name, path, len(content), cut)
			}
			calls[path] = it
		}
		if n != 3 {
			t.Fatalf("%s: %d calls, want 3", from, n)
		}
	}
	var seen []koewire.ChatItem
	for _, it := range w.items {
		seen = append(seen, it)
	}
	check("chat.upsert", seen)
	page, err := koewire.RPCChatHistory.ParseResult(w.mustCall(t, koewire.MethodChatHistory, &koewire.ChatHistoryParams{SessionID: id}))
	if err != nil {
		t.Fatal(err)
	}
	check("chat.history", page.Items)

	whole := func(path string) (string, bool) {
		t.Helper()
		res, err := koewire.RPCChatItem.ParseResult(w.mustCall(t, koewire.MethodChatItem, &koewire.ChatItemParams{SessionID: id, ItemID: calls[path].ID}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Item.Tool.Input["content"].(string), res.Item.Tool.InputTruncated != nil
	}
	if got, cut := whole("/tmp/a"); got != file || cut {
		t.Errorf("chat.item: %d bytes, truncated %v, want the %d of the file", len(got), cut, len(file))
	}
	if got, cut := whole("/tmp/b"); len(got) < server.KoeWireMaxFrameBytes/4 || !cut {
		t.Errorf("chat.item of an input larger than a frame: %d bytes, truncated %v", len(got), cut)
	}
	res := w.call(t, koewire.MethodChatItem, &koewire.ChatItemParams{SessionID: id, ItemID: "none"})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Errorf("chat.item of no item: %+v", res)
	}
}

// No event passes max_frame_bytes, in either encoding: a chat text is cut to
// fit, and any other event is dropped without a hole in seq.
func TestEventsKeepToTheFrameLimit(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	bin := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	text := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	for _, c := range []*testclient.KoeWire{bin, text} {
		c.Call(koewire.MethodChatWatch, &koewire.ChatWatchParams{All: ptr(true)})
	}
	last := f.srv.CurrentKoeWireSeq()
	topic := session.Topic{Kind: session.TopicEngine}
	long := &koewire.ProjectUpsert{Project: koewire.Project{ID: "p", Name: strings.Repeat("n", server.KoeWireMaxFrameBytes)}}
	if err := f.srv.Publish(topic, long); err == nil {
		t.Error("an event larger than a frame was published")
	}
	// Each newline is two bytes in JSON and one in MessagePack.
	it := koewire.ChatItem{ID: "a", SessionID: "s", Rev: 1, Ts: 1, Kind: koewire.ChatItemKindAssistant,
		Assistant: &koewire.ChatAssistant{Text: strings.Repeat("\n", server.KoeWireMaxFrameBytes*3/4)}}
	if err := f.srv.Publish(session.Topic{Kind: session.TopicChat, SessionID: "s"}, &koewire.ChatUpsert{Item: it}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*testclient.KoeWire{bin, text} {
		up, fr := testclient.ExpectKoeWire(t, c, func(m *koewire.ChatUpsert) bool { return m.Item.ID == "a" })
		if fr.Seq == nil || *fr.Seq != last+1 || !strings.HasSuffix(up.Item.Assistant.Text, "…") {
			t.Errorf("seq %v after %d, %d bytes of text", fr.Seq, last, len(up.Item.Assistant.Text))
		}
	}
}
