// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"strconv"
	"strings"
	"testing"
)

const (
	session = "0F8B2C1E-1111-4222-8333-944455556666"
	other   = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
)

func TestNormalizerJSON(t *testing.T) {
	n := NewNormalizer(session, map[string][]string{
		Dir:      {"/r/home/work", "/private/r/home/work"},
		Home:     {"/r/home"},
		Projects: {"/r/home/.claude/projects/-r-home-work"},
		HookURL:  {"http://127.0.0.1:5000/hook/s3cret"},
	})
	n.AgentID("a1b2c3d4e5f6")
	raw := `{"session_id":"0f8b2c1e-1111-4222-8333-944455556666","cwd":"/private/r/home/work",` +
		`"transcript_path":"/r/home/.claude/projects/-r-home-work/x.jsonl","home":"/r/home/.config",` +
		`"ids":["` + other + `","a1b2c3d4e5f6","` + other + `"],"timestamp":"2026-12-10T06:52:01.123Z",` +
		`"durationMs":812,"tokens":30,"hook":"http://127.0.0.1:5000/hook/s3cret","<k>":"a & b","sock":"/tmp/cc-socks-501/123.sock","sock2":"/run/user/1000/cc-socks/3088395.sock",` +
		`"slug":"swift-hopping-marble","postTokens":2872,"text":"<usage><duration_ms>34</duration_ms></usage>",` +
		`"origin":{"runId":"0mxh6l9mb-f962219b","sentAtMs":1796884423176}}`
	got, err := n.JSON([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"session_id":"{{session}}","cwd":"{{dir}}",` +
		`"transcript_path":"{{projects}}/x.jsonl","home":"{{home}}/.config",` +
		`"ids":["{{uuid:1}}","{{uuid:2}}","{{uuid:1}}"],"timestamp":"{{time}}",` +
		`"durationMs":0,"tokens":30,"hook":"{{hook_url}}","<k>":"a & b","sock":"{{socket}}","sock2":"{{socket}}",` +
		`"slug":"{{slug}}","postTokens":0,"text":"<usage><duration_ms>0</duration_ms></usage>",` +
		`"origin":{"runId":"{{uuid:3}}","sentAtMs":0}}`
	if string(got) != want {
		t.Errorf("JSON\n got %s\nwant %s", got, want)
	}
	// Ids are numbered in order of first appearance, and the numbering
	// goes on across lines.
	if got := n.Text("again " + other); got != "again {{uuid:1}}" {
		t.Errorf("Text = %q", got)
	}
}

func TestValuesExpand(t *testing.T) {
	ids := map[int]string{}
	v := Values{
		Session: "s-1", Dir: "/w", Projects: "/h/.claude/projects/-w", Home: "/h", Root: "/r",
		HookURL: "http://127.0.0.1:1/hook/x", Tmp: "/t", Socket: "/s.sock", Slug: "a-b-c",
		Now: func() string { return "2026-01-02T03:04:05Z" },
		ID: func(n int) string {
			if ids[n] == "" {
				ids[n] = "id-" + strconv.Itoa(n)
			}
			return ids[n]
		},
	}
	in := `{"a":"{{session}}","b":"{{projects}}/{{session}}.jsonl","c":"{{dir}}","d":"{{uuid:3}} {{uuid:12}} {{uuid:3}}",` +
		`"e":"{{time}}","f":"{{hook_url}}","g":"{{tmp}}/{{home}}/{{root}}","h":"{{socket}}","i":"{{slug}}"}`
	want := `{"a":"s-1","b":"/h/.claude/projects/-w/s-1.jsonl","c":"/w","d":"id-3 id-12 id-3",` +
		`"e":"2026-01-02T03:04:05Z","f":"http://127.0.0.1:1/hook/x","g":"/t//h//r","h":"/s.sock","i":"a-b-c"}`
	if got := string(v.Expand([]byte(in))); got != want {
		t.Errorf("Expand\n got %s\nwant %s", got, want)
	}
}

func TestTranscriptLine(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"type":"user","message":{"role":"user","content":"hi"}}`, `{"type":"user","message":{"role":"user","content":"hi"}}`},
		{`{"type":"api-request","id":"x"}`, ""},
		{`{"type":"attachment","attachment":{"type":"skill_listing"}}`, ""},
		{`{"parentUuid":null,"attachment":{"type":"date","date":"d"},"type":"attachment","rendered":[{"content":"x"}],"uuid":"u"}`,
			`{"parentUuid":null,"attachment":{"type":"date","date":"d"},"type":"attachment","uuid":"u"}`},
	} {
		got, keep := TranscriptLine([]byte(c.in))
		if keep != (c.want != "") || string(got) != c.want {
			t.Errorf("TranscriptLine(%s) = %s, %v; want %s", c.in, got, keep, c.want)
		}
	}
}

// TestNumberIgnoresTheInterleaving: the ids of a recording get the same
// numbers however its streams interleaved, and Streams gives the same
// streams.
func TestNumberIgnoresTheInterleaving(t *testing.T) {
	const (
		agent = "bbbbbbbb-0000-4000-8000-000000000001"
		msg1  = "cccccccc-0000-4000-8000-000000000002"
		msg2  = "dddddddd-0000-4000-8000-000000000003"
	)
	hook := Line{Kind: KindHook, Hook: "SubagentStart", Body: []byte(`{"agent_id":"` + agent + `"}`)}
	stop := Line{Kind: KindHook, Hook: "Stop", Body: []byte(`{"session_id":"` + session + `"}`)}
	main := Line{Kind: KindTranscript, File: session + ".jsonl", Data: []byte(`{"uuid":"` + msg1 + `"}`)}
	sub := Line{Kind: KindTranscript, File: session + "/subagents/agent-" + agent + ".jsonl", Data: []byte(`{"uuid":"` + msg2 + `"}`)}
	render := func(lines []Line) string {
		n := NewNormalizer(session, nil)
		if err := n.Number(lines); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, st := range Streams(lines) {
			b.WriteString(n.Text(st.Name) + ":")
			for _, l := range st.Lines {
				nl, err := n.Line(l)
				if err != nil {
					t.Fatal(err)
				}
				b.WriteString(" " + nl.File + string(nl.Body) + string(nl.Data))
			}
			b.WriteString("\n")
		}
		return b.String()
	}
	a := render([]Line{hook, main, sub, stop})
	b := render([]Line{hook, sub, stop, main})
	if a != b {
		t.Errorf("one order:\n%s\nthe other:\n%s", a, b)
	}
	want := `input: {"agent_id":"{{uuid:1}}"} {"session_id":"{{session}}"}
{{session}}.jsonl: {{session}}.jsonl{"uuid":"{{uuid:2}}"}
{{session}}/subagents/agent-{{uuid:1}}.jsonl: {{session}}/subagents/agent-{{uuid:1}}.jsonl{"uuid":"{{uuid:3}}"}
`
	if a != want {
		t.Errorf("streams\n%s\nwant\n%s", a, want)
	}
}
