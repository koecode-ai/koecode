// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
)

const (
	usageRecording        = "testdata/usage/get_usage-claude-2.1.330.jsonl"
	usageCommandRecording = "testdata/usage/slash_usage-claude-2.1.330.jsonl"
)

// The answer of Claude Code 2.1.330 to get_usage with skip_behaviors (its
// account's figures replaced): the weekly window of the whole
// subscription and the one of a model, and no scan of the transcripts.
func TestUsageRecording(t *testing.T) {
	out, err := os.ReadFile(usageRecording)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"behaviors":null`) {
		t.Error("the recording has behaviors: the transcripts were scanned")
	}
	r, answered, err := parseUsageResponse(out)
	if err != nil || !answered {
		t.Fatalf("answered %v, err %v", answered, err)
	}
	if r.Source != provider.SourceUsageQuery || r.Account != "" {
		t.Fatalf("source %q account %q", r.Source, r.Account)
	}
	reset := time.Date(2026, 11, 27, 2, 0, 0, 0, time.UTC)
	want := []provider.SubscriptionWindow{
		{ID: "seven_day", DurationMins: 10080, UsedPercent: ptr(37.0), ResetsAt: reset.Add(436671 * time.Microsecond)},
		{ID: "seven_day_fable", DurationMins: 10080, UsedPercent: ptr(12.0), ResetsAt: reset, Model: "Fable"},
	}
	if len(r.Windows) != len(want) {
		t.Fatalf("windows = %+v", r.Windows)
	}
	for i, w := range r.Windows {
		g := want[i]
		if w.ID != g.ID || w.DurationMins != g.DurationMins || *w.UsedPercent != *g.UsedPercent || !w.ResetsAt.Equal(g.ResetsAt) || w.Model != g.Model {
			t.Errorf("window %d = %+v (percent %v), want %+v", i, w, *w.UsedPercent, g)
		}
	}
}

func ptr[T any](v T) *T { return &v }

// No figures is ErrNoUsage (an API key, no one signed in, a fetch that
// failed); an error answer is an error; any other line is not the answer.
// A row of an unknown kind keeps its kind; a scoped row with no scope and
// a row with no reset are left out.
func TestParseUsageResponse(t *testing.T) {
	answer := func(body string) string {
		return `{"type":"control_response","response":{"subtype":"success","request_id":"koecode-usage","response":` + body + `}}`
	}
	for name, line := range map[string]string{
		"api key":    answer(`{"rate_limits_available":false,"rate_limits":null}`),
		"null":       answer(`{"rate_limits_available":true,"rate_limits":null}`),
		"no rows":    answer(`{"rate_limits":{"limits":[]}}`),
		"signed out": answer(`{"session":{}}`),
	} {
		if _, answered, err := parseUsageResponse([]byte(line)); !answered || !errors.Is(err, ErrNoUsage) {
			t.Errorf("%s: answered %v, err %v; want ErrNoUsage", name, answered, err)
		}
	}
	if _, answered, err := parseUsageResponse([]byte(`{"type":"control_response","response":{"subtype":"error","request_id":"koecode-usage","error":"Unsupported control request subtype: get_usage"}}`)); !answered || err == nil || errors.Is(err, ErrNoUsage) {
		t.Errorf("an error answer: answered %v, err %v", answered, err)
	}
	for _, line := range []string{"Last login: noise", `{"type":"system","subtype":"init"}`, `{"type":"control_response","response":{"subtype":"success","request_id":"other"}}`} {
		if _, answered, _ := parseUsageResponse([]byte(line)); answered {
			t.Errorf("%s: taken for the answer", line)
		}
	}
	r, _, err := parseUsageResponse([]byte(answer(`{"rate_limits":{"limits":[` +
		`{"kind":"session","group":"session","percent":5,"resets_at":"2026-11-22T15:00:00Z"},` +
		`{"kind":"monthly_cap","group":"monthly","percent":50,"resets_at":"2026-12-01T00:00:00Z"},` +
		`{"kind":"weekly_scoped","group":"weekly","percent":1,"resets_at":"2026-11-27T02:00:00Z","scope":null},` +
		`{"kind":"weekly_all","group":"weekly","percent":9,"resets_at":"not a time"}]}}`)))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, w := range r.Windows {
		ids = append(ids, w.ID)
	}
	if !slices.Equal(ids, []string{"five_hour", "monthly_cap"}) || r.Windows[0].DurationMins != 300 || r.Windows[1].DurationMins != 0 {
		t.Fatalf("windows = %+v", r.Windows)
	}
}

func TestWindowSlug(t *testing.T) {
	for in, want := range map[string]string{"Fable": "fable", "Opus 5.5": "opus_5_5", " Claude Design ": "claude_design", "Ünïcode": "n_code"} {
		if got := windowSlug(in); got != want {
			t.Errorf("windowSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeUsageCLI is an executable playing the CLI for QueryUsage: it writes
// its arguments, working folder, the folder's files, its priority and the
// request it reads to dir, and answers with output.
func fakeUsageCLI(t *testing.T, output string) (exe, dir string) {
	t.Helper()
	dir = t.TempDir()
	in := func(name string) string { return filepath.Join(dir, name) }
	exe = fakecli.Write(t, in("claude"), fakecli.Spec{
		Args: in("args"), Cwd: in("cwd"), Files: in("files"), Priority: in("priority"), Line: in("request"),
		Stdout: "Last login: noise\n" + output,
		// The CLI waits for more input; QueryUsage stops it.
		WaitEOF: true,
	})
	return exe, dir
}

// The query sends get_usage with skip_behaviors and no prompt, light (no
// MCP server, no hook, no session saved, never --bare, which does not read
// the login), at a low priority, in an empty folder of its own that is
// removed afterwards, and stops the CLI once it answered.
func TestQueryUsage(t *testing.T) {
	out, err := os.ReadFile(usageRecording)
	if err != nil {
		t.Fatal(err)
	}
	exe, dir := fakeUsageCLI(t, string(out))
	r, err := QueryUsage(context.Background(), UsageQueryOptions{Executable: exe, Shell: "/bin/sh", Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Windows) != 2 || r.Source != provider.SourceUsageQuery {
		t.Fatalf("report = %+v", r)
	}
	args := readLines(t, filepath.Join(dir, "args"))
	want := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--no-session-persistence", "--strict-mcp-config", "--settings", `{"disableAllHooks":true}`}
	if !slices.Equal(args, want) {
		t.Fatalf("args = %q, want %q", args, want)
	}
	if req := readLines(t, filepath.Join(dir, "request")); len(req) != 1 ||
		req[0] != `{"type":"control_request","request_id":"koecode-usage","request":{"subtype":"get_usage","skip_behaviors":true}}` {
		t.Fatalf("request = %q", req)
	}
	if files := readLines(t, filepath.Join(dir, "files")); len(files) != 0 {
		t.Fatalf("the folder held %q, want it empty", files)
	}
	if p := readLines(t, filepath.Join(dir, "priority")); !slices.Equal(p, []string{"low"}) {
		t.Fatalf("the CLI ran at priority %q, want low", p)
	}
	cwd := readLines(t, filepath.Join(dir, "cwd"))
	if len(cwd) != 1 || !strings.Contains(filepath.Base(cwd[0]), "koecode-usage-") {
		t.Fatalf("cwd = %q", cwd)
	}
	if _, err := os.Stat(cwd[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the folder %s was left: %v", cwd[0], err)
	}
}

// The recording of `claude -p /usage` with Claude Code 2.1.330 (its
// account's figures replaced): no model, no turn, no token; the same
// windows as get_usage's.
func TestUsageCommandRecording(t *testing.T) {
	out, err := os.ReadFile(usageCommandRecording)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"model":"<synthetic>"`, `"num_turns":0`, `"total_cost_usd":0`, `"input_tokens":0`, `"output_tokens":0`, `"local_command":"usage"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the recording lacks %s", want)
		}
	}
	r, err := parseUsageOutput(out)
	if err != nil {
		t.Fatal(err)
	}
	get, err := os.ReadFile(usageRecording)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := parseUsageResponse(get)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Windows) != len(g.Windows) || r.Source != provider.SourceUsageQuery {
		t.Fatalf("report = %+v, want get_usage's %+v", r, g)
	}
	for i, w := range r.Windows {
		if v := g.Windows[i]; w.ID != v.ID || *w.UsedPercent != *v.UsedPercent || !w.ResetsAt.Equal(v.ResetsAt) || w.Model != v.Model {
			t.Errorf("window %d = %+v, want %+v", i, w, v)
		}
	}
}

// No figures is ErrNoUsage: the CLI could not fetch them (rate_limits
// null), a server with no rows, or no usage_report at all.
func TestParseUsageOutput(t *testing.T) {
	for name, out := range map[string]string{
		"null":      `{"type":"assistant","usage_report":{"session":{},"rate_limits":null}}`,
		"no rows":   `{"type":"assistant","usage_report":{"rate_limits":{"limits":[]}}}`,
		"no report": `{"type":"result","subtype":"success","num_turns":0}`,
		"empty":     ``,
	} {
		if _, err := parseUsageOutput([]byte(out)); !errors.Is(err, ErrNoUsage) {
			t.Errorf("%s: err = %v, want ErrNoUsage", name, err)
		}
	}
	r, err := parseUsageOutput([]byte("Last login: noise\n" + `{"type":"assistant","usage_report":{"rate_limits":{"limits":[` +
		`{"kind":"session","group":"session","percent":5,"resets_at":"2026-11-22T15:00:00Z"}]}}}`))
	if err != nil || len(r.Windows) != 1 || r.Windows[0].ID != "five_hour" {
		t.Fatalf("report = %+v, %v", r, err)
	}
}

// fallbackCLI plays a CLI whose get_usage answers getUsage (nothing: it
// ends without answering), whose version is version and whose /usage
// prints the recording. It writes each run (get_usage, version, usage) to
// dir/calls, and the arguments and priority of /usage's run.
func fallbackCLI(t *testing.T, getUsage, version string) (exe, dir string) {
	t.Helper()
	dir = t.TempDir()
	in := func(name string) string { return filepath.Join(dir, name) }
	usage, err := os.ReadFile(usageCommandRecording)
	if err != nil {
		t.Fatal(err)
	}
	exe = fakecli.Write(t, in("claude"), fakecli.Spec{
		Cases: []fakecli.Case{
			{Prefix: []string{"--version"}, Spec: fakecli.Spec{Runs: in("calls"), Mark: "version", Stdout: version + " (Claude Code)\n"}},
			{Prefix: []string{"-p", "/usage"}, Spec: fakecli.Spec{Runs: in("calls"), Mark: "usage", Args: in("args"), Priority: in("priority"), Stdout: string(usage)}},
		},
		Runs: in("calls"), Mark: "get_usage", Line: in("request"), Stdout: getUsage,
	})
	return exe, dir
}

// When get_usage fails (a CLI that does not know it, or one that ends
// without answering), the query asks /usage, light and at a low priority,
// and says why; an answer with no figures is final; a CLI older than the
// /usage measured is not given it.
func TestQueryUsageFallback(t *testing.T) {
	unsupported := `{"type":"control_response","response":{"subtype":"error","request_id":"koecode-usage","error":"Unsupported control request subtype: get_usage"}}` + "\n"
	noFigures := `{"type":"control_response","response":{"subtype":"success","request_id":"koecode-usage","response":{"rate_limits_available":false,"rate_limits":null}}}` + "\n"
	for _, c := range []struct {
		name, getUsage, version string
		calls                   []string
		fallback                bool
		err                     error
	}{
		{"unsupported", unsupported, "2.1.330", []string{"get_usage", "version", "usage"}, true, nil},
		{"no answer", `{"type":"system","subtype":"init"}` + "\n", "2.1.330", []string{"get_usage", "version", "usage"}, true, nil},
		{"no figures", noFigures, "2.1.330", []string{"get_usage"}, false, ErrNoUsage},
		{"too old", unsupported, "2.1.329", []string{"get_usage", "version"}, true, ErrUsageCommandUnsupported},
	} {
		t.Run(c.name, func(t *testing.T) {
			exe, dir := fallbackCLI(t, c.getUsage, c.version)
			var why []error
			r, err := QueryUsage(context.Background(), UsageQueryOptions{Executable: exe, Shell: "/bin/sh", Timeout: 10 * time.Second,
				Fallback: func(err error) { why = append(why, err) }})
			if calls := readLines(t, filepath.Join(dir, "calls")); !slices.Equal(calls, c.calls) {
				t.Fatalf("runs = %q, want %q", calls, c.calls)
			}
			if (len(why) == 1) != c.fallback || len(why) > 1 {
				t.Fatalf("fallback heard %v, want it %v", why, c.fallback)
			}
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatalf("err = %v, want %v", err, c.err)
				}
				return
			}
			if err != nil || len(r.Windows) != 2 || r.Source != provider.SourceUsageQuery {
				t.Fatalf("report = %+v, %v", r, err)
			}
			want := []string{"-p", "/usage", "--output-format", "stream-json", "--verbose", "--no-session-persistence", "--strict-mcp-config", "--settings", `{"disableAllHooks":true}`}
			if args := readLines(t, filepath.Join(dir, "args")); !slices.Equal(args, want) {
				t.Fatalf("args = %q, want %q", args, want)
			}
			if p := readLines(t, filepath.Join(dir, "priority")); !slices.Equal(p, []string{"low"}) {
				t.Fatalf("/usage ran at priority %q, want low", p)
			}
		})
	}
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.TrimRight(string(b), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
