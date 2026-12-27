// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.2.10", "1.2.9", 1},
		{"0.175.0", "0.176.0", -1},
		{"v2.5.1", "2.5.1", 0},
		{"2.0.0-beta.6", "2.0.0", -1},
		{"2.0.0-beta.6", "2.0.0-beta.5", 1},
		{"1.10", "1.9.9", 1},
	} {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q, %q) = %d; want %d", c.a, c.b, got, c.want)
		}
	}
}

// The tags each check reads are told apart: OpenCode 2 and later, not 1
// nor the Rust CLI's previews; ACP's v1 schema, not v2 nor the SDK's.
func TestTags(t *testing.T) {
	for _, c := range []struct {
		name  string
		match func(string) bool
		yes   []string
		no    []string
	}{
		{"codex", codexTag.MatchString, []string{"rust-v0.175.0"}, []string{"rust-v0.176.0-alpha.1", "v0.175.0"}},
		{"opencode", openCodeTag.MatchString, []string{"v2.5.1", "v10.0.0"}, []string{"v1.19.6", "cli-rs-v0.1.0-preview.4", "v2.5.1-beta"}},
		{"acp v1", acpSchemaTag.MatchString, []string{"schema-v1.37.0"}, []string{"schema-v2.0.0-beta.6", "v1.24.0"}},
		{"acp next", acpNextTag.MatchString, []string{"schema-v2.0.0-beta.6", "schema-v2.0.0"}, []string{"schema-v1.37.0"}},
	} {
		for _, s := range c.yes {
			if !c.match(s) {
				t.Errorf("%s: %q does not match", c.name, s)
			}
		}
		for _, s := range c.no {
			if c.match(s) {
				t.Errorf("%s: %q matches", c.name, s)
			}
		}
	}
}

func TestVersionsReport(t *testing.T) {
	r := versionsReport([]versionLine{{"Codex", "0.175.0", "0.175.0", "u"}, {"Claude Code", "2.1.335", "2.1.337", "u"}})
	if !r.finding || r.summary != "Claude Code 2.1.337" || strings.Contains(r.body, "Codex") {
		t.Errorf("report = %+v", r)
	}
	if r := versionsReport([]versionLine{{"Codex", "0.175.0", "0.175.0", "u"}}); r.finding {
		t.Errorf("in sync reported a finding: %+v", r)
	}
}

// declDiff compares declarations by name, methods included, and ignores
// comments.
func TestDeclDiff(t *testing.T) {
	old := []byte(`package p
// A is a.
type A struct{ X int }
type B struct{}
func (B) M() {}
const C = 1
`)
	now := []byte(`package p
// A is still a, with another comment.
type A struct{ X int }
type B struct{ Y string }
func (B) N() {}
const C = 2
type D int
`)
	added, removed, changed, err := declDiff(old, now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(added, []string{"B.N", "D"}) || !slices.Equal(removed, []string{"B.M"}) || !slices.Equal(changed, []string{"B", "C"}) {
		t.Errorf("added %v, removed %v, changed %v", added, removed, changed)
	}
}

func TestOpenAPIDiff(t *testing.T) {
	a := []byte(`{"paths":{
		"/a":{"get":{"operationId":"a","description":"old words","parameters":[{"in":"query","name":"q","schema":{"type":"string"}}],"responses":{"200":{"description":"ok"}}}},
		"/gone":{"post":{"operationId":"gone"}}},
	"components":{"schemas":{
		"S":{"type":"object","properties":{"title":{"type":"string","description":"x"},"n":{"type":"number"}},"required":["title"]},
		"Old":{"type":"string"}}}}`)
	b := []byte(`{"paths":{
		"/a":{"get":{"operationId":"a","description":"new words","parameters":[{"in":"query","name":"q","schema":{"type":"integer"}},{"in":"query","name":"r"}],"responses":{"200":{"description":"ok"},"404":{}}}},
		"/new":{"get":{"operationId":"new"}}},
	"components":{"schemas":{
		"S":{"type":"object","properties":{"title":{"type":"string","description":"y"},"m":{"type":"number"}},"required":["title","m"]},
		"New":{"type":"string"}}}}`)
	got, err := openAPIDiff(a, b)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"- operation changed: `GET /a`: parameter query:q changed; parameter query:r added; response 404 added",
		"- operation added: `GET /new`",
		"- operation removed: `POST /gone`",
		"- schema added: `New`",
		"- schema removed: `Old`",
		"- schema changed: `S`: property m added; property n removed; property m now required",
	}
	if !slices.Equal(got, want) {
		t.Errorf("openAPIDiff:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got, _ := openAPIDiff(a, a); len(got) != 0 {
		t.Errorf("a document differs from itself: %v", got)
	}
}

func TestRegistryReport(t *testing.T) {
	one := 1
	base := map[string]matrixEntry{
		"gemini": {Registry: "gemini", Version: "0.73.0", ProtocolVersion: &one, Initialize: "success",
			Capabilities: map[string]bool{"loadSession": true}, Probes: map[string]string{"session/list": "method_not_found"}},
		"junie": {Registry: "junie", Version: "1"},
	}
	now := map[string]matrixEntry{
		"gemini": {Registry: "gemini", Version: "0.74.0", ProtocolVersion: &one, Initialize: "success",
			Capabilities: map[string]bool{"loadSession": true, "sessionList": true}, Probes: map[string]string{"session/list": "success"}},
		"junie": {Registry: "junie", Version: "2"},
	}
	r := registryReport(base, now)
	if !r.finding || r.summary != "Gemini CLI" {
		t.Fatalf("report = %+v", r)
	}
	// Gemini has recordings, and the canary: no real tests here.
	if strings.Contains(r.body, "## The real tests") {
		t.Errorf("real tests for a recorded agent:\n%s", r.body)
	}
	// Junie has none: a change in the matrix calls for its real test.
	now["junie"] = matrixEntry{Registry: "junie", Version: "2", Capabilities: map[string]bool{"loadSession": true}}
	r = registryReport(base, now)
	if r.summary != "Gemini CLI, Junie" || !strings.Contains(r.body, "## The real tests of Junie") ||
		!strings.Contains(r.body, "go test -count=1 -tags acp_real -run '^(TestRealJunie)$' -v ./internal/provider/acp/") ||
		!strings.Contains(r.body, "at most 1 prompts on its account") {
		t.Errorf("Junie's real tests: %q\n%s", r.summary, r.body)
	}
	for _, s := range []string{"capability sessionList false → true", "probe session/list method_not_found → success"} {
		if !strings.Contains(r.body, s) {
			t.Errorf("body lacks %q:\n%s", s, r.body)
		}
	}
	if r := registryReport(now, now); r.finding {
		t.Errorf("in sync reported a finding: %+v", r)
	}
}

func TestSDKReport(t *testing.T) {
	base := &sdkTypes{Version: "0.3.335", HookEvents: []string{"Stop", "Gone"},
		HookInputs: map[string]sdkVariant{"StopHookInput": {HookEventName: "Stop", Fields: []string{"a: string"}}}}
	now := &sdkTypes{Version: "0.3.337", HookEvents: []string{"Stop", "New"},
		HookInputs: map[string]sdkVariant{"StopHookInput": {HookEventName: "Stop", Fields: []string{"a: string", "b?: number"}}}}
	r := sdkReport(base, now, []string{"Stop", "Gone"}, "page")
	if !r.finding {
		t.Fatalf("no finding: %+v", r)
	}
	for _, s := range []string{"no longer has**: `Gone`", "Added (1): `New`", "Removed (1): `Gone`", "fields added: `b?: number`"} {
		if !strings.Contains(r.body, s) {
			t.Errorf("body lacks %q:\n%s", s, r.body)
		}
	}
	same := *now
	same.Version = "0.3.338"
	if r := sdkReport(now, &same, []string{"Stop"}, "page"); r.finding {
		t.Errorf("same types reported a finding: %+v", r)
	}
}

// fakeTracker is an issueTracker in memory.
type fakeTracker struct {
	issues   []issue
	comments []string
	calls    []string
}

func (f *fakeTracker) ensureLabel(context.Context) error { return nil }
func (f *fakeTracker) open(context.Context) ([]issue, error) {
	return slices.Clone(f.issues), nil
}
func (f *fakeTracker) create(_ context.Context, title, body string) error {
	f.issues = append(f.issues, issue{Number: len(f.issues) + 1, Title: title, Body: body})
	f.calls = append(f.calls, "create "+title)
	return nil
}
func (f *fakeTracker) edit(_ context.Context, n int, body string) error {
	f.issues[n-1].Body = body
	f.calls = append(f.calls, "edit "+f.issues[n-1].Title)
	return nil
}
func (f *fakeTracker) comment(_ context.Context, n int, body string) error {
	f.comments = append(f.comments, body)
	f.calls = append(f.calls, "comment "+f.issues[n-1].Title)
	return nil
}

// A finding opens one issue; the same finding again leaves it alone; a
// new one updates it, with a comment unless the check is quiet; a check
// that could not run has its own issue; nothing is opened when in sync.
func TestFileIssues(t *testing.T) {
	ctx := context.Background()
	codex := check{id: "codex-schema", title: "Codex"}
	versions := check{id: "versions", title: "Versions", quiet: true}
	f := &fakeTracker{}
	run := func(rs ...report) []string {
		f.calls = nil
		if err := fileIssues(ctx, f, rs, io.Discard); err != nil {
			t.Fatal(err)
		}
		return f.calls
	}
	if calls := run(report{check: codex}); len(calls) != 0 {
		t.Errorf("in sync: %v", calls)
	}
	if calls := run(report{check: codex, finding: true, body: "x", summary: "s1"}, report{check: versions, finding: true, body: "v1"}); !slices.Equal(calls, []string{"create Codex", "create Versions"}) {
		t.Errorf("first: %v", calls)
	}
	if calls := run(report{check: codex, finding: true, body: "x", summary: "s1"}, report{check: versions, finding: true, body: "v1"}); len(calls) != 0 {
		t.Errorf("same again: %v", calls)
	}
	if calls := run(report{check: codex, finding: true, body: "y", summary: "s2"}, report{check: versions, finding: true, body: "v2"}); !slices.Equal(calls, []string{"edit Codex", "comment Codex", "edit Versions"}) {
		t.Errorf("updated: %v", calls)
	}
	if calls := run(report{check: codex, err: errors.New("boom")}); !slices.Equal(calls, []string{"create Codex (could not run)"}) {
		t.Errorf("error: %v", calls)
	}
	if len(f.comments) != 1 || f.comments[0] != "Updated: s2." {
		t.Errorf("comments: %v", f.comments)
	}
}
