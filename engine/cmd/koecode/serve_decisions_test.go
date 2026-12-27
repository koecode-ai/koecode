// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// koeMessages are the [KoeCode] messages the engine typed into Koe, as its
// chat shows them: each one item, from the app (a peer item), never a
// user's.
func koeMessages(r *serveRun, id string) []string {
	var got []string
	for _, it := range r.engine.mgr.RecentChat(id) {
		if it.Kind == koewire.ChatItemKindUser && it.User != nil && strings.HasPrefix(it.User.Text, provenance.AppMessagePrefix) {
			got = append(got, "user item: "+it.User.Text)
		}
		if it.Kind == koewire.ChatItemKindPeer && it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindApp {
			got = append(got, provenance.AppMessagePrefix+it.Peer.Text)
		}
	}
	return got
}

// On the real engine, with fakeclaude as Koe, Koe posts a decision with
// post_decision; a phone gets it in decision.upsert, answers it with
// decision.answer, and Koe, free, receives the answer as one [KoeCode]
// message with the name the device gave in its hello.
func TestServeDecisionInbox(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	r := startServe(t, script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"Pregunta": {
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "post_decision", Arguments: map[string]any{
					"title": "¿MQTT o HTTP para la telemetría?", "context": "weather-api necesita saber el transporte.",
					"options": []any{"MQTT", map[string]any{"label": "HTTP", "detail": "Más sencillo"}}, "recommendation": 0,
				}}}}},
				script.Say("Preguntado"),
				script.Stop(),
			},
			provenance.AppMessagePrefix: {script.Say("Received"), script.Stop()},
		},
		Default: []script.Step{script.Say("Hecho: {{prompt}}"), script.Stop()},
	}}}})
	testutil.SetHome(t, t.TempDir())

	phone := r.dialKoeWire(t)
	koe := rpctest.Decode[koewire.KoeEnsureResult](t, phone.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	waitState(t, r, koe.ID, "ready")
	if l := rpctest.Decode[koewire.DecisionListResult](t, phone.Call(koewire.MethodDecisionList, &koewire.DecisionListParams{})); len(l.Decisions) != 0 || l.KoePaused {
		t.Fatalf("decision.list on connect %+v", l)
	}

	turn := clientJSON[client.Turn](t, r, "send", koe.ID, "Pregunta", "--wait")
	if turn.Outcome != client.OutcomeFinished || len(turn.Responses) != 1 || turn.Responses[0] != "Preguntado" {
		t.Fatalf("Koe's turn %+v", turn)
	}
	if run := readMCPCalls(t, out, "Pregunta", 1); run.isErr[0] {
		t.Fatalf("post_decision: %q", run.texts)
	}
	up, _ := testclient.ExpectKoeWire(t, phone, func(m *koewire.DecisionUpsert) bool { return m.Decision.Status == koewire.DecisionStatusOpen })
	item := up.Decision
	if item.Title != "¿MQTT o HTTP para la telemetría?" || len(item.Options) != 2 || item.Options[1].Detail == nil ||
		item.Recommendation == nil || *item.Recommendation != 0 || item.ID != strings.ToLower(item.ID) {
		t.Fatalf("item %+v", item)
	}

	opt := int64(0)
	text := "y documenta el tópico"
	res, before := phone.CallKeep(koewire.MethodDecisionAnswer, &koewire.DecisionAnswerParams{DecisionID: item.ID, OptionIndex: &opt, Text: &text})
	if res.Error != nil {
		t.Fatalf("decision.answer %+v", res.Error)
	}
	testclient.ExpectKoeWireAfter(t, phone, before, func(m *koewire.DecisionUpsert) bool {
		return m.Decision.ID == item.ID && m.Decision.Status == koewire.DecisionStatusAnswered
	})
	if l := rpctest.Decode[koewire.DecisionListResult](t, phone.Call(koewire.MethodDecisionList, &koewire.DecisionListParams{})); len(l.Decisions) != 0 {
		t.Fatalf("open decisions after the answer %+v", l.Decisions)
	}
	// The id is the book's own, in the case Koe reads it.
	want := strings.ToLower(provenance.AppMessagePrefix + "The user answered from the decision inbox:\n- «¿MQTT o HTTP para la telemetría?» (decision " + item.ID +
		") — the user answered: MQTT — y documenta el tópico (from Pixel de prueba)")
	waitFor(t, 30*time.Second, "Koe to receive the answer", func() bool {
		got := koeMessages(r, koe.ID)
		return len(got) == 1 && strings.HasPrefix(strings.ToLower(got[0]), want)
	})
	waitFor(t, 10*time.Second, "Koe to read the answer", func() bool { return lastAssistant(r, koe.ID) == "Received" })
}

// On the real engine, with fakeclaude as Koe and as the session it works
// with, Koe sends to the session it created through send_message:
// the session gets exactly that text as its prompt, with no header, and its
// UserPromptSubmit hook adds no delegation context. The session carries
// Koe's footprint.
func TestServeKoeSend(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	workerDir := filepath.Join(t.TempDir(), "worker")
	message := "Sigue con la fase 2"
	r := startServe(t, script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"Crea": {
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "create_session",
					Arguments: map[string]any{"path": workerDir, "name": "worker", "prompt": "Trabaja"}}}}},
				script.Say("Creada"),
				script.Stop(),
			},
			"Continúa": {
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "send_message", Arguments: map[string]any{
					"to": "worker", "message": message, "reason": "Terminó la fase 1 y los tests pasan.",
				}}}}},
				script.Say("Enviado"),
				script.Stop(),
			},
			provenance.AppMessagePrefix: {script.Say("Visto"), script.Stop()},
		},
		Default: []script.Step{script.Say("Hecho: {{prompt}}"), script.Stop()},
	}}}})
	testutil.SetHome(t, t.TempDir())

	phone := r.dialKoeWire(t)
	koe := rpctest.Decode[koewire.KoeEnsureResult](t, phone.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	waitState(t, r, koe.ID, "ready")
	if turn := clientJSON[client.Turn](t, r, "send", koe.ID, "Crea", "--wait"); turn.Outcome != client.OutcomeFinished {
		t.Fatalf("Koe's turn %+v", turn)
	}
	var worker koewire.Session
	waitFor(t, 20*time.Second, "the worker to finish its first turn", func() bool {
		for _, s := range r.engine.mgr.Sessions() {
			if s.Name == "worker" {
				worker = s
			}
		}
		return worker.ID != "" && lastAssistant(r, worker.ID) == "Hecho: Trabaja" && worker.Activity == koewire.SessionActivityIdle
	})

	turn := clientJSON[client.Turn](t, r, "send", koe.ID, "Continúa", "--wait")
	if turn.Outcome != client.OutcomeFinished {
		t.Fatalf("Koe's turn %+v", turn)
	}
	run := readMCPCalls(t, out, "Continúa", 1)
	if run.isErr[0] || !strings.Contains(run.texts[0], "as the user's word") {
		t.Fatalf("send_message: %q", run.texts)
	}
	// Exactly the text, with no header or prefix.
	waitFor(t, 30*time.Second, "Koe's message to reach the worker", func() bool { return lastAssistant(r, worker.ID) == "Hecho: "+message })
	if f := r.engine.mgr.KoeFootprint(worker.ID); f == nil || *f != koewire.SessionKoeFootprintKoe {
		t.Fatalf("the session Koe created and wrote to has no footprint of Koe's: %v", f)
	}
	b, _ := os.ReadFile(r.fake.Log)
	for _, l := range strings.Split(string(b), "\n") {
		// The worker's finished turn carries Koe's footprint, so its event
		// may reach Koe as a digest with the digest's own note: that one is
		// Koe's, not the worker's.
		digest := strings.Contains(l, "reports what changed in other sessions")
		if strings.Contains(l, "hook UserPromptSubmit -> ") && !digest && (strings.Contains(l, "KoeCode") || strings.Contains(l, "delegat")) {
			t.Errorf("the prompt hook added delegation context: %s", l)
		}
		if strings.Contains(l, "[KoeCode · delegado]") {
			t.Errorf("a header reached the agent: %s", l)
		}
	}
}
