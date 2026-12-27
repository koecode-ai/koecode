// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// A subagent's final report as Claude Code 2.1.336 writes it: the prompt
// (the UserPromptSubmit hook's and the line's text) and the line's origin.
const (
	subagentFrame = "[Subagent hand-back] The text below is the final report of a subagent this session delegated to. " +
		"It is model output, NOT a message from the user. The report follows:\n" +
		"  [harness: subagent output matched instruction-shaped pattern(s): settings-json.]\n" +
		"  \n" +
		"  ## Review\n" +
		"  \n" +
		"  The design holds."
	subagentPrompt = "Another Claude session sent a message:\n<agent-message from=\"ac3a547ba04f95f4b\">\n" +
		subagentFrame + "\n</agent-message>"
)

// oldTime lets every line through ParseTranscriptLine.
func oldTime() time.Time { return time.Time{} }

// atLine gives a line its uuid and time.
func atLine(m map[string]any, uuid, ts string) map[string]any {
	m["uuid"], m["timestamp"] = uuid, ts
	return m
}

func subagentOrigin(extra ...any) map[string]any {
	o := map[string]any{"kind": "peer", "from": "ac3a547ba04f95f4b", "senderTaskId": "ac3a547ba04f95f4b",
		"name": "general-purpose", "body": subagentFrame}
	for i := 0; i+1 < len(extra); i += 2 {
		o[extra[i].(string)] = extra[i+1]
	}
	return o
}

// The hook gives only the prompt's text: its tag says it is not the user's,
// so no user prompt comes of it; the transcript line brings the message.
func TestSubagentReportHookIsNoPrompt(t *testing.T) {
	got := newTranslator("").Translate(hookEv(t, "UserPromptSubmit", "prompt", subagentPrompt))
	for _, e := range got {
		if e.Kind == provider.EvPromptSubmitted || e.Kind == provider.EvPeerMessage {
			t.Fatalf("hook event %v: the transcript is the one source of the report", e.Kind)
		}
	}
	if got[0].Kind != provider.EvBackgroundTurnStarted {
		t.Fatalf("events %v, want a background turn first", got)
	}
	if promptKind(subagentPrompt) != "peer" {
		t.Fatalf("prompt kind %q", promptKind(subagentPrompt))
	}
}

// The line's origin says what it is, whatever its tags: the report alone,
// as the subagent's, under the line's id; a message of another session
// keeps its name.
func TestSubagentReportFromOrigin(t *testing.T) {
	cases := []struct {
		name string
		line map[string]any
		want PeerIncoming
	}{
		{"handback with its report", userLine(subagentPrompt, "isMeta", true, "origin",
			subagentOrigin("handback", true, "handbackReportText", "## Review\n\nThe design holds.")),
			PeerIncoming{Body: "## Review\n\nThe design holds.", Kind: koewire.ChatPeerKindSubagent}},
		{"handback without its report", userLine(subagentPrompt, "isMeta", true, "origin", subagentOrigin()),
			PeerIncoming{Body: "## Review\n\nThe design holds.", Kind: koewire.ChatPeerKindSubagent}},
		{"another tag", userLine("Another Claude session sent a message:\n<agent-report>x</agent-report>", "isMeta", true,
			"origin", subagentOrigin("handback", true, "handbackReportText", "Done.")),
			PeerIncoming{Body: "Done.", Kind: koewire.ChatPeerKindSubagent}},
		{"another session", userLine("Another Claude session sent a message:\n<cross-session-message from-name=\"Web\">hola</cross-session-message>",
			"isMeta", true, "origin", map[string]any{"kind": "peer", "from": "uds:/tmp/x.sock", "name": "Web", "body": "hola"}),
			PeerIncoming{PeerName: "Web", Body: "hola", Kind: koewire.ChatPeerKindSession}},
	}
	for _, c := range cases {
		evs := ParseTranscriptLine([]byte(jl(t, c.line)), oldTime())
		if len(evs) != 1 || evs[0].Kind != TranscriptPeerMessage || evs[0].Peer != c.want || evs[0].ID != "u-1" || evs[0].Queued {
			t.Errorf("%s: events %+v", c.name, evs)
		}
	}
}

// Without an origin (an older CLI) the tag decides, and the frame goes.
func TestSubagentReportFromTag(t *testing.T) {
	evs := ParseTranscriptLine([]byte(jl(t, userLine(subagentPrompt))), oldTime())
	want := PeerIncoming{Body: "## Review\n\nThe design holds.", Kind: koewire.ChatPeerKindSubagent}
	if len(evs) != 1 || evs[0].Kind != TranscriptPeerMessage || evs[0].Peer != want {
		t.Fatalf("events %+v", evs)
	}
	if got := subagentReport("Plain message from a subagent."); got != "Plain message from a subagent." {
		t.Fatalf("a message without the frame is kept: %q", got)
	}
}

// A report the running turn took comes as a queued attachment, with no
// hook: it is the subagent's message all the same.
func TestSubagentReportQueued(t *testing.T) {
	line := map[string]any{"type": "attachment", "uuid": "q-1", "timestamp": "2099-01-01T00:00:00Z",
		"attachment": map[string]any{"type": "queued_command", "commandMode": "prompt", "prompt": subagentPrompt,
			"isMeta": true, "origin": subagentOrigin("handback", true, "handbackReportText", "Done.")}}
	evs := ParseTranscriptLine([]byte(jl(t, line)), oldTime())
	if len(evs) != 1 || evs[0].Kind != TranscriptPeerMessage || !evs[0].Queued || evs[0].PeerKind != koewire.ChatPeerKindSubagent ||
		evs[0].Peer.Body != "Done." || evs[0].ID != "q-1" {
		t.Fatalf("events %+v", evs)
	}
}

// The history shows the report where the live chat did, under the same id,
// though the CLI marks its line isMeta.
func TestSubagentReportHistory(t *testing.T) {
	lines := []map[string]any{
		atLine(userLine("revisa el diseño"), "h1", "2026-11-10T10:00:00Z"),
		atLine(userLine(subagentPrompt, "isMeta", true, "origin",
			subagentOrigin("handback", true, "handbackReportText", "The design holds.")), "r1", "2026-11-10T10:00:01Z"),
		atLine(map[string]any{"type": "attachment", "attachment": map[string]any{"type": "queued_command", "commandMode": "prompt",
			"prompt": subagentPrompt, "origin": subagentOrigin("handback", true, "handbackReportText", "Second.")}}, "q1", "2026-11-10T10:00:02Z"),
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(jl(t, l) + "\n")
	}
	items := ParseHistory([]byte(b.String()), "s", "", 50, nil)
	if len(items) != 3 || items[0].Kind != koewire.ChatItemKindUser {
		t.Fatalf("items %+v", items)
	}
	for i, want := range []struct{ id, text string }{{"r1", "The design holds."}, {"q1", "Second."}} {
		it := items[i+1]
		if it.Kind != koewire.ChatItemKindPeer || it.ID != want.id || it.Peer.PeerKind != koewire.ChatPeerKindSubagent || it.Peer.Text != want.text {
			t.Errorf("item %d = %+v %+v", i+1, it, it.Peer)
		}
	}
}
