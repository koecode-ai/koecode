// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"encoding/json"
	"slices"
	"testing"

	asm "koecode.ai/engine/internal/testutil/fakeacp/scriptedmodel"
	"koecode.ai/engine/internal/testutil/recfile"
)

// holds is, for each recorded scenario (the recorder's scenarios), what
// its agent sends that the scenario is about: requests and notifications
// as "<method>", session/update as "update:<kind>", and session/prompt's
// answer as "stop:<reason>" or "stop:error". question is recorded only for
// an agent that offers the model a tool to ask (asm.Agent.Asks).
var holds = map[string][]string{
	"bypass":             {"session/set_config_option", "update:tool_call", "stop:end_turn"},
	"text":               {"update:agent_message_chunk", "stop:end_turn"},
	"permission":         {"session/request_permission", "update:tool_call", "update:tool_call_update"},
	"permission_refused": {"session/request_permission", "update:tool_call"},
	"question":           {"_x.ai/ask_user_question", "stop:end_turn"},
	"mcp":                {"session/request_permission", "update:tool_call", "stop:end_turn"},
	"cancel":             {"update:agent_message_chunk", "stop:cancelled"},
	"failed":             {},
}

func TestRecordingsHoldTheirMessages(t *testing.T) {
	var want []string
	for _, a := range asm.Agents {
		for sc := range holds {
			if (sc != "bypass" || a.ID == "copilot") && (sc != "question" || a.Asks()) {
				want = append(want, Name(a.ID, sc))
			}
		}
	}
	slices.Sort(want)
	if got := Names(); !slices.Equal(got, want) {
		t.Fatalf("recordings %v\nwant %v", got, want)
	}
	for _, a := range asm.Agents {
		for sc, msgs := range holds {
			name := Name(a.ID, sc)
			if !slices.Contains(want, name) {
				continue
			}
			rec, err := Load(name)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Meta.Name != name || rec.Meta.Agent != a.ID || rec.Meta.Version != Version(a.ID) || Version(a.ID) == "" {
				t.Errorf("%s: meta %+v, want version %s", name, rec.Meta, Version(a.ID))
			}
			if first := recfile.DecodeRPC(rec.Steps[0].Client); first.Method != "initialize" {
				t.Errorf("%s: first step %s, want initialize", name, first.Method)
			}
			seen := seenIn(rec)
			for _, w := range append([]string{"session/new", "session/prompt"}, msgs...) {
				if !seen[w] {
					t.Errorf("%s: no %s", name, w)
				}
			}
		}
	}
}

// seenIn is what rec holds, named as in holds, and the client's
// requests by method.
func seenIn(rec *Recording) map[string]bool {
	seen := map[string]bool{}
	requests := map[string]string{} // recorded client request id → method
	for _, st := range rec.Steps {
		if c := recfile.DecodeRPC(st.Client); c.IsRequest() {
			requests[string(c.ID)] = c.Method
			seen[c.Method] = true
		}
		for _, raw := range st.Server {
			m := recfile.DecodeRPC(raw)
			switch {
			case m.Method == "session/update":
				var p struct {
					Update struct {
						Kind string `json:"sessionUpdate"`
					} `json:"update"`
				}
				_ = json.Unmarshal(m.Params, &p)
				seen["update:"+p.Update.Kind] = true
			case m.Method != "":
				seen[m.Method] = true
			case requests[string(m.ID)] == "session/prompt" && len(m.Error) > 0:
				seen["stop:error"] = true
			case requests[string(m.ID)] == "session/prompt":
				var r struct {
					StopReason string `json:"stopReason"`
				}
				_ = json.Unmarshal(m.Result, &r)
				seen["stop:"+r.StopReason] = true
			}
		}
	}
	return seen
}

// TestRecordingsAreNormalized: no recording holds an id, a time or a
// folder of the machine it was recorded on, nor a placeholder it does
// not know.
func TestRecordingsAreNormalized(t *testing.T) {
	for _, name := range Names() {
		b, err := File(name)
		if err != nil {
			t.Fatal(err)
		}
		if bad := recfile.Unnormalized(b, Session, Dir, Home, Root, MCPCommand, Install); len(bad) > 0 {
			t.Errorf("%s: %v", name, bad)
		}
	}
}
