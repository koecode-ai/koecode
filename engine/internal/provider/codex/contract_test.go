// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
)

// TestContract: Codex's sessions keep provider.Session's contract
// (providertest.CheckContract). Two approvals are open at once, about two
// recorded-shape command calls; each is answered by its id, the newer
// first.
func TestContract(t *testing.T) {
	providertest.CheckContract(t, providertest.Contract{
		Idle: func(t *testing.T) provider.Session { return newRig(t, "").mustOpen("s1", provider.SessionConfig{}) },
		Asking: func(t *testing.T) (provider.Session, string, string) {
			rec := writeRecording(t,
				`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
				`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
				`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
				`{"kind":"server","message":{"method":"item/started","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"commandExecution","id":"c1","command":"ls","cwd":"{{dir}}","status":"inProgress","commandActions":[]}}}}`,
				`{"kind":"server","message":{"method":"item/started","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"commandExecution","id":"c2","command":"pwd","cwd":"{{dir}}","status":"inProgress","commandActions":[]}}}}`,
				`{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":5,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"c1","startedAtMs":1,"command":"ls","cwd":"{{dir}}"}}}`,
				`{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":6,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"c2","startedAtMs":2,"command":"pwd","cwd":"{{dir}}"}}}`,
				`{"kind":"client","message":{"id":6,"result":{"decision":"accept"}}}`,
				`{"kind":"client","message":{"id":5,"result":{"decision":"accept"}}}`,
			)
			s := newRig(t, rec).mustOpen("s1", provider.SessionConfig{})
			providertest.NextEvent(t, s)
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
				t.Fatal(err)
			}
			var ids []string
			for range 2 {
				asked := until(t, s, provider.EvPermissionRequested)
				ids = append(ids, asked[len(asked)-1].ToolUseID)
			}
			return s, ids[0], ids[1]
		},
	})
}

// TestTurnEnd: a Codex turn ends as every provider's does
// (providertest.CheckTurnEnd), through the one end of a turn: its answer
// left open, its tools left open failed in the order they started, its
// subagent left running, then processing_finished; the late completion of a
// tool it closed reports nothing.
func TestTurnEnd(t *testing.T) {
	cmd := func(method, id, status string) string {
		return `{"kind":"server","message":{"method":"` + method + `","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"commandExecution","id":"` + id + `","command":"ls","cwd":"/","processId":null,"source":"agent","status":"` + status + `","commandActions":[],"aggregatedOutput":null,"exitCode":null,"durationMs":null}}}}`
	}
	lines := append(append([]string(nil), turnLines...),
		`{"kind":"server","message":{"method":"item/started","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"agentMessage","id":"a1","text":"","phase":"commentary"}}}}`,
		`{"kind":"server","message":{"method":"item/agentMessage/delta","params":{"threadId":"{{thread}}","turnId":"t1","itemId":"a1","delta":"`+providertest.TurnEndReply+`"}}}`,
		cmd("item/started", "c5", "inProgress"),
		cmd("item/completed", "c5", "completed"),
		cmd("item/started", "c9", "inProgress"),
		cmd("item/started", "c1", "inProgress"),
		`{"kind":"server","message":{"method":"item/started","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"collabAgentToolCall","id":"s1","tool":"spawnAgent","status":"inProgress","senderThreadId":"{{thread}}","receiverThreadIds":["kid"],"agentsStates":{}}}}}`,
		`{"kind":"server","message":{"method":"turn/completed","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"completed","error":null}}}}`,
		cmd("item/completed", "c9", "completed"),
		`{"kind":"server","message":{"method":"thread/tokenUsage/updated","params":{"threadId":"{{thread}}","turnId":"t1","tokenUsage":{"total":{"totalTokens":20,"inputTokens":12,"cachedInputTokens":0,"cacheWriteInputTokens":0,"outputTokens":8,"reasoningOutputTokens":0},"last":{"totalTokens":20,"inputTokens":12,"cachedInputTokens":0,"cacheWriteInputTokens":0,"outputTokens":8,"reasoningOutputTokens":0},"modelContextWindow":258400}}}}`,
	)
	providertest.CheckTurnEnd(t, providertest.TurnEnd{
		Open: func(t *testing.T) provider.Session {
			s := newRig(t, writeRecording(t, lines...)).mustOpen("s1", provider.SessionConfig{})
			providertest.NextEvent(t, s)
			return s
		},
		Subagents: true,
		After:     provider.EvUsage,
	})
}

// TestReplies: Codex's replies reach the session once and whole
// (providertest.CheckReplies). The scripts are real recordings: text's
// answer streamed again in providertest.MinChunks deltas, and interrupt
// (its long answer cut by turn/interrupt).
func TestReplies(t *testing.T) {
	const cutItem = "msg_1"
	var cutText string
	providertest.CheckReplies(t, providertest.Replies{
		Open: func(t *testing.T, sc providertest.Script) provider.Session {
			var (
				b   []byte
				err error
			)
			switch sc {
			case providertest.ScriptChunked:
				b, err = recordings.Retext("text", sm.TextReply(), providertest.Chunks(providertest.ChunkedReply, providertest.MinChunks))
			case providertest.ScriptCut:
				if b, err = recordings.File("interrupt"); err == nil {
					cutText = recordedDeltas(t, b, cutItem)
				}
			default:
				t.Skip("no recording of Codex writing, using a tool and writing again; TestEventsRepliesAroundATool keeps the order")
			}
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), string(sc)+recordings.Ext)
			if err := os.WriteFile(path, b, 0o600); err != nil {
				t.Fatal(err)
			}
			s := newRig(t, path).mustOpen("s1", provider.SessionConfig{})
			providertest.NextEvent(t, s)
			return s
		},
		Sent: func(t *testing.T, ps provider.Session) string {
			s := ps.(*session)
			testutil.Eventually(t, "the cut answer's deltas", 5*time.Second, func() bool {
				s.mapper.mu.Lock()
				defer s.mapper.mu.Unlock()
				return s.mapper.turn.Replies.Text(cutItem) == cutText
			})
			return cutText
		},
		CutDelivers: true,
	})
}

// recordedDeltas is the text the deltas of item hold in recording b.
func recordedDeltas(t *testing.T, b []byte, item string) string {
	t.Helper()
	rec, err := recordings.Parse(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, m := range rec.Notifications("item/agentMessage/delta") {
		var d struct{ ItemID, Delta string }
		if json.Unmarshal(m.Params, &d) == nil && d.ItemID == item {
			text.WriteString(d.Delta)
		}
	}
	if text.Len() == 0 {
		t.Fatalf("no delta of %s", item)
	}
	return text.String()
}
