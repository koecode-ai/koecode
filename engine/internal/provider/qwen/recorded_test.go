// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeqwen/recordings"
	"koecode.ai/engine/internal/testutil/fakeqwen/script"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/enginetest"
)

// The session against what the real CLI sent (package recordings: Qwen
// Code with the scripted model, recordings.Version): fakeqwen replays a
// recording in the session's terminal as the engine runs the CLI (its
// hooks to the engine's hook server, its dual output into the session's
// FIFO, its input file read as the CLI reads it), while the test drives
// the session as the recorder drove the CLI: prompts by SendPrompt,
// answers by AnswerPermission, the cancel by Cancel, and what the person
// did in the terminal (an answer's Enter, the recorder's /quit) typed into
// it. The replay types nothing of its own: it waits for what the
// recorder's side wrote and ends (exit 3) on anything else.
//
// Every event the session gave, normalized (providertest.RecordedEvents),
// is pinned in testdata/golden/recorded-<name>.events.golden: rewrite the
// files (testutil.EnvUpdateGolden) only for a change of behaviour meant as
// such. The session follows three channels the CLI does not wait on
// besides its hooks: the dual output, the OSC reports and its terminal.
// Replayed at full speed, a line of those may reach the session before or
// after the next hook, and the events change from run to run; so the
// replay waits goldenPace after a run of such lines (script.EnvReplayPace)
// and the session has read them before the CLI goes on.

// goldenPace is the wait of the replay after a line the CLI does not wait
// on: well over the reading of a dual output line or a report.
const goldenPace = 300 * time.Millisecond

// eventsQuiet is how long the session must give no event, after the
// replay ended, for its events to be complete.
const eventsQuiet = time.Second

// recordedWait is how long a replayed event may take.
const recordedWait = 15 * time.Second

// recordedRun is one recorded test: the session (or the sessions, for a
// resume) on fakeqwen, its events, the fake's log.
type recordedRun struct {
	t   *testing.T
	rig *providertest.Rig
	p   *Provider
	d   *providertest.Driver
	// agent is the running session's terminal.
	agent *term.Terminal
	log   string
	home  string
	rec   *recordings.Recording
	// opened counts the sessions opened, each with its own engine id.
	opened int
}

// recordedLaunch is how a recorded test launches the CLI.
type recordedLaunch struct {
	// mode is the session's permission mode (the recording's
	// --approval-mode).
	mode koewire.PermissionMode
	// mcp gives the session the koecode MCP server (--mcp-config).
	mcp bool
	// drop are arguments of the engine's launch taken out before the CLI
	// gets them, for a recording made with a launch the engine never
	// makes (fakeqwen takes them out: script.EnvDropArgs).
	drop []string
	env  []string
}

// launches are the recordings whose launch is not the default one.
var launches = map[string]recordedLaunch{
	// The engine always excludes Qwen Code's own question tool, and the
	// fake refuses a launch that excludes the tool its recording asks for:
	// the CLI is launched without the exclusion, as the recorder did, to
	// pin what the session would make of such a request.
	"question": {drop: []string{"--exclude-tools", questionTool}},
	// list_tasks only reads: the engine allows it (--allowed-tools,
	// KoeCodeNoAskTools), so the CLI never asks for it (mcp_allowed).
	// The recorder did not allow it, to record the request of an MCP tool
	// that asks: the CLI is launched without that one allowance.
	"mcp":         {mcp: true, drop: []string{listTasks}},
	"mcp_allowed": {mcp: true},
	"inturn":      {mode: koewire.PermissionModeBypassPermissions},
}

// listTasks is the KoeCode tool the mcp recordings call.
const listTasks = provider.KoeCodeToolPrefix + "list_tasks"

// startRecorded makes the provider of a recorded test of recording name,
// with env added to the fake's, and opens nothing yet.
func startRecorded(t *testing.T, name string, env ...string) *recordedRun {
	t.Helper()
	rec, err := recordings.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	l := launches[name]
	exe := script.Build(t)
	if len(l.drop) > 0 {
		drop, _ := json.Marshal(l.drop)
		env = append(env, script.EnvDropArgs+"="+string(drop))
	}
	log := filepath.Join(t.TempDir(), "fake.log")
	t.Cleanup(func() {
		if t.Failed() {
			b, _ := os.ReadFile(log)
			t.Logf("fakeqwen log:\n%s", b)
		}
	})
	server := hooktest.StartServer(t)
	home := t.TempDir()
	p := New(Options{Executable: exe, Shell: "/bin/sh", Typing: fastTyping(),
		Server: func() (*tuihooks.HookServer, error) { return server, nil },
		Env: slices.Concat(enginetest.HomeEnv(home), []string{script.EnvRecording + "=" + name, script.EnvInputPoll + "=20ms",
			script.EnvLog + "=" + log, defaultsVar + "=" + filepath.Join(t.TempDir(), "none.json")}, l.env, env)})
	r := &recordedRun{t: t, rig: providertest.NewRig(t), p: p, log: log, home: home, rec: rec}
	if slices.ContainsFunc(rec.Lines, func(l recordings.Line) bool { return l.Transport == recordings.TransportACP }) {
		p.opts.History = acpHistory(t, name, log)
	}
	return r
}

// open opens a session of the run, resuming conversation resume when
// not empty, starts the CLI in its terminal and waits for its start.
func (r *recordedRun) open(resume string) *session {
	r.t.Helper()
	r.opened++
	l := launches[r.rec.Meta.Name]
	cfg := provider.SessionConfig{PermissionMode: l.mode, AgentSessionID: resume}
	if l.mcp {
		cfg.KoeCodeMCP = &provider.MCPServer{Command: "/bin/koecode-mcp", Env: map[string]string{"KOECODE_MCP": "1"}}
	}
	id := "s" + string(rune('0'+r.opened))
	ps, err := r.rig.Open(r.p, nil, id, cfg)
	if err != nil {
		r.t.Fatal(err)
	}
	s := ps.(*session)
	if r.d == nil {
		r.d = providertest.NewDriver(r.t, s, r.rig.Cwd, recordedWait)
	} else {
		r.d.S = s
		r.d.Follow(s)
	}
	r.agent = r.rig.StartAgent(s, id, "")
	s.Attach(r.agent)
	r.d.Next(provider.EvStarted)
	return s
}

// replayed waits until the fake reached the rest of its n-th start.
func (r *recordedRun) replayed(n int) {
	r.t.Helper()
	testutil.Eventually(r.t, "the end of the replay", recordedWait, func() bool {
		b, _ := os.ReadFile(r.log)
		return bytes.Count(b, []byte("replay done")) >= n
	})
}

// quit is the recorder's /quit, typed into the terminal once the replay
// is at its rest: the CLI ends its conversation (SessionEnd, session_end)
// and exits; the session ends with it.
func (r *recordedRun) quit() {
	r.t.Helper()
	r.replayed(r.opened)
	if err := r.agent.Write([]byte(quitKeys(r.rec))); err != nil {
		r.t.Fatal(err)
	}
	select {
	case <-r.agent.Done():
	case <-time.After(recordedWait):
		r.t.Fatal("the CLI did not exit after /quit")
	}
	if code := r.agent.ExitCode(); code != 0 {
		r.t.Fatalf("the CLI exited %d", code)
	}
}

// quitKeys are the keys of the recorder's first /quit.
func quitKeys(rec *recordings.Recording) string {
	var keys string
	for _, l := range rec.Lines {
		if l.Kind == recordings.KindKeys && l.Action == recordings.ActionCommand {
			keys += l.Keys
		} else if keys != "" {
			break
		}
	}
	return keys
}

// typed types keys into the terminal as the person would.
func (r *recordedRun) typed(keys string) {
	r.t.Helper()
	if err := r.agent.Write([]byte(keys)); err != nil {
		r.t.Fatal(err)
	}
}

// fakeLogged reports whether the fake's log holds s.
func (r *recordedRun) fakeLogged(s string) bool {
	b, _ := os.ReadFile(r.log)
	return bytes.Contains(b, []byte(s))
}

// recordedScenarios drive each recording as the recorder drove the CLI
// (recordings/record_test.go); each ends with the CLI's exit. What they
// return is added to the golden after the events (acp_load's history).
var recordedScenarios = map[string]func(r *recordedRun) string{
	"text": func(r *recordedRun) string {
		r.open("")
		from := r.d.Turn("[text] Say hello.")
		checkReplies(r, from, "Hello from the scripted model. This answer streams in pieces.")
		r.quit()
		return ""
	},
	"permission": func(r *recordedRun) string {
		r.open("")
		from := r.d.Mark()
		r.d.Prompt("[run] Create the marker file.")
		ev := r.d.Next(provider.EvPermissionRequested)
		if ev.Tool != "run_shell_command" || ev.ToolUseID == "" {
			r.t.Errorf("request %+v, want run_shell_command's with its call", ev)
		}
		r.d.Answer(ev, true, false)
		r.d.Next(provider.EvProcessingFinished)
		if !r.d.Ran(from, "run_shell_command") {
			r.t.Errorf("the command did not run: %s", r.d.Kinds())
		}
		r.quit()
		return ""
	},
	"permission_refused": func(r *recordedRun) string {
		r.open("")
		r.d.Prompt("[run] Create the marker file.")
		ev := r.d.Next(provider.EvPermissionRequested)
		r.d.Answer(ev, false, false)
		r.d.Next(provider.EvTurnInterrupted)
		r.quit()
		return ""
	},
	"permission_terminal": func(r *recordedRun) string {
		r.open("")
		r.d.Prompt("[run] Create the marker file.")
		ev := r.d.Next(provider.EvPermissionRequested)
		r.typed("\r")
		if res := r.d.Next(provider.EvPermissionResolved); res.ToolUseID != ev.ToolUseID || res.Resolution != provider.PermissionGranted {
			r.t.Errorf("resolved %+v, want %s granted", res, ev.ToolUseID)
		}
		r.d.Next(provider.EvProcessingFinished)
		r.quit()
		return ""
	},
	"permission_late": func(r *recordedRun) string {
		r.open("")
		r.d.Prompt("[run] Create the marker file.")
		ev := r.d.Next(provider.EvPermissionRequested)
		r.typed("\r")
		r.d.Next(provider.EvPermissionResolved)
		// The recorder's late answer: the terminal answered first, so the
		// engine refuses it and writes nothing.
		err := r.d.S.AnswerPermission(testutil.Context(r.t, recordedWait), provider.PermissionAnswer{ToolUseID: ev.ToolUseID, Granted: true})
		if !errors.Is(err, provider.ErrNotPending) {
			r.t.Errorf("late answer: %v, want ErrNotPending", err)
		}
		r.d.Next(provider.EvProcessingFinished)
		r.quit()
		if r.fakeLogged("late answer") || r.fakeLogged("input after the recording") {
			r.t.Error("the late answer was written to the input file")
		}
		return ""
	},
	"question": func(r *recordedRun) string {
		r.open("")
		r.d.Prompt("[question] Ask me for a color.")
		ev := r.d.Next(provider.EvPermissionRequested)
		if ev.Tool != questionTool {
			r.t.Errorf("request %+v, want %s's", ev, questionTool)
		}
		r.d.Answer(ev, true, false)
		r.d.Next(provider.EvProcessingFinished)
		r.quit()
		return ""
	},
	"cancel": func(r *recordedRun) string {
		r.open("")
		r.d.Prompt("[slow] Count.")
		r.d.Next(provider.EvProcessingStarted)
		if err := r.d.S.Cancel(testutil.Context(r.t, recordedWait)); err != nil {
			r.t.Fatal(err)
		}
		r.d.Next(provider.EvTurnInterrupted)
		r.quit()
		return ""
	},
	"failed": func(r *recordedRun) string {
		r.open("")
		from := r.d.Mark()
		r.d.Prompt("[fail] Fail.")
		r.d.Next(provider.EvProcessingFinished)
		var evs []provider.Event
		for _, k := range []provider.EventKind{provider.EvFailed, provider.EvProcessingFinished} {
			evs = append(evs, r.d.Since(from, k)...)
		}
		providertest.CheckFailedTurn(r.t, evs, "")
		r.quit()
		return ""
	},
	"clear": func(r *recordedRun) string {
		s := r.open("")
		first := s.AgentSessionID()
		r.d.Turn("[text] Say hello.")
		r.d.Prompt("/clear")
		if ended := r.d.Next(provider.EvEnded); !ended.Restart || ended.Reason != "clear" {
			r.t.Errorf("end %+v, want a restart for clear", ended)
		}
		if started := r.d.Next(provider.EvStarted); started.AgentSessionID == "" || started.AgentSessionID == first {
			r.t.Errorf("new conversation %q after %q", started.AgentSessionID, first)
		}
		from := r.d.Turn("[text] Say hello again.")
		checkReplies(r, from, "Hello from the scripted model. This answer streams in pieces.")
		r.quit()
		return ""
	},
	"resume": func(r *recordedRun) string {
		s := r.open("")
		conversation := s.AgentSessionID()
		r.d.Turn("[text] Say hello.")
		r.quit()
		s = r.open(conversation)
		if got := s.AgentSessionID(); got != conversation {
			r.t.Errorf("resumed %q, want %q", got, conversation)
		}
		r.d.Turn("[text] Say hello again.")
		r.quit()
		return ""
	},
	"mcp": func(r *recordedRun) string {
		r.open("")
		from := r.d.Mark()
		r.d.Prompt("[mcp] List the tasks.")
		ev := r.d.Next(provider.EvPermissionRequested)
		if ev.Tool != listTasks {
			r.t.Errorf("request %+v, want %s's", ev, listTasks)
		}
		r.d.Answer(ev, true, false)
		r.d.Next(provider.EvProcessingFinished)
		if !r.d.Ran(from, listTasks) {
			r.t.Errorf("list_tasks did not run: %s", r.d.Kinds())
		}
		r.quit()
		return ""
	},
	"mcp_allowed": func(r *recordedRun) string {
		r.open("")
		from := r.d.Turn("[mcp] List the tasks.")
		if !r.d.Ran(from, listTasks) || len(r.d.Since(from, provider.EvPermissionRequested)) != 0 {
			r.t.Errorf("list_tasks did not run without asking: %s", r.d.Kinds())
		}
		r.quit()
		return ""
	},
	"subagent": func(r *recordedRun) string {
		r.open("")
		r.d.Prompt("[agent] Ask a subagent to create the marker file.")
		ev := r.d.Next(provider.EvPermissionRequested)
		r.d.Answer(ev, true, false)
		started := r.d.Next(provider.EvSubagentStarted)
		if stopped := r.d.Next(provider.EvSubagentStopped); stopped.SubagentID != started.SubagentID {
			r.t.Errorf("subagent %s stopped, want %s", stopped.SubagentID, started.SubagentID)
		}
		r.d.Next(provider.EvBackgroundTurnStarted)
		r.quit()
		return ""
	},
	"inturn": func(r *recordedRun) string {
		r.open("")
		r.d.Prompt("[run] Create the marker file.")
		r.d.Next(provider.EvProcessingStarted)
		sent := make(chan error, 1)
		go func() {
			sent <- r.d.S.(provider.InTurnSender).SendInTurn(testutil.Context(r.t, recordedWait),
				provider.Prompt{Text: "A message from the user, sent while you work: also say bye."}, func() error { return nil })
		}()
		r.d.Next(provider.EvPromptAbsorbed)
		if err := <-sent; err != nil {
			r.t.Errorf("in-turn message: %v", err)
		}
		r.d.Next(provider.EvProcessingFinished)
		r.quit()
		return ""
	},
	"acp_load": func(r *recordedRun) string {
		s := r.open("")
		conversation := s.AgentSessionID()
		r.d.Turn("[text] Say hello.")
		r.quit()
		return history(r, conversation)
	},
	"acp_to_tui": func(r *recordedRun) string {
		// The conversation made over ACP, resumed in the terminal.
		r.open(ids.UUID())
		from := r.d.Turn("[text] Say hello again.")
		checkReplies(r, from, "Hello from the scripted model. This answer streams in pieces.")
		r.quit()
		return ""
	},
}

// paths are the folders of this run (providertest.RunPaths), with the
// CLI's folder for the project (its name is made of the project's path;
// the folder of the first conversation's transcript, chats/) and the
// CLI's home first.
func (r *recordedRun) paths(evs []provider.Event) [][2]string {
	var first [][2]string
	for _, ev := range evs {
		if ev.Kind == provider.EvStarted && ev.TranscriptPath != "" {
			first = append(first, [2]string{parent(parent(ev.TranscriptPath)), "{{project}}"})
			break
		}
	}
	return providertest.RunPaths(r.t, r.d.Work, append(first, [2]string{r.home, "{{home}}"})...)
}

// parent is the folder of path as the CLI wrote it, its separators kept:
// filepath.Dir would make them Windows' own, and a path the fake replays
// holds the recording's.
func parent(path string) string {
	return path[:max(strings.LastIndexAny(path, `/\`), 0)]
}

// render is evs and extra as the golden holds them: one line per event
// (providertest.RenderEvent), then extra, normalized.
func (r *recordedRun) render(evs []provider.Event, kinds map[provider.EventKind]string, extra string) string {
	var b strings.Builder
	for _, ev := range evs {
		b.WriteString(providertest.RenderEvent(ev, kinds) + "\n")
	}
	return providertest.NormalizeEvents(b.String()+extra, r.paths(evs))
}

// checkReplies checks the turn since from answered text, once.
func checkReplies(r *recordedRun, from int, text string) {
	r.t.Helper()
	var got []string
	for _, ev := range r.d.Since(from, provider.EvResponse) {
		got = append(got, ev.Text)
	}
	if len(got) != 1 || got[0] != text {
		r.t.Errorf("responses %q, want %q once", got, text)
	}
}

func TestRecordedEventsGolden(t *testing.T) {
	kinds := providertest.EventKindNames(t, filepath.Join("..", "provider.go"))
	for _, name := range recordings.Names() {
		run := recordedScenarios[name]
		t.Run(name, func(t *testing.T) {
			if run == nil {
				t.Fatalf("no test drives recording %s", name)
			}
			t.Parallel()
			r := startRecorded(t, name, script.EnvReplayPace+"="+goldenPace.String())
			extra := run(r)
			got := r.render(providertest.SettledEvents(t, r.d, eventsQuiet, recordedWait), kinds, extra)
			testutil.Golden(t, filepath.Join("testdata", "golden", "recorded-"+name+".events.golden"), got)
		})
	}
}

// TestRecordedLostStream: a dual output lost while the CLI runs
// (FAKEQWEN_DROP_STREAM) ends the session with agent_server_disconnected.
func TestRecordedLostStream(t *testing.T) {
	r := startRecorded(t, "text", script.EnvDropStream+"=1")
	r.open("")
	r.d.Turn("[text] Say hello.")
	r.replayed(1)
	failed := r.d.Next(provider.EvFailed)
	if failed.Error.Code != "agent_server_disconnected" {
		t.Errorf("failure %+v, want agent_server_disconnected", failed.Error)
	}
	select {
	case <-r.d.S.(*session).Done():
	case <-time.After(recordedWait):
		t.Fatal("the session did not end")
	}
}

// history reads conversation as the engine reads one it did not see live:
// through the provider's History, the reader builtin gives it, here the
// ACP provider's session/load on fakeqwen --acp replaying the recording's
// ACP start. It returns the items, one line each, for the golden.
func history(r *recordedRun, conversation string) string {
	r.t.Helper()
	items, err := r.p.History(testutil.Context(r.t, recordedWait), provider.SessionConfig{SessionID: "s1", AgentSessionID: conversation})
	if err != nil {
		r.t.Fatal(err)
	}
	var texts []string
	var b strings.Builder
	for _, it := range items {
		j, err := json.Marshal(it)
		if err != nil {
			r.t.Fatal(err)
		}
		b.WriteString("history " + string(itemKey.ReplaceAll(j, []byte("acp-{{key}}"))) + "\n")
		texts = append(texts, string(j))
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"[text] Say hello.", "Hello from the scripted model."} {
		if !strings.Contains(joined, want) {
			r.t.Errorf("history %s: no %q", joined, want)
		}
	}
	return b.String()
}

// itemKey is the key ACP's history gives a prompt's items, made of ids of
// this run.
var itemKey = regexp.MustCompile(`acp-[0-9a-f]{16}`)

// acpHistory is the reader builtin gives the provider: ACP's history of
// the conversation (provider.HistoryReader through a session opened only
// to read it), on fakeqwen --acp replaying recording name.
func acpHistory(t *testing.T, name, log string) HistoryFunc {
	exe := script.Build(t)
	rig := providertest.NewRig(t)
	p := acp.New(acp.Options{
		Agents: func(_ context.Context, id string) (acp.Agent, error) {
			return acp.Agent{ID: id, Name: Name, Command: exe, Args: []string{"--acp"}}, nil
		},
		Shell: "/bin/sh",
		Env:   append(enginetest.HomeEnv(t.TempDir()), script.EnvRecording+"="+name, script.EnvLog+"="+log),
	})
	t.Cleanup(func() { _ = p.Close() })
	return func(ctx context.Context, cfg provider.SessionConfig) ([]koewire.ChatItem, error) {
		cfg.Agent, cfg.HistoryOnly, cfg.Cwd = "qwen", true, rig.Cwd
		s, err := rig.Open(p, nil, "h-"+cfg.SessionID, cfg)
		if err != nil {
			return nil, err
		}
		defer s.Close()
		return s.History(ctx)
	}
}
