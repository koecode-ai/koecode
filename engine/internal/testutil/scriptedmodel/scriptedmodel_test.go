// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package scriptedmodel

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

var testScript = Script{
	Title:     "Title",
	TitleTool: "set_title",
	Default:   "Default.",
	Markers: []Marker{
		Run(func(cmd string) Call { return Call{Name: "run", Args: map[string]any{"cmd": cmd}} }),
		Fixed("[tool]", Calls(Call{Namespace: "ns", Name: "one"}, Call{Name: "two"})),
		Steps("[steps]", Calls(Call{Name: "first"}), Calls(Call{Name: "second"})),
	},
}

func post(t *testing.T, url, body string) (int, string) {
	t.Helper()
	res, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(b)
}

func TestChatCompletions(t *testing.T) {
	m, base := New(t, ChatCompletions, testScript)
	url := base + "/chat/completions"
	user := func(text string) string {
		return `{"tools":[{"function":{"name":"bash"}}],"messages":[{"role":"user","content":[{"type":"text","text":"` + text + `"}]}]}`
	}
	for _, c := range []struct {
		body string
		code int
		want []string
	}{
		{`{"messages":[{"role":"user","content":"[text]"}]}`, 200, []string{`"content":"Title"`, `"finish_reason":"stop"`, "data: [DONE]"}},
		{`{"tools":[{"function":{"name":"bash"}}],"messages":[{"role":"tool","content":"out"}]}`, 200, []string{`"content":"Done."`}},
		{user("[fail]"), 400, []string{"scripted_failure"}},
		{user("[text]"), 200, []string{`"content":"Hello from "`, `"content":"streams in pieces."`}},
		{user("[child]"), 200, []string{`"content":"the subagent."`}},
		{user("Do it: [run ls -l]"), 200, []string{`"arguments":"{\"cmd\":\"ls -l\"}","name":"run"`, `"finish_reason":"tool_calls"`}},
		{user("[tool]"), 200, []string{`"id":"call_7_0"`, `"id":"call_7_1"`, `"name":"two"`}},
		{user("nothing"), 200, []string{`"content":"Default."`}},
		{`{"tools":[{"function":{"name":"run"}}],"messages":[{"role":"user","content":"[steps]"},{"role":"assistant","content":null},{"role":"tool","content":"1"},{"role":"tool","content":"2"}]}`, 200, []string{`"name":"second"`}},
		// A reminder of the agent's own after the prompt: the prompt's
		// marker still answers.
		{`{"tools":[{"function":{"name":"bash"}}],"messages":[{"role":"user","content":"[text]"},{"role":"user","content":"<reminder>"}]}`, 200, []string{`"content":"Hello from "`}},
		// A request whose only tool is the title tool: the title.
		{`{"tools":[{"function":{"name":"set_title"}}],"messages":[{"role":"user","content":"[text]"}]}`, 200, []string{`"content":"Title"`}},
	} {
		code, out := post(t, url, c.body)
		if code != c.code {
			t.Errorf("%s: status %d, want %d", c.body, code, c.code)
		}
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: no %s in\n%s", c.body, w, out)
			}
		}
	}
	if code, _ := post(t, base+"/responses", "{}"); code != http.StatusNotFound {
		t.Errorf("another route: %d", code)
	}
	if m.Calls() != 11 || len(m.Log()) != 11 || !strings.HasPrefix(m.Log()[0], "call 1: last user") {
		t.Errorf("calls %d, log %q", m.Calls(), m.Log())
	}
}

func TestResponses(t *testing.T) {
	m, base := New(t, Responses, testScript)
	url := base + "/responses"
	user := func(text string) string {
		return `{"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"` + text + `"}]}]}`
	}
	for _, c := range []struct {
		body string
		code int
		want []string
	}{
		{`{"input":[{"type":"function_call_output","output":"hi"}]}`, 200, []string{`"delta":"Done."`, "event: response.completed"}},
		{user("[text]"), 200, []string{"event: response.output_text.delta", `"text":"Hello from the scripted model. This answer streams in pieces."`}},
		{user("[fail]"), 400, []string{"scripted_failure"}},
		{user("[tool]"), 200, []string{`"call_id":"call_4_0"`, `"namespace":"ns"`, `"name":"two"`}},
		{user("nothing"), 200, []string{`"delta":"Default."`}},
		{`{"input":[{"type":"message","role":"user","content":"[steps]"}]}`, 200, []string{`"name":"first"`}},
		{`{"input":[{"type":"message","role":"user","content":"[steps]"},{"type":"function_call","name":"first"},{"type":"function_call_output","output":"1"}]}`, 200, []string{`"name":"second"`}},
		{`{"input":[{"type":"message","role":"user","content":"[steps]"},{"type":"function_call","name":"first"},{"type":"function_call_output","output":"1"},` +
			`{"type":"function_call","name":"second"},{"type":"function_call_output","output":"2"}]}`, 200, []string{`"delta":"Done."`}},
	} {
		code, out := post(t, url, c.body)
		if code != c.code {
			t.Errorf("%s: status %d, want %d", c.body, code, c.code)
		}
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: no %s in\n%s", c.body, w, out)
			}
		}
	}
	if m.Calls() != 8 {
		t.Errorf("calls %d", m.Calls())
	}
}

func TestMessages(t *testing.T) {
	m, base := New(t, Messages, testScript)
	url := base + "/messages?beta=true"
	user := func(text string) string {
		return `{"tools":[{"name":"Bash"}],"messages":[{"role":"user","content":[{"type":"text","text":"<system-reminder>r</system-reminder>"},{"type":"text","text":"` + text + `"}]},` +
			`{"role":"system","content":[{"type":"text","text":"# Environment"}]}]}`
	}
	for _, c := range []struct {
		body string
		code int
		want []string
	}{
		{`{"messages":[{"role":"user","content":"[text]"}]}`, 200, []string{`"text":"Title"`, `"stop_reason":"end_turn"`, "event: message_stop"}},
		{`{"tools":[{"name":"Bash"}],"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"out"},{"type":"text","text":"[text]"}]}]}`, 200, []string{`"text":"Done."`}},
		{user("[fail]"), 400, []string{`"type":"error"`, "scripted_failure"}},
		{user("[text]"), 200, []string{"event: message_start", `"delta":{"text":"Hello from ","type":"text_delta"}`, `"text":"streams in pieces."`}},
		{user("Do it: [run ls -l]"), 200, []string{`"id":"toolu_scripted_5_0","input":{},"name":"run","type":"tool_use"`, `"partial_json":"{\"cmd\":\"ls -l\"}"`, `"stop_reason":"tool_use"`}},
		{user("[tool]"), 200, []string{`"id":"toolu_scripted_6_1"`, `"name":"two"`, `"partial_json":"{}"`}},
		{user("nothing"), 200, []string{`"text":"Default."`}},
	} {
		code, out := post(t, url, c.body)
		if code != c.code {
			t.Errorf("%s: status %d, want %d", c.body, code, c.code)
		}
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: no %s in\n%s", c.body, w, out)
			}
		}
	}
	if code, out := post(t, base+"/messages/count_tokens", "{}"); code != 200 || !strings.Contains(out, `"input_tokens"`) || m.Calls() != 7 {
		t.Errorf("count_tokens: %d %s, calls %d", code, out, m.Calls())
	}
	if code, _ := post(t, base+"/responses", "{}"); code != http.StatusNotFound {
		t.Errorf("another route: %d", code)
	}
	if log := m.Log(); len(log) != 7 || !strings.HasPrefix(log[1], "call 2: last tool_result") || !strings.HasPrefix(log[3], "call 4: last user") {
		t.Errorf("log %q", log)
	}
}

func TestGenerateContent(t *testing.T) {
	m, base := New(t, GenerateContent, testScript)
	url := strings.TrimSuffix(base, "/v1") + "/v1beta/models/gemini-x:"
	user := func(text string) string {
		return `{"tools":[{"functionDeclarations":[{"name":"run"}]}],"contents":[{"role":"user","parts":[{"text":"` + text + `"}]}]}`
	}
	for _, c := range []struct {
		method, body string
		code         int
		want         []string
	}{
		{"streamGenerateContent?alt=sse", `{"contents":[{"role":"user","parts":[{"text":"[text]"}]}]}`, 200, []string{`"text":"Title"`, `"finishReason":"STOP"`}},
		{"streamGenerateContent?alt=sse", user("[text]"), 200, []string{`data: {"candidates":[{"content":{"parts":[{"text":"Hello from "}]`, `"text":"streams in pieces."}],"role":"model"},"finishReason":"STOP"`}},
		{"generateContent", user("[text]"), 200, []string{`"text":"Hello from the scripted model. This answer streams in pieces."`}},
		{"streamGenerateContent?alt=sse", user("[fail]"), 400, []string{"scripted_failure"}},
		{"streamGenerateContent?alt=sse", user("Do it: [run ls -l]"), 200, []string{`"functionCall":{"args":{"cmd":"ls -l"},"id":"call_5_0","name":"run"}`}},
		{"streamGenerateContent?alt=sse", `{"tools":[{"functionDeclarations":[{"name":"run"}]}],"contents":[{"role":"user","parts":[{"text":"[steps]"}]},{"role":"model","parts":[{"functionCall":{"name":"first"}}]},` +
			`{"role":"user","parts":[{"functionResponse":{"name":"first","response":{}}}]}]}`, 200, []string{`"name":"second"`}},
		{"streamGenerateContent?alt=sse", user("nothing"), 200, []string{`"text":"Default."`}},
	} {
		code, out := post(t, url+c.method, c.body)
		if code != c.code {
			t.Errorf("%s: status %d, want %d", c.body, code, c.code)
		}
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: no %s in\n%s", c.body, w, out)
			}
		}
	}
	if code, out := post(t, url+"countTokens", "{}"); code != 200 || !strings.Contains(out, `"totalTokens"`) || m.Calls() != 7 {
		t.Errorf("countTokens: %d %s, calls %d", code, out, m.Calls())
	}
	if code, _ := post(t, url+"embedContent", "{}"); code != http.StatusNotFound {
		t.Errorf("another method: %d", code)
	}
}
