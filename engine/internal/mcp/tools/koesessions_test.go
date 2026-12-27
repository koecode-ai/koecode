// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/datamarktest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// get_sessions_overview and get_session_history on a session manager.

// stubChats is Chats with fixed chats.
type stubChats struct {
	history  map[string][]koewire.ChatItem // ChatHistory, by session
	recent   map[string][]koewire.ChatItem // RecentChat, by session
	activity map[string]time.Time
	err      error
	asked    []string
}

func (s *stubChats) ChatHistory(_ context.Context, id, before, after string, limit int) (session.ChatPage, error) {
	s.asked = append(s.asked, id)
	if s.err != nil {
		return session.ChatPage{}, s.err
	}
	items := s.history[id]
	return session.ChatPage{Items: items[max(0, len(items)-limit):]}, nil
}

func (s *stubChats) RecentChat(id string) []koewire.ChatItem { return s.recent[id] }

func (s *stubChats) LastActivities() map[string]time.Time { return s.activity }

const sessKoe = "0b000000-0000-4000-8000-0000000000ee"

func ptr[T any](v T) *T { return &v }

func userItem(text string) koewire.ChatItem {
	return koewire.ChatItem{Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: text}}
}

func assistantItem(text string) koewire.ChatItem {
	return koewire.ChatItem{Kind: koewire.ChatItemKindAssistant, Assistant: &koewire.ChatAssistant{Text: text}}
}

func peerItem(text, from string, outgoing bool) koewire.ChatItem {
	p := &koewire.ChatPeer{Text: text, Outgoing: outgoing, PeerKind: koewire.ChatPeerKindSession}
	if from != "" {
		p.SessionName = &from
	}
	return koewire.ChatItem{Kind: koewire.ChatItemKindPeer, Peer: p}
}

func newKoeSessionTools(t *testing.T) (*Tools, *liveSessions, *stubChats) {
	t.Helper()
	tl, live, _ := newSessionTools(t)
	live.sessions = append(live.sessions, koewire.Session{ID: sessKoe, Name: "Koe", Kind: koewire.SessionKindAgent, IsOrchestrator: true,
		Role: ptr(koewire.SessionRoleOrchestrator), FullPath: "/home/u/KoeCode/Koe", Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityWorking})
	chats := &stubChats{history: map[string][]koewire.ChatItem{}, recent: map[string][]koewire.ChatItem{}, activity: map[string]time.Time{}}
	tl.deps.Chats = chats
	return tl, live, chats
}

func asKoe(tl *Tools, tool string, args Args) *koewire.McpCallResult {
	return tl.Run(Call{Ctx: context.Background(), Role: catalog.RoleOrchestrator, Session: sessKoe}, tool, args)
}

func decodeJSON(t *testing.T, r *koewire.McpCallResult) map[string]any {
	t.Helper()
	if isError(r) {
		t.Fatalf("failed: %s", text(r))
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text(r)), &m); err != nil {
		t.Fatalf("not JSON: %q", text(r))
	}
	return m
}

func TestSessionsOverview(t *testing.T) {
	tl, live, chats := newKoeSessionTools(t)
	long := strings.Repeat("é", 500)
	live.update(sessPerm, func(s *koewire.Session) { s.PendingPermission.Message = texts.PermissionMessage(long) })
	live.update(sessBusy, func(s *koewire.Session) {
		s.CurrentTool = ptr("Bash")
		s.ActiveSubagentIDs = []string{"a1", "a2"}
	})
	question := koewire.Session{ID: "0b000000-0000-4000-8000-0000000000a1", Name: "asks", Kind: koewire.SessionKindAgent, Status: koewire.SessionStatusRunning,
		Activity: koewire.SessionActivityWaitingPermission, CurrentTool: ptr("AskUserQuestion"),
		PendingPermission: &koewire.PendingPermission{Tool: "AskUserQuestion", RequestID: "q-asks", Route: new(koewire.QuestionRouteKoe),
			Question: &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Which fixture?",
				Options: []koewire.QuestionOption{{Label: "staging"}, {Label: "production"}}}}}}}
	trust := koewire.Session{ID: "0b000000-0000-4000-8000-0000000000a2", Name: "trust", Kind: koewire.SessionKindAgent, Status: koewire.SessionStatusRunning,
		Activity: koewire.SessionActivityWaitingFolderTrust}
	starting := koewire.Session{ID: "0b000000-0000-4000-8000-0000000000a3", Name: "boot", Kind: koewire.SessionKindAgent, Status: koewire.SessionStatusStarting}
	compacting := koewire.Session{ID: "0b000000-0000-4000-8000-0000000000a4", Name: "squeeze", Kind: koewire.SessionKindAgent, Status: koewire.SessionStatusRunning,
		Activity: koewire.SessionActivityCompacting, CurrentTool: ptr("Read")}
	live.sessions = append(live.sessions, question, trust, starting, compacting)

	chats.recent[sessBusy] = []koewire.ChatItem{
		assistantItem("first"),
		{Kind: koewire.ChatItemKindSubagent, Subagent: &koewire.ChatSubagent{SubagentType: "Explore", Description: ptr("Find the bug"), CurrentTool: ptr("Grep"), ToolCount: 3, Running: true}},
		{Kind: koewire.ChatItemKindSubagent, Subagent: &koewire.ChatSubagent{SubagentType: "Plan", ToolCount: 9}},
		assistantItem(strings.Repeat("ñ", 450)),
		userItem("after the reply"),
	}
	chats.recent[sessStopped] = []koewire.ChatItem{assistantItem("said before stopping")}
	at := time.Date(2026, 11, 11, 9, 30, 0, 0, time.UTC)
	chats.activity[sessBusy] = at
	chats.activity[sessStopped] = at

	res := decodeJSON(t, asKoe(tl, "get_sessions_overview", nil))
	list, _ := res["sessions"].([]any)
	byName := map[string]map[string]any{}
	for _, e := range list {
		m := e.(map[string]any)
		byName[m["name"].(string)] = m
	}
	if _, ok := byName["Koe"]; ok || len(list) != 10 {
		t.Fatalf("overview lists %d sessions (Koe never): %v", len(list), byName)
	}
	states := map[string]string{
		"caller": "idle", "App": "stopped", "perm": "waiting_for_user", "replied": "idle", "stopped": "stopped",
		"busy": "working", "asks": "waiting_for_user", "trust": "waiting_for_user", "boot": "starting", "squeeze": "compacting",
	}
	for name, want := range states {
		if got := byName[name]["state"]; got != want {
			t.Errorf("%s: state %v, want %s", name, got, want)
		}
	}

	perm := byName["perm"]
	pending, _ := perm["pending_permission"].(map[string]any)
	if pending["tool"] != "Bash" || pending["message"] != sessionText("perm", strings.Repeat("é", 300)) || perm["project"] != "App" || perm["is_main"] != nil {
		t.Errorf("perm: %v", perm)
	}
	if byName["App"]["is_main"] != true || byName["App"]["path"] == "" || byName["App"]["id"] != sessMain {
		t.Errorf("main session: %v", byName["App"])
	}
	if q := byName["asks"]; q["waiting_for_answer"] != true || q["pending_permission"] != nil || q["current_tool"] != nil {
		t.Errorf("question: %v", q)
	}
	// The question Koe's tools name, its route and what it asks, inside the
	// session's data mark.
	if q := byName["asks"]; q["question_id"] != "q-asks" || q["route"] != "koe" ||
		q["questions"] != sessionText("asks", "1. Which fixture?\n   - staging\n   - production") {
		t.Errorf("question: %v", q)
	}
	if p := byName["perm"]; p["question_id"] != nil || p["route"] != nil || p["questions"] != nil {
		t.Errorf("a permission shows a question: %v", p)
	}
	// The folder's trust is a block with its reason, in waiting_for.
	if tr := byName["trust"]; len(tr) != 6 ||
		!reflect.DeepEqual(tr["waiting_for"], map[string]any{"kind": "blocked", "reason": "startup_dialog", "signal": "terminal"}) {
		t.Errorf("folder trust: %v", tr)
	}
	if c := byName["squeeze"]; c["current_tool"] != nil {
		t.Errorf("the current tool is only shown while working: %v", c)
	}
	if byName["replied"]["finished_unseen"] != true || byName["caller"]["finished_unseen"] != nil {
		t.Errorf("finished_unseen: %v %v", byName["replied"], byName["caller"])
	}

	busy := byName["busy"]
	subs, _ := busy["subagents"].([]any)
	if busy["current_tool"] != "Bash" || busy["active_subagents"] != 2.0 || len(subs) != 1 ||
		busy["last_reply"] != sessionText("busy", strings.Repeat("ñ", 400)) || busy["last_activity"] != "2026-11-11T09:30:00Z" {
		t.Fatalf("busy: %v", busy)
	}
	if sub := subs[0].(map[string]any); sub["type"] != "Explore" || sub["description"] != sessionText("busy", "Find the bug") || sub["current_tool"] != "Grep" || sub["tool_count"] != 3.0 {
		t.Errorf("subagent: %v", sub)
	}
	// A stopped session shows its last activity, never its live state.
	if st := byName["stopped"]; st["last_activity"] != "2026-11-11T09:30:00Z" || st["last_reply"] != nil || st["finished_unseen"] != nil {
		t.Errorf("stopped: %v", st)
	}
	if byName["caller"]["last_activity"] != nil {
		t.Errorf("a session never used has no last activity: %v", byName["caller"])
	}
}

func TestSessionHistory(t *testing.T) {
	tl, _, chats := newKoeSessionTools(t)
	tool := func(r *koewire.McpCallResult) []map[string]any {
		t.Helper()
		m := decodeJSON(t, r)
		raw, ok := m["turns"].([]any)
		if !ok {
			t.Fatalf("turns: %v", m)
		}
		out := make([]map[string]any, len(raw))
		for i, x := range raw {
			out[i] = x.(map[string]any)
		}
		return out
	}

	// The errors.
	for _, c := range []struct {
		args Args
		want string
	}{
		{Args{}, "Missing required parameter: session"},
		{Args{"session": ""}, "Missing required parameter: session"},
		{Args{"session": "bus"}, "get_session_history failed: session not found (use UUID or exact name from get_sessions_overview)"},
		{Args{"session": "0b000000-0000-4000-8000-0000000000ff"}, "get_session_history failed: session not found (use UUID or exact name from get_sessions_overview)"},
	} {
		if r := asKoe(tl, "get_session_history", c.args); !isError(r) || text(r) != c.want {
			t.Errorf("%v: %q", c.args, text(r))
		}
	}

	// Only prompts, replies and messages with other sessions; each text
	// truncated to 1500 characters.
	var items []koewire.ChatItem
	for i := range 30 {
		items = append(items, userItem("q"+string(rune('a'+i%26))), koewire.ChatItem{Kind: koewire.ChatItemKindTool, Tool: &koewire.ChatTool{Name: "Bash"}})
	}
	items = append(items,
		peerItem("from web", "Web", false),
		peerItem("to api", "API", true),
		peerItem("anonymous", "", false),
		koewire.ChatItem{Kind: koewire.ChatItemKindStatus, Status: &koewire.ChatStatus{}},
		assistantItem(strings.Repeat("x", 2000)),
	)
	chats.history[sessBusy] = items

	turns := tool(asKoe(tl, "get_session_history", Args{"session": "BUSY"}))
	if len(turns) != 10 {
		t.Fatalf("default: %d turns", len(turns))
	}
	tail := turns[6:]
	if tail[0]["role"] != "message_from_session" || tail[0]["session"] != "Web" || tail[0]["text"] != sessionText("busy", "from web") ||
		tail[1]["role"] != "message_to_session" || tail[1]["session"] != "API" ||
		tail[2]["role"] != "message_from_session" || tail[2]["session"] != "" ||
		tail[3]["role"] != "assistant" || tail[3]["text"] != sessionText("busy", strings.Repeat("x", 1500)) || tail[3]["session"] != nil {
		t.Errorf("tail: %v", tail)
	}
	if turns[0]["role"] != "user" || turns[0]["text"] == "" {
		t.Errorf("first: %v", turns[0])
	}
	m := decodeJSON(t, asKoe(tl, "get_session_history", Args{"session": sessBusy}))
	if m["session"] != "busy" {
		t.Errorf("session: %v", m["session"])
	}

	// turns: 1–40, default 10; what is not a whole number is absent.
	for _, c := range []struct {
		turns any
		want  int
	}{{1.0, 1}, {0.0, 1}, {-5.0, 1}, {3.0, 3}, {40.0, 34}, {100.0, 34}, {2.5, 10}, {"5", 10}} {
		if got := len(tool(asKoe(tl, "get_session_history", Args{"session": "busy", "turns": c.turns}))); got != c.want {
			t.Errorf("turns %v: %d, want %d", c.turns, got, c.want)
		}
	}
	chats.history[sessBusy] = append(items, items...)
	if got := len(tool(asKoe(tl, "get_session_history", Args{"session": "busy", "turns": 100.0}))); got != 40 {
		t.Errorf("turns over 40: %d", got)
	}

	// A session with nothing yet: an empty list, not null.
	if r := asKoe(tl, "get_session_history", Args{"session": "caller"}); !strings.Contains(text(r), `"turns": []`) {
		t.Errorf("empty: %s", text(r))
	}
	chats.err = errors.New("transcript unreadable")
	if r := asKoe(tl, "get_session_history", Args{"session": "caller"}); !isError(r) || text(r) != "get_session_history failed: transcript unreadable" {
		t.Errorf("error: %q", text(r))
	}
}

// Without the chats (an engine that does not wire them) the overview still
// answers and the history says why it cannot.
func TestKoeSessionToolsWithoutChats(t *testing.T) {
	tl, _, _ := newKoeSessionTools(t)
	tl.deps.Chats = nil
	if r := asKoe(tl, "get_sessions_overview", nil); isError(r) {
		t.Errorf("overview: %s", text(r))
	}
	if r := asKoe(tl, "get_session_history", Args{"session": "busy"}); !isError(r) || text(r) != "get_session_history failed: sessions are not available" {
		t.Errorf("history: %q", text(r))
	}
}

// sessionText is a text of the session named name, as the tools quote it.
func sessionText(name, text string) string {
	return provenance.Data(provenance.SessionSource(name), text)
}

// A session's text that tries to leave the data mark stays inside it, in
// the history and in the overview.
func TestSessionToolsMarkAgentText(t *testing.T) {
	tl, _, chats := newKoeSessionTools(t)
	chats.history[sessBusy] = []koewire.ChatItem{assistantItem(datamarktest.Injection), peerItem(datamarktest.Injection, "Web", false), userItem(datamarktest.Injection)}
	m := decodeJSON(t, asKoe(tl, "get_session_history", Args{"session": "busy"}))
	turns, _ := m["turns"].([]any)
	if len(turns) != 3 {
		t.Fatalf("turns: %v", m)
	}
	for _, x := range turns {
		datamarktest.Check(t, x.(map[string]any)["text"].(string), provenance.SessionSource("busy"))
	}
	chats.recent[sessBusy] = []koewire.ChatItem{assistantItem(datamarktest.Injection)}
	res := decodeJSON(t, asKoe(tl, "get_sessions_overview", nil))
	for _, e := range res["sessions"].([]any) {
		if d := e.(map[string]any); d["name"] == "busy" {
			datamarktest.Check(t, d["last_reply"].(string), provenance.SessionSource("busy"))
			return
		}
	}
	t.Fatal("no busy session in the overview")
}

// Koe keeps its name: a rename is refused before anything changes.
func TestUpdateSessionDoesNotRenameKoe(t *testing.T) {
	tl, live, _ := newKoeSessionTools(t)
	tl.deps.Organizer = &goldenOrganizer{live: live}
	res := asKoe(tl, "update_session", Args{"session": sessKoe, "name": "Jefe"})
	if !isError(res) || !strings.Contains(text(res), session.ErrOrchestratorName.Error()) {
		t.Errorf("rename Koe = %q", text(res))
	}
	if s, _ := live.Session(sessKoe); s.Name != "Koe" {
		t.Errorf("Koe is now %q", s.Name)
	}
}
