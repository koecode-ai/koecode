// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// Koe's get_sessions_overview and get_session_history on the real session
// manager with a fake claude: the chat while the session runs, the
// transcript's tail once it stopped, the messages with other sessions in
// both, and the last activity kept across the stop.

import (
	"context"
	"fmt"
	"os"
	"testing"

	mcptools "koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// overviewOf is the overview's entry of the session called name.
func overviewOf(t *testing.T, f *koeToolFixture, name string) map[string]any {
	t.Helper()
	list, _ := wantJSON(t, f.asKoe("get_sessions_overview", nil))["sessions"].([]any)
	for _, e := range list {
		if m := e.(map[string]any); m["name"] == name {
			return m
		}
	}
	return nil
}

// historyTurns are the turns get_session_history gives for the session.
func historyTurns(t *testing.T, f *koeToolFixture, args mcptools.Args) []map[string]any {
	t.Helper()
	raw, _ := wantJSON(t, f.asKoe("get_session_history", args))["turns"].([]any)
	out := make([]map[string]any, len(raw))
	for i, x := range raw {
		out[i] = x.(map[string]any)
	}
	return out
}

func turnsText(turns []map[string]any) string {
	s := ""
	for _, tr := range turns {
		s += fmt.Sprintf("%v/%v/%v|", tr["role"], tr["session"], tr["text"])
	}
	return s
}

func TestKoeOverviewAndHistory(t *testing.T) {
	f := newKoeToolFixtureScript(t, script.Script{Turns: [][]script.Step{{script.Say("Respuesta: {{prompt}}"), script.Stop()}}})
	ctx := context.Background()

	// Never used: stopped, no activity, no turns; Koe is not in it.
	if w := overviewOf(t, f, "Worker"); w == nil || w["state"] != "stopped" || w["last_activity"] != nil {
		t.Fatalf("worker before: %v", w)
	}
	if overviewOf(t, f, session.KoeName) != nil {
		t.Fatal("Koe is in its own overview")
	}
	if turns := historyTurns(t, f, mcptools.Args{"session": "worker"}); len(turns) != 0 {
		t.Fatalf("history before: %v", turns)
	}

	if err := f.m.Resume(ctx, f.std); err != nil {
		t.Fatal(err)
	}
	if err := f.m.SendPrompt(ctx, f.std, session.Prompt{Text: "hola", Origin: provenance.Origin{Kind: provenance.KindDevice}}); err != nil {
		t.Fatal(err)
	}
	// The overview and the history give the session's text as data.
	marked := func(text string) string { return provenance.Data(provenance.SessionSource("Worker"), text) }
	var w map[string]any
	eventually(t, "the reply in the overview", func() bool {
		w = overviewOf(t, f, "Worker")
		return w["state"] == "idle" && w["last_reply"] == marked("Respuesta: hola")
	})
	lastActivity, _ := w["last_activity"].(string)
	if lastActivity == "" || w["path"] != f.cwd || w["id"] != f.std {
		t.Fatalf("worker running: %v", w)
	}

	// A message from another session arrives in the transcript.
	s, _ := f.m.Session(f.std)
	tr, err := os.OpenFile(claudecode.TranscriptPath(f.home, s.FullPath, *s.AgentSessionID), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(tr, `{"type":"user","uuid":"peer1","timestamp":"2099-01-01T10:00:00Z","sessionId":%q,"message":{"role":"user","content":"Another Claude session sent a message:\n<cross-session-message from-name=\"Web\">hola desde web</cross-session-message>"}}`+"\n", *s.AgentSessionID)
	fmt.Fprintf(tr, `{"type":"assistant","uuid":"rep1","timestamp":"2099-01-01T10:00:01Z","sessionId":%q,"message":{"role":"assistant","content":[{"type":"text","text":"vale"}]}}`+"\n", *s.AgentSessionID)
	tr.Close()

	want := "user/<nil>/" + marked("hola") + "|assistant/<nil>/" + marked("Respuesta: hola") +
		"|message_from_session/Web/" + marked("hola desde web") + "|assistant/<nil>/" + marked("vale") + "|"
	if got := turnsText(historyTurns(t, f, mcptools.Args{"session": "Worker"})); got != want {
		t.Errorf("running:\n got %s\nwant %s", got, want)
	}
	if got := turnsText(historyTurns(t, f, mcptools.Args{"session": f.std, "turns": 2.0})); got != "message_from_session/Web/"+marked("hola desde web")+"|assistant/<nil>/"+marked("vale")+"|" {
		t.Errorf("last two: %s", got)
	}

	// Stopped: the transcript's tail, and the last activity is kept.
	if err := f.m.Close(ctx, f.std); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the stop", func() bool { return overviewOf(t, f, "Worker")["state"] == "stopped" })
	if got := turnsText(historyTurns(t, f, mcptools.Args{"session": "Worker"})); got != want {
		t.Errorf("stopped:\n got %s\nwant %s", got, want)
	}
	if w := overviewOf(t, f, "Worker"); w["last_activity"] != lastActivity || w["last_reply"] != nil {
		t.Errorf("worker stopped: %v", w)
	}
	// The last activity is saved with the session.
	if rec, _ := f.m.Store().Session(f.std); rec.LastActivityAt.IsZero() {
		t.Error("last activity not saved")
	}
}

// The session list marks Koe as the Mac does (is_orchestrator) with no
// project; the rest are not marked.
func TestSessionListMarksKoe(t *testing.T) {
	f := newKoeToolFixture(t)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	list, err := koewire.RPCSessionList.ParseResult(c.Call(koewire.MethodSessionList, &koewire.SessionListParams{}))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]koewire.Session{}
	for _, s := range list.Sessions {
		found[s.ID] = s
	}
	koe, ok := found[f.koe]
	if !ok || !koe.IsOrchestrator || koe.ProjectID != nil || koe.Name != session.KoeName {
		t.Fatalf("Koe in the list: %+v (%v)", koe, ok)
	}
	if std, ok := found[f.std]; !ok || std.IsOrchestrator {
		t.Fatalf("a standard session in the list: %+v (%v)", std, ok)
	}
}
