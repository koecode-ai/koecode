// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// promptSession is a plan agent's session whose turn runs inside
// SendPrompt: it starts and finishes the turn, then holds the prompt call
// until its context ends (a POST whose response comes after the turn, as a
// server's may under load), unless refuse is set, when the call
// fails at once. A turn, when set, is the events the turn sends instead of
// a reply.
type promptSession struct {
	events  chan provider.Event
	done    chan struct{}
	refuse  error
	turn    []provider.Event
	prompts chan string
	next    func() string
	// silent: after its turn's events the turn never ends, and the agent
	// says nothing more.
	silent bool
	closed sync.Once
}

func (s *promptSession) Launch() provider.Launch {
	return provider.Launch{Terminal: provider.TerminalNever}
}
func (s *promptSession) Attach(provider.PTY)           {}
func (s *promptSession) Done() <-chan struct{}         { return s.done }
func (s *promptSession) AgentSessionID() string        { return "thread" }
func (s *promptSession) Events() <-chan provider.Event { return s.events }
func (s *promptSession) AnswerPermission(context.Context, provider.PermissionAnswer) error {
	return nil
}
func (s *promptSession) AnswerQuestion(context.Context, provider.QuestionAnswer) error { return nil }
func (s *promptSession) Cancel(context.Context) error                                  { return nil }
func (s *promptSession) History(context.Context) ([]koewire.ChatItem, error)           { return nil, nil }

func (s *promptSession) SendPrompt(ctx context.Context, p provider.Prompt) error {
	if s.prompts != nil {
		s.prompts <- p.Text
	}
	if s.refuse != nil {
		return s.refuse
	}
	s.events <- provider.Event{Kind: provider.EvProcessingStarted}
	if s.turn == nil {
		s.events <- provider.Event{Kind: provider.EvResponse, Text: "Done."}
	}
	for _, ev := range s.turn {
		s.events <- ev
	}
	if !s.silent {
		s.events <- provider.Event{Kind: provider.EvProcessingFinished}
	}
	<-ctx.Done()
	return ctx.Err()
}

// Close gives the prompt call that the job's end cancelled time to
// return and be handled before the exit is read, as a slow close does.
func (s *promptSession) Close() error {
	time.Sleep(100 * time.Millisecond)
	s.closed.Do(func() { close(s.events) })
	return nil
}

type promptProvider struct{ sess *promptSession }

func (p promptProvider) Kind() koewire.AgentProvider                { return koewire.AgentProviderOpencode }
func (p promptProvider) Capabilities() []koewire.ProviderCapability { return nil }
func (p promptProvider) Close() error                               { return nil }
func (p promptProvider) Open(context.Context, provider.SessionConfig, provider.Host) (provider.Session, error) {
	return p.sess, nil
}

func runPromptJob(t *testing.T, s *promptSession) provider.PrintExit {
	t.Helper()
	return runPromptJobWith(t, s, "", 0)
}

// runPromptJobLogged is runPromptJob with the job's log in logFile.
func runPromptJobLogged(t *testing.T, s *promptSession, logFile string) provider.PrintExit {
	t.Helper()
	return runPromptJobWith(t, s, logFile, 0)
}

// runPromptJobWith is runPromptJob with the job's log in logFile and the
// core's stall limit (zero: its default).
func runPromptJobWith(t *testing.T, s *promptSession, logFile string, stall time.Duration) provider.PrintExit {
	t.Helper()
	r := NewPrintRunner(PrintOptions{
		Provider:   promptProvider{s},
		Spawner:    func(string) (provider.Spawner, error) { return nil, nil },
		StateDir:   t.TempDir(),
		Check:      10 * time.Millisecond,
		StallLimit: stall,
	})
	exits := make(chan provider.PrintExit, 1)
	if err := r.Launch(provider.PrintJob{ID: "job-1", Dir: t.TempDir(), Prompt: "do it", NextPrompt: s.next, LogFile: logFile}, func(e provider.PrintExit) { exits <- e }); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-exits:
		return e
	case <-time.After(10 * time.Second):
		t.Fatal("the job did not end")
		return provider.PrintExit{}
	}
}

func TestPrintSameSessionReminder(t *testing.T) {
	s := &promptSession{events: make(chan provider.Event), prompts: make(chan string, 3)}
	messages := []string{"call finish_step", ""}
	s.next = func() string { m := messages[0]; messages = messages[1:]; return m }
	if exit := runPromptJob(t, s); exit.Failure != "" || len(s.prompts) != 2 || <-s.prompts != "do it" || <-s.prompts != "call finish_step" {
		t.Fatalf("unexpected turn sequence: %+v", exit)
	}
}

// A turn that ends before the prompt's call returns is the job's end, not
// its failure: the call the end cancelled says nothing about the prompt.
func TestPrintTurnEndsBeforePromptReturns(t *testing.T) {
	e := runPromptJob(t, &promptSession{events: make(chan provider.Event, 8), done: make(chan struct{})})
	if e.Failure != "" || e.ResultText != "Done." {
		t.Fatalf("exit %+v, want the reply and no failure", e)
	}
}

// The tokens a plan agent told are kept as it split them, beside their
// sum: a count one of its messages does not tell is not told of the run,
// and a message that tells none counts for nothing. An agent that tells no
// usage leaves none, which is not none spent.
func TestPrintKeepsTheTokensAsTheAgentSplitThem(t *testing.T) {
	usage := func(u provider.TokenUsage) provider.Event { return provider.Event{Kind: provider.EvUsage, Usage: &u} }
	e := runPromptJob(t, &promptSession{events: make(chan provider.Event, 8), done: make(chan struct{}), turn: []provider.Event{
		usage(provider.TokenUsage{Input: 10, Output: 5, CacheRead: 300, CacheCreate5m: 20, CacheCreate1h: 2, Model: "m"}),
		usage(provider.TokenUsage{Input: 1, Output: 2, Unknown: provider.CountCacheRead | provider.CountCacheWrite}),
		usage(provider.TokenUsage{Unknown: provider.CountsAll}),
		{Kind: provider.EvResponse, Text: "Done."},
	}})
	want := provider.PrintTokens{Input: 11, Output: 7, CacheRead: 300, CacheWrite: 22, Unknown: provider.CountCacheRead | provider.CountCacheWrite}
	if e.Tokens == nil || *e.Tokens != want || e.Usage.InputTokens != 333 || e.Usage.OutputTokens != 7 || e.Usage.Turns != 2 {
		t.Fatalf("tokens %+v with usage %+v, want %+v", e.Tokens, e.Usage, want)
	}
	if e := runPromptJob(t, &promptSession{events: make(chan provider.Event, 8), done: make(chan struct{})}); e.Tokens != nil {
		t.Fatalf("an agent that told no usage left tokens: %+v", e.Tokens)
	}
}

// An agent that falls silent after its own retry (EvRetrying) waits on
// its service: the stall that stops it is the retry's cause, held and not
// counted. Any event after the retry ends it: a silence after it is the
// agent's own.
func TestPrintStallAfterRetryIsItsCause(t *testing.T) {
	for _, c := range []struct {
		name  string
		turn  []provider.Event
		cause provider.ExternalCause
	}{
		{"network", []provider.Event{{Kind: provider.EvRetrying, External: provider.ExternalNetwork}}, provider.ExternalNetwork},
		{"service", []provider.Event{{Kind: provider.EvRetrying, External: provider.ExternalService}}, provider.ExternalService},
		{"output after it", []provider.Event{{Kind: provider.EvRetrying, External: provider.ExternalNetwork}, {Kind: provider.EvResponse, Text: "Working."}}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := runPromptJobWith(t, &promptSession{events: make(chan provider.Event, 8), done: make(chan struct{}), turn: c.turn, silent: true}, "", 50*time.Millisecond)
			if !strings.HasPrefix(e.Failure, "stalled") || e.Cause != c.cause || e.External != (c.cause != "") {
				t.Fatalf("exit %+v, want a stall of cause %q", e, c.cause)
			}
		})
	}
}

// A prompt the agent refuses while the job runs still fails it.
func TestPrintPromptRefused(t *testing.T) {
	e := runPromptJob(t, &promptSession{events: make(chan provider.Event, 8), done: make(chan struct{}), refuse: errors.New("refused")})
	if !strings.Contains(e.Failure, "did not take the prompt: refused") {
		t.Fatalf("exit %+v, want the prompt's failure", e)
	}
}

// A failure text, a command and a log line longer than their limits, with a
// character of several bytes across the cut, are cut by characters and
// keep their ellipsis (they were cut by bytes, leaving half a character).
func TestPrintClipsByCharacters(t *testing.T) {
	command := strings.Repeat("a", 299) + "é and more"
	reply := strings.Repeat("b", 1999) + "😀 and more"
	failure := strings.Repeat("c", 499) + "ñ and more"
	input, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "job.log")
	e := runPromptJobLogged(t, &promptSession{
		events: make(chan provider.Event, 8), done: make(chan struct{}),
		turn: []provider.Event{
			{Kind: provider.EvToolStarted, ToolUseID: "t1", Tool: "Bash", Input: input},
			{Kind: provider.EvToolFinished, ToolUseID: "t1"},
			{Kind: provider.EvResponse, Text: reply},
			{Kind: provider.EvFailed, Error: koewire.Text{Text: failure}},
		},
	}, log)
	if want := strings.Repeat("c", 499) + "ñ…"; e.Failure != want {
		t.Errorf("failure %q, want %q", e.Failure, want)
	}
	if want := strings.Repeat("a", 299) + "é…"; len(e.LastCommands) != 1 || e.LastCommands[0] != want {
		t.Errorf("last commands %q, want [%q]", e.LastCommands, want)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if want := strconv.Quote(strings.Repeat("b", 1999) + "😀…"); !strings.Contains(string(data), "text="+want+"\n") {
		t.Errorf("log %q has no line with text=%s", data, want)
	}
	if !utf8.Valid(data) {
		t.Errorf("log %q is not valid UTF-8", data)
	}
}

// cfgProvider is promptProvider that keeps the config it opened with.
type cfgProvider struct {
	promptProvider
	opened chan provider.SessionConfig
}

func (p cfgProvider) Open(ctx context.Context, cfg provider.SessionConfig, h provider.Host) (provider.Session, error) {
	p.opened <- cfg
	return p.promptProvider.Open(ctx, cfg, h)
}

// A plan agent's config, which the print runner builds, carries no MCP
// server: it sees its role's tools alone. The providers deliver what the
// config holds and decide nothing about plan agents.
func TestPrintAgentGetsNoMCPServers(t *testing.T) {
	p := cfgProvider{promptProvider{&promptSession{events: make(chan provider.Event, 8), done: make(chan struct{})}}, make(chan provider.SessionConfig, 1)}
	r := NewPrintRunner(PrintOptions{
		Provider: p,
		Spawner:  func(string) (provider.Spawner, error) { return nil, nil },
		StateDir: t.TempDir(),
		Check:    10 * time.Millisecond,
	})
	exits := make(chan provider.PrintExit, 1)
	if err := r.Launch(provider.PrintJob{ID: "job-1", Dir: t.TempDir(), Prompt: "do it"}, func(e provider.PrintExit) { exits <- e }); err != nil {
		t.Fatal(err)
	}
	cfg := <-p.opened
	if cfg.PlanAgent == nil || cfg.MCPServers != nil {
		t.Errorf("plan agent's config: PlanAgent %v, MCPServers %+v", cfg.PlanAgent, cfg.MCPServers)
	}
	<-exits
}

// A plan agent's config carries the job's environment (its build folder,
// its own TMPDIR) and the folders first in its PATH, which every agent's
// server then gets after the login shell (ServerEnv), as Claude Code's
// plan agents get them.
func TestPrintAgentGetsTheJobsEnvironment(t *testing.T) {
	p := cfgProvider{promptProvider{&promptSession{events: make(chan provider.Event, 8), done: make(chan struct{})}}, make(chan provider.SessionConfig, 1)}
	r := NewPrintRunner(PrintOptions{
		Provider: p,
		Spawner:  func(string) (provider.Spawner, error) { return nil, nil },
		StateDir: t.TempDir(),
		Check:    10 * time.Millisecond,
	})
	exits := make(chan provider.PrintExit, 1)
	job := provider.PrintJob{ID: "job-1", Dir: t.TempDir(), Prompt: "do it", Env: []string{"KOECODE_BUILD_DIR=/build/wt", "TMPDIR=/tmp/kc-job/"}, PathPrepend: []string{"/build/bin"}}
	if err := r.Launch(job, func(e provider.PrintExit) { exits <- e }); err != nil {
		t.Fatal(err)
	}
	cfg := <-p.opened
	if !slices.Equal(cfg.Env, job.Env) || !slices.Equal(cfg.PathPrepend, job.PathPrepend) {
		t.Errorf("plan agent's config: Env %q, PathPrepend %q", cfg.Env, cfg.PathPrepend)
	}
	<-exits
}
