// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/recfile"
)

// The facts each recording shows (README.md), as the tokens of
// tokensOf: what it must hold and what it must not. A fact is a token, or
// the start of one up to a "/" (a stream line of any subtype), or, after
// "~", a text a token holds.
var holds = map[string]struct{ has, lacks []string }{
	"text": {
		has:   []string{"hook:UserPromptSubmit", "~<qwen:user-prompt-submit-context>", "stream:assistant", "hook:Stop", "report:done", "hook:SessionEnd", "stream:system/session_end"},
		lacks: []string{"stream:result"},
	},
	"permission": {
		has:   []string{"hook:PreToolUse", "hook:PermissionRequest", "report:blocked", "stream:control_request", "input:confirmation_response", "stream:control_response/success", "hook:PostToolUse", "hook:Stop"},
		lacks: []string{"stream:result"},
	},
	"permission_refused": {
		has:   []string{"stream:control_request", "input:confirmation_response", "stream:control_response/success", "hook:PostToolBatch", "report:done"},
		lacks: []string{"hook:PostToolUse", "hook:Stop", "hook:StopFailure", "stream:result"},
	},
	"permission_terminal": {
		has:   []string{"stream:control_request", "keys:answer", "stream:control_response/success", "hook:PostToolUse", "hook:Stop"},
		lacks: []string{"input:confirmation_response"},
	},
	"permission_late": {
		has: []string{"stream:control_request", "keys:answer", "stream:control_response/success", "input:confirmation_response", "stream:control_response/error", "hook:Stop"},
	},
	"question": {
		has: []string{"report:blocked", "stream:control_request", "input:confirmation_response", "stream:control_response/success", "hook:PostToolUse", "hook:Stop"},
	},
	"cancel": {
		has:   []string{"keys:cancel", "report:idle", "stream:assistant"},
		lacks: []string{"hook:Stop", "hook:StopFailure", "stream:result"},
	},
	"failed": {
		has:   []string{"report:error", "hook:StopFailure"},
		lacks: []string{"hook:Stop", "stream:result"},
	},
	"clear": {
		has: []string{"hook:SessionEnd", "hook:SessionStart", "hook:Stop"},
	},
	"resume": {
		has: []string{"launch:tui", "hook:SessionStart", "hook:Stop"},
	},
	"mcp": {
		has: []string{"hook:PreToolUse", "stream:control_request", "hook:PostToolUse", "hook:Stop"},
	},
	"mcp_allowed": {
		has:   []string{"hook:PreToolUse", "hook:PostToolUse", "hook:Stop"},
		lacks: []string{"stream:control_request"},
	},
	"subagent": {
		has: []string{"stream:control_request", "hook:SubagentStart", "hook:SubagentStop", "hook:Stop"},
	},
	"inturn": {
		has:   []string{"hook:PostToolUse", "~A message from the user, sent while you work", "hook:Stop"},
		lacks: []string{"stream:control_request"},
	},
	"acp_load": {
		has: []string{"launch:tui", "launch:acp", "acp:session/load", "acp:session/update", "acp:session/prompt"},
	},
	"acp_to_tui": {
		has: []string{"launch:acp", "acp:session/new", "launch:tui", "hook:SessionStart", "hook:Stop"},
	},
}

// load reads every recording of this folder.
func load(t *testing.T) map[string]*Recording {
	t.Helper()
	files, err := filepath.Glob("*" + Ext)
	if err != nil {
		t.Fatal(err)
	}
	recs := map[string]*Recording{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		rec, err := Parse(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		name := strings.TrimSuffix(f, Ext)
		if rec.Meta.Name != name || rec.Meta.Version == "" || rec.Meta.Description == "" {
			t.Errorf("%s: meta %+v", f, rec.Meta)
		}
		if bad := recfile.Unnormalized(b, Placeholders...); len(bad) > 0 {
			t.Errorf("%s keeps %s", f, strings.Join(bad, "; "))
		}
		recs[name] = rec
	}
	return recs
}

func TestRecordingsHoldOneVersion(t *testing.T) {
	var versions []string
	for _, rec := range load(t) {
		if !slices.Contains(versions, rec.Meta.Version) {
			versions = append(versions, rec.Meta.Version)
		}
	}
	if len(versions) > 1 {
		t.Errorf("the recordings hold versions %v", versions)
	}
}

func TestRecordingsShowTheirFacts(t *testing.T) {
	recs := load(t)
	var names, want []string
	for name := range recs {
		names = append(names, name)
	}
	for name := range holds {
		want = append(want, name)
	}
	slices.Sort(names)
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("recordings %v, want %v", names, want)
	}
	for name, h := range holds {
		toks := tokensOf(recs[name])
		for _, w := range h.has {
			if !slices.ContainsFunc(toks, fact(w)) {
				t.Errorf("%s holds no %s", name, w)
			}
		}
		for _, w := range h.lacks {
			if slices.ContainsFunc(toks, fact(w)) {
				t.Errorf("%s holds %s", name, w)
			}
		}
	}
}

// fact is whether a token shows w (holds).
func fact(w string) func(tok string) bool {
	if text, ok := strings.CutPrefix(w, "~"); ok {
		return func(tok string) bool { return strings.Contains(tok, text) }
	}
	return func(tok string) bool { return tok == w || strings.HasPrefix(tok, w+"/") }
}

// A request opens on the dual output (control_request) naming the call by
// the id the model gave it: the tool_call_id of the call's PreToolUse,
// not its tool_use_id, which is the CLI's own.
func TestRequestsNameTheModelsCallID(t *testing.T) {
	n := 0
	for name, rec := range load(t) {
		pre := map[string]string{}
		for _, l := range rec.Hooks("PreToolUse") {
			var b struct {
				ToolUseID  string `json:"tool_use_id"`
				ToolCallID string `json:"tool_call_id"`
			}
			_ = json.Unmarshal(l.Body, &b)
			pre[b.ToolCallID] = b.ToolUseID
		}
		for _, l := range rec.Lines {
			var s struct {
				Type    string `json:"type"`
				Request struct {
					ToolUseID string `json:"tool_use_id"`
				} `json:"request"`
			}
			if l.Kind != KindStream || json.Unmarshal(l.Data, &s) != nil || s.Type != "control_request" {
				continue
			}
			n++
			own, ok := pre[s.Request.ToolUseID]
			if !ok {
				t.Errorf("%s: control_request names %s, no PreToolUse's tool_call_id", name, s.Request.ToolUseID)
			} else if own == s.Request.ToolUseID {
				t.Errorf("%s: PreToolUse's tool_use_id is the model's call id %s", name, own)
			}
		}
	}
	if n == 0 {
		t.Fatal("no control_request in the recordings")
	}
}

// tokensOf is a recording in short: one token per line, "<kind>:<what>"
// (a hook's name, a stream line's type and subtype or the subtype of its
// response, an input command's type, a key action, an OSC report's state,
// an ACP message's method, a launch's transport), and "model:<part>" for
// each part of the requests to the model.
func tokensOf(rec *Recording) []string {
	var toks []string
	for _, l := range rec.Lines {
		switch l.Kind {
		case KindHook:
			toks = append(toks, "hook:"+l.Hook)
		case KindStream:
			var s struct {
				Type, Subtype string
				Response      struct{ Subtype string }
			}
			_ = json.Unmarshal(l.Data, &s)
			sub := s.Subtype
			if sub == "" {
				sub = s.Response.Subtype
			}
			toks = append(toks, fmt.Sprintf("stream:%s/%s", s.Type, sub))
		case KindInput:
			var c struct{ Type string }
			_ = json.Unmarshal(l.Data, &c)
			toks = append(toks, "input:"+c.Type)
		case KindKeys:
			toks = append(toks, "keys:"+l.Action)
		case KindReport:
			state, _, _ := strings.Cut(strings.TrimPrefix(l.Report, "state="), ":")
			toks = append(toks, "report:"+state)
		case KindACP:
			var m struct{ Method string }
			_ = json.Unmarshal(l.Data, &m)
			if m.Method != "" {
				toks = append(toks, "acp:"+m.Method)
			}
		case KindLaunch:
			toks = append(toks, "launch:"+l.Transport)
		case KindModel:
			for _, m := range l.Model.Messages {
				for _, p := range m.Parts {
					toks = append(toks, "model:"+p)
				}
			}
		}
	}
	return toks
}
