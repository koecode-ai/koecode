// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// want is, per recording, what it must hold: server notifications by
// method, items as "item:<type>" (completed), server requests as
// "request:<method>", turn ends as "turn:<status>" and error responses
// to the recorder as "error:<method>".
var want = map[string][]string{
	"failed":                 {"error", "turn:failed"},
	"text":                   {"item/agentMessage/delta", "item:agentMessage", "thread/tokenUsage/updated", "item:contextCompaction", "turn:completed"},
	"command_edit":           {"request:mcpServer/elicitation/request", "request:item/commandExecution/requestApproval", "request:item/fileChange/requestApproval", "serverRequest/resolved", "item:mcpToolCall", "item:commandExecution", "item:fileChange", "turn:completed"},
	"steer_interrupt":        {"error:turn/steer", "turn:interrupted"},
	"steer_interrupt_reopen": {"error:thread/resume"},
	"interrupt":              {"item/agentMessage/delta", "turn:interrupted"},
	"subagent":               {"item:subAgentActivity", "item:collabAgentToolCall", "turn:completed"},
	"plan":                   {"item:agentMessage", "turn:completed"},
	"permissions":            {"request:item/permissions/requestApproval", "serverRequest/resolved", "turn:completed"},
	"unknown_thread":         {"thread/started"},
}

func TestRecordingsHoldTheirMessages(t *testing.T) {
	names := Names()
	if len(names) != len(want) {
		t.Fatalf("recordings %v, want %d", names, len(want))
	}
	for _, name := range names {
		rec, err := Load(name)
		if err != nil {
			t.Fatal(err)
		}
		if rec.Meta.Name != name || rec.Meta.Version != Version() {
			t.Errorf("%s: meta %+v", name, rec.Meta)
		}
		if first := Decode(rec.Steps[0].Client); first.Method != "initialize" {
			t.Errorf("%s: first step %s, want initialize", name, first.Method)
		}
		seen := map[string]bool{}
		requests := map[string]string{} // recorded client request id → method
		for _, st := range rec.Steps {
			c := Decode(st.Client)
			if c.IsRequest() {
				requests[string(c.ID)] = c.Method
			}
			for _, raw := range st.Server {
				m := Decode(raw)
				switch {
				case m.IsRequest():
					seen["request:"+m.Method] = true
				case m.IsNotification():
					seen[m.Method] = true
					var p struct {
						Item struct{ Type string }   `json:"item"`
						Turn struct{ Status string } `json:"turn"`
					}
					_ = json.Unmarshal(m.Params, &p)
					if m.Method == "item/completed" {
						seen["item:"+p.Item.Type] = true
					}
					if m.Method == "turn/completed" {
						seen["turn:"+p.Turn.Status] = true
					}
				case len(m.Error) > 0:
					seen["error:"+requests[string(m.ID)]] = true
				}
			}
		}
		for _, w := range want[name] {
			if !seen[w] {
				t.Errorf("%s: no %s", name, w)
			}
		}
		if len(rec.Steps[len(rec.Steps)-1].Lookups) == 0 && name != "steer_interrupt_reopen" {
			t.Errorf("%s: no history lookups at the end", name)
		}
	}
}

// TestRecordingsNameNoMachine checks that the placeholders replaced the
// recording machine's folders.
func TestRecordingsNameNoMachine(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, name := range Names() {
		b, err := files.ReadFile(name + Ext)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"/var/folders/", "/private/var/", "go-build", "TestRecord"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s holds %q", name, bad)
			}
		}
		if home != "" && home != "/" && strings.Contains(string(b), home+"/") {
			t.Errorf("%s holds the home folder", name)
		}
	}
}

// TestUnknownThreadItems: the server's answer to thread/items/list of a
// thread it does not know is an error, and of a thread it knows without
// turns an empty list (the Codex provider's History tells them apart).
func TestUnknownThreadItems(t *testing.T) {
	rec, err := Load("unknown_thread")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, st := range rec.Steps {
		for _, l := range st.Lookups {
			req := Decode(l.Request)
			if req.Method != "thread/items/list" {
				continue
			}
			var p struct {
				ThreadID string `json:"threadId"`
			}
			_ = json.Unmarshal(req.Params, &p)
			res := Decode(l.Response)
			got = append(got, p.ThreadID+" "+string(res.Error)+string(res.Result))
		}
	}
	want := []string{
		UnknownThreadPlace + ` {"code":-32601,"message":"thread/items/list is not supported yet"}`,
		Thread + ` {"data":[],"nextCursor":null,"backwardsCursor":null}`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("thread/items/list lookups:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLookupsAreKeptApart(t *testing.T) {
	rec, err := Load("steer_interrupt_reopen")
	if err != nil {
		t.Fatal(err)
	}
	var methods []string
	for _, st := range rec.Steps {
		for _, l := range st.Lookups {
			methods = append(methods, Decode(l.Request).Method)
			if Decode(l.Response).Result == nil {
				t.Errorf("lookup %s without a result", Decode(l.Request).Method)
			}
		}
		for _, raw := range st.Server {
			if m := Decode(raw); m.IsResponse() && IsLookup(m.Method) {
				t.Errorf("a lookup's response is a step's message")
			}
		}
	}
	if strings.Join(methods, " ") != "thread/read thread/read thread/turns/list thread/items/list" {
		t.Errorf("lookups %v", methods)
	}
}
