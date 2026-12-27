// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// Session is a provider.Session of an agent described by a Profile: the
// agent's own terminal interface runs in the session's PTY and reports
// through hooks (the route) and OSC 7501 reports (Status). It holds what
// every such session shares: its events (Queue, with the hold on its
// start), its keyboard, its open calls and requests, the translation of
// its hooks, its turns by prompt_id, its final reply and the in-turn slot.
// What the agent does beyond them (its screen, its transcript, its own
// commands) is its Extension's, which the session asks at fixed points.
type Session struct {
	Profile *Profile
	Config  provider.SessionConfig
	// Host is the engine's provider.Host: the provenance of prompts the
	// running turn took, and of the in-turn messages.
	Host  provider.Host
	Route *HookRoute
	// Spec is the agent's command (Profile.Launch).
	Spec  term.Spec
	Queue *EventQueue

	Keyboard *Keyboard
	// Requests are the open tool calls and the agent's permission
	// requests, paired as the profile says.
	Requests   *Requests
	Translator *Translator
	// Status is what the agent reported of its state (ProgramStatus).
	Status ProgramStatus
	// Reply is what the running turn's replies are, so its Stop emits the
	// final one the reply channel has not given yet (FinalReply).
	Reply FinalReply
	// Turns are the main thread's turns by the prompt_id of their hooks
	// (PromptTurns, promptOfATurn).
	Turns PromptTurns
	// Gate is whether the main thread runs a turn, for the channels the
	// core drives itself (TurnGate).
	Gate TurnGate

	ext Extension
	log *slog.Logger
	// stream is the agent's stream (SessionFiles.Stream), nil when its
	// profile has none.
	stream *StreamPipe
	// closed: Close was called; the stream's end is no news then.
	closed atomic.Bool
	// input is the agent's input file (ChannelInputFile), nil when its
	// profile has none.
	input *InputFile
	// inTurn is the engine's message waiting for the turn's next safe
	// point (SendInTurn).
	inTurn InTurnSlot

	// now is the clock of the cancel key's repeats (TurnGate.cancel).
	now func() time.Time

	// done is closed once the agent's process ended (Done).
	done     chan struct{}
	doneOnce sync.Once
}

// Extension is what an agent's provider does around the session's own
// handling: its hooks beyond the shared ones, its channels where the
// profile says they are its own, and what it reads besides the hooks. One
// extension is made per session: it holds that session's state. Each
// method is called on the goroutine of what it is about (a hook's, a
// report's, the engine's call).
type Extension interface {
	// BeforeHook acts on an accepted hook before the session follows its
	// requests and translates it, and reports false when the hook gives no
	// events (the extension handled it).
	BeforeHook(ev HookEvent) bool
	// Translated acts on an event the hook ev gives, before it is emitted;
	// it may name it (its MessageID).
	Translated(ev HookEvent, pe *provider.Event)
	// AfterHook acts on a hook once its events were emitted (not on one
	// BeforeHook handled).
	AfterHook(ev HookEvent)
	// TurnEnding acts on an end of the main thread's turn, or a
	// subagent's, whatever signal said it (EndTurn), before the session
	// takes its prompt_id for ended: what the turn showed closes, and the
	// reply channel is read up to date.
	TurnEnding()
	// StatusReported acts on a report of the agent's state, once the
	// adapter (ProgramStatus) took it for the agent's own and the requests
	// took what it says of them (OnProgramStatus).
	StatusReported(r StatusReport)
	// OwnAsking reports whether the agent asks the user something that is
	// neither one of the session's requests nor in its reports
	// (Session.Asking). It must not wait for the keyboard.
	OwnAsking() bool
	// Attached is told the agent's terminal, each time the engine starts
	// it.
	Attached(pty provider.PTY)
	// TypePrompt types a prompt into the agent's terminal when the agent
	// takes input (Profile.Prompt ChannelTerminal): only the extension can
	// tell when it does (from dialogs it reads on the agent's screen).
	TypePrompt(ctx context.Context, p provider.Prompt) error
	// CancelTurn cancels the turn once the session's keyboard stopped a
	// prompt being typed, or found none (stopped).
	CancelTurn(ctx context.Context, stopped bool) error
	// ReadHistory is the conversation so far (provider.Session.History),
	// from the agent's own reader.
	ReadHistory(ctx context.Context) ([]koewire.ChatItem, error)
	// Closing ends what the extension watches, when the session closes.
	Closing()
}

// StreamExtension is the extension of an agent whose profile has a stream
// (SessionFiles.Stream): it is told what the stream gives (StreamHandler),
// on the stream's goroutine, in its order, until the session closes. A
// stream lost while the agent runs (StreamLost) leaves the engine unable
// to follow it: the extension ends the session (Disconnected).
type StreamExtension interface {
	Extension
	StreamStarted(start StreamStart)
	StreamLine(line StreamLine)
	StreamEnded(end StreamEnd, err error)
}

// SessionOptions are what the provider gives a session beyond its
// profile and configuration.
type SessionOptions struct {
	// Keyboard types into the agent's terminal; nil: one with the default
	// timing and no box read from the screen.
	Keyboard *Keyboard
	// Logger gets the session's warnings; nil logs nothing.
	Logger *slog.Logger
	// Extension is the agent's own handling; nil has none.
	Extension Extension
}

// ErrNoChannel is the answer of a session to what its agent cannot be
// reached for.
var ErrNoChannel = errors.New("tuihooks: the agent cannot be reached for this")

// NewSession is a session of cfg with the profile's values, before its
// hook route and command (Start).
func NewSession(profile *Profile, cfg provider.SessionConfig, opts SessionOptions) *Session {
	s := &Session{Profile: profile, Config: cfg, Queue: NewEventQueue(), Keyboard: opts.Keyboard,
		Translator: profile.Translator(cfg.Cwd), ext: opts.Extension, log: opts.Logger, now: time.Now, done: make(chan struct{})}
	if s.Keyboard == nil {
		s.Keyboard = NewKeyboard(DefaultTyping, nil)
	}
	if s.ext == nil {
		s.ext = NoExtension{}
	}
	s.Reply.Clean = profile.CleanReply
	s.Status.App, s.Status.AtRest = profile.App, profile.AtRest
	s.Requests = NewRequests(RequestsConfig{Log: opts.Logger, UnpairedPrefix: profile.UnpairedPrefix, Pairing: profile.Requests,
		QuestionTool: profile.Answers.QuestionTool})
	s.Keyboard.asking = s.Asking
	return s
}

// Asking reports whether the agent asks the user something in its
// terminal, by its own signals: a request is open (Requests), its last
// report says it is blocked (ProgramStatus), or its extension knows of
// something else (Extension.OwnAsking). No key of a prompt is typed meanwhile
// (Keyboard.TypeText): it would answer. A call that started and asked
// nothing is not one: most ask nothing, and run for long.
func (s *Session) Asking() bool {
	return s.Requests.Open() || s.Status.Blocked() || s.ext.OwnAsking()
}

// RouteConfig is the session's hook route (Start), for the agent's
// conversation agentSessionID ("" takes the first SessionStart's), with
// the profile's restart rule and answers and the extension's side paths.
func (s *Session) RouteConfig(agentSessionID string, side map[string]SideHandler) HookRouteConfig {
	sink := s.OnHook
	// A log-backed agent can drain its records before passing the hook
	// to OnHook (in particular, before Stop ends the turn).
	if ext, ok := s.ext.(interface{ ReceiveHook(HookEvent) }); ok {
		sink = ext.ReceiveHook
	}
	return s.Profile.Route(HookRouteConfig{
		SessionID:      s.Config.SessionID,
		AgentSessionID: agentSessionID,
		Cwd:            s.Config.Cwd,
		Host:           s.Host,
		Sink:           sink,
		Side:           side,
		InTurn:         s.TakeInTurn,
		Queued:         s.promptQueued,
	})
}

// Start registers the session's hook route on server, for the agent's
// conversation agentSessionID ("" takes the first SessionStart's), with
// the profile's restart rule and answers and the extension's side paths;
// writes the hook file hooks composes for the route's URL (HookInstall);
// and builds the agent's command through the profile's Launch, given in
// with the file's path and those of the session's other files (openFiles).
// When a step fails nothing is kept: the route is unregistered, the hook
// file and the session's files removed and the events closed, since the
// session never runs.
func (s *Session) Start(server *HookServer, agentSessionID string, side map[string]SideHandler,
	hooks func(url string) ([]byte, error), in LaunchInput) error {
	route, err := server.Register(s.RouteConfig(agentSessionID, side))
	if err != nil {
		s.Queue.Close()
		return err
	}
	data, err := hooks(route.URL())
	if err == nil {
		in.HookFile, err = s.Profile.Hooks.Write(s.Config.StateDir, s.Config.SessionID, data)
	}
	if err == nil {
		err = s.openFiles(&in)
	}
	if err == nil {
		in.Config = s.Config
		s.Spec, err = s.Profile.Launch(in)
	}
	if err != nil {
		route.Unregister()
		s.closeFiles()
		if in.HookFile != "" {
			_ = s.Profile.Hooks.Remove(s.Config.StateDir, s.Config.SessionID)
		}
		s.Queue.Close()
		return err
	}
	s.Route = route
	s.readStream()
	return nil
}

// openFiles makes the session's files for the agent (SessionFiles) in its
// folder, beside its hook file, and names them in in: the stream's FIFO
// when the profile has one, and the input file when a prompt or an answer
// goes there.
func (s *Session) openFiles(in *LaunchInput) error {
	p := s.Profile
	if p.Files.Stream != "" {
		if _, ok := s.ext.(StreamExtension); !ok {
			return errors.New("tuihooks: the agent's stream has no reader (StreamExtension)")
		}
		path, err := s.sessionFile(p.Files.Stream)
		if err != nil {
			return err
		}
		if s.stream, err = OpenStreamPipe(path); err != nil {
			return err
		}
		in.StreamFile = s.stream.Path()
	}
	if p.Prompt != ChannelInputFile && p.Permission != ChannelInputFile {
		return nil
	}
	path, err := s.sessionFile(p.Files.Input)
	if err != nil {
		return err
	}
	if s.input, err = CreateInputFile(path, p.Input); err != nil {
		return err
	}
	in.InputFile = s.input.Path()
	return nil
}

// readStream reads the agent's stream, if it has one, on its own
// goroutine until its end, handing what it gives to the extension; a line
// not read is logged. Once the session closes, nothing more is handed.
func (s *Session) readStream() {
	if s.stream == nil {
		return
	}
	ext := s.ext.(StreamExtension)
	running := func() bool {
		select {
		case <-s.done:
			return false
		default:
			return true
		}
	}
	go ReadStream(s.stream, StreamConfig{Running: running}, StreamHandler{
		Start: func(st StreamStart) {
			if !s.closed.Load() {
				ext.StreamStarted(st)
			}
		},
		Line: func(l StreamLine) {
			if !s.closed.Load() {
				ext.StreamLine(l)
			}
		},
		Skipped: func(err error) {
			if s.log != nil {
				s.log.Warn("tuihooks: a line of the agent's stream was skipped", "session", s.Config.SessionID, "err", err)
			}
		},
		End: func(end StreamEnd, err error) {
			if !s.closed.Load() {
				ext.StreamEnded(end, err)
			}
		},
	})
}

// Disconnected ends the session when the engine can no longer follow its
// agent while the agent runs (its stream lost), as agentkit's policy for
// a lost connection: the turn ends (EndTurn: the reply channel is read up
// to date), every open request closes, failure (agent_server_disconnected,
// named by the agent's provider) is reported, then the turn's end when one
// ran or was asked for, and Done closes: the engine stops the session,
// and reopening it resumes the conversation.
func (s *Session) Disconnected(failure provider.Event) {
	running := s.Gate.Running()
	s.EndTurn("", "")
	s.Resolved(nil, provider.PermissionClosed, s.Requests.CloseAll(true))
	s.Queue.ReleaseStart()
	failure.Time = time.Now()
	if failure.AgentSessionID == "" && s.Route != nil {
		failure.AgentSessionID = s.AgentSessionID()
	}
	s.Queue.Push(failure)
	if running {
		s.Queue.Push(provider.Event{Kind: provider.EvProcessingFinished, Time: time.Now(), AgentSessionID: failure.AgentSessionID})
	}
	s.doneOnce.Do(func() { close(s.done) })
}

// sessionFile is the path of the session's file name, in its own folder.
func (s *Session) sessionFile(name string) (string, error) {
	if s.Profile.Hooks.File == "" {
		return "", errors.New("tuihooks: the session's files need a folder of its own (HookInstall.File)")
	}
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." || name == s.Profile.Hooks.File {
		return "", fmt.Errorf("tuihooks: invalid name %q of a session's file", name)
	}
	return filepath.Join(s.Profile.Hooks.Folder(s.Config.StateDir, s.Config.SessionID), name), nil
}

// closeFiles closes the session's files; they go with its folder.
func (s *Session) closeFiles() {
	if s.input != nil {
		_ = s.input.Close()
	}
	if s.stream != nil {
		_ = s.stream.Close()
	}
}

// Launch is the agent in a terminal that answers its probe and gives the
// session its reports of its state (OnProgramStatus).
func (s *Session) Launch() provider.Launch {
	spec := s.Spec
	spec.ProgramStatus = s.OnProgramStatus
	return provider.Launch{Terminal: provider.TerminalAlways, Command: spec}
}

// Attach types into the agent's terminal from now on, tells the extension
// and ends the session (Done) when the agent exits.
func (s *Session) Attach(pty provider.PTY) {
	s.Keyboard.Attach(pty)
	if t, ok := pty.(typistTerminal); ok {
		t.SetTypist(s.Keyboard.ClientTyped)
	}
	s.ext.Attached(pty)
	go func() {
		<-pty.Done()
		s.doneOnce.Do(func() { close(s.done) })
	}()
}

// typistTerminal is a terminal whose clients' input can go through the
// keyboard (term.Terminal.SetTypist).
type typistTerminal interface {
	SetTypist(fn func(data []byte, write func([]byte) error) error)
}

// Done is closed once the agent's process ended.
func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) AgentSessionID() string { return s.Route.AgentSessionID() }

// Events must be drained until it is closed (after Close).
func (s *Session) Events() <-chan provider.Event { return s.Queue.Out() }

// OnHook turns an accepted hook into provider events (Translator), with
// what the extension does around it: before the requests are followed and
// the hook translated (BeforeHook), and on each event before it is emitted
// (Translated), and after them (AfterHook). A hook that ends a turn has the extension read its reply
// channel up to date first (EndTurn).
func (s *Session) OnHook(ev HookEvent) {
	if ev.HookEventName != "SessionStart" && ev.HookEventName != "Notification" {
		// Any other hook says the agent runs: what its first SessionStart
		// held goes first.
		s.Queue.ReleaseStart()
	}
	switch ev.HookEventName {
	case "PreToolUse":
		// The agent waits for this hook's answer before it asks about the
		// call.
		s.Keyboard.AwaitTyped()
	case "Stop", "StopFailure":
		s.EndTurn(ev.PromptID, ev.AgentID)
	case "SessionEnd":
		s.Gate.Ended()
	}
	if !s.ext.BeforeHook(ev) {
		return
	}
	if ev.HookEventName == "UserPromptSubmit" {
		if s.promptOfATurn(ev) {
			// A prompt the running turn took, or a late hook of an ended one.
			return
		}
		if ev.AgentID == "" {
			s.Gate.Opened()
		}
	}
	// The hook's requests (Requests): those it closes are reported
	// before its own events, so a turn's end finds them closed.
	asked := s.trackRequests(ev)
	for _, pe := range s.Translator.Translate(ev) {
		if pe.Kind == provider.EvPermissionRequested && asked.Known {
			// The agent's report opened this question already.
			continue
		}
		if pe.Kind == provider.EvPermissionRequested {
			pe.ToolUseID, pe.ToolCallID, pe.SubagentID = asked.ID, asked.Call, asked.AgentID
		}
		if pe.Kind == provider.EvPromptSubmitted && pe.MessageID == "" {
			// A prompt typed in the terminal has no client id: it gets one
			// here.
			pe.MessageID = ids.UUID()
		}
		s.ext.Translated(ev, &pe)
		if ev.HookEventName == "Stop" && pe.Kind == provider.EvProcessingFinished {
			// The final reply comes before the end of its turn.
			s.Reply.Stopped(ev.LastAssistantMessage, pe, s.Queue.Push)
		}
		s.Queue.Emit(pe)
	}
	s.ext.AfterHook(ev)
}

// EndTurn is what every end of a turn does first, whatever signal says it
// (Stop, StopFailure, TurnInterrupted): the extension closes what the turn
// showed and reads the reply channel up to date (TurnEnding), and the main
// thread's prompt_id is one that ended (a late hook of it opens nothing),
// and no turn runs (Gate). agentID is the subagent whose turn ended, "" for
// the main thread's.
func (s *Session) EndTurn(promptID, agentID string) {
	s.ext.TurnEnding()
	if agentID == "" {
		s.Turns.Stopped(promptID)
		s.Gate.Ended()
	}
}

// TurnInterrupted ends the main thread's turn promptID on a signal of the
// agent's that is no Stop: an interruption, a refusal or a cancel, as the
// agent reports them (a hook of its own, a line of a stream, a report of
// its state). It ends it as EndTurn does, then closes the requests the
// turn showed (Requests.Interrupted): the one the agent showed is denied
// when refused and the engine did not type the refusal, the others are
// closed. by is the hook that said so, nil for another signal. The end's
// own event is the signal's to report.
func (s *Session) TurnInterrupted(promptID string, refused bool, by *HookEvent) {
	s.EndTurn(promptID, "")
	denied, closed := s.Requests.Interrupted(refused)
	s.Resolved(by, provider.PermissionDenied, denied)
	s.Resolved(by, provider.PermissionClosed, closed)
}

// promptOfATurn handles a UserPromptSubmit whose prompt_id names a turn
// that already runs or ended (PromptTurns), and reports false for one
// that opens a turn. A late hook of an ended turn is only logged (an event
// with no kind): it opens nothing and closes no request. A prompt the
// running turn took is reported as such (EvPromptAbsorbed), named by the
// extension (Translated) when it can; it closes no request either, so the
// turn ends with its own Stop. An injected message (a peer's, a channel's)
// goes the usual way: the engine's background turns handle it. A prompt
// the agent only queues (HookEvent.Queued) is only logged too.
func (s *Session) promptOfATurn(ev HookEvent) bool {
	base := provider.Event{Time: time.Now(), AgentSessionID: ev.SessionID, HookName: ev.HookEventName, Raw: ev.Raw}
	if ev.Queued {
		// Only queued: the hook of its own turn reports it. Logged.
		s.Queue.Push(base)
		return true
	}
	p := s.Translator.readPrompt(ev.Prompt)
	if p.Background {
		return false
	}
	prompt := p.Text
	switch s.Turns.Prompt(ev.PromptID) {
	case TurnEnded:
		s.Queue.Push(base)
		return true
	case TurnRunning:
		id := ev.MessageID
		if id == "" {
			id = ids.UUID()
		}
		base.Kind, base.Text, base.MessageID = provider.EvPromptAbsorbed, prompt, id
		s.ext.Translated(ev, &base)
		s.Queue.Push(base)
		return true
	}
	return false
}

// trackRequests follows the hook's tool call and permission request
// (Requests) and reports the requests it closes (EvPermissionResolved):
// granted when the call ran or failed, which it did only once allowed
// (answered in the terminal); denied when it was denied; closed, with no
// outcome known, when the agent no longer shows them because the main
// thread's turn ended, a prompt started another, or the conversation
// started or ended, or the subagent that asked them stopped (an end only
// the extension reads closes them there). A PermissionRequest gives the
// request it opened.
func (s *Session) trackRequests(ev HookEvent) (asked AskedRequest) {
	switch ev.HookEventName {
	case "PreToolUse":
		s.Requests.Started(ev)
	case "PermissionRequest":
		return s.Requests.Asked(ev)
	case "PostToolUse", "PostToolUseFailure":
		s.Resolved(&ev, provider.PermissionGranted, s.Requests.Ended(s.Profile.Requests.CallID(ev)))
	case "PermissionDenied":
		s.Resolved(&ev, provider.PermissionDenied, s.Requests.Ended(s.Profile.Requests.CallID(ev)))
	case "PostToolBatch":
		// The batch resolved: a request of its calls that no hook above
		// closed is no longer shown (the agent denied or ran the call
		// without telling the hooks, as when an auto mode of its own
		// decides, or a refusal that ends the turn).
		var closed []string
		for _, c := range ev.ToolCalls {
			closed = append(closed, s.Requests.Ended(s.Profile.Requests.BatchCallID(c))...)
		}
		s.Resolved(&ev, provider.PermissionClosed, closed)
	case "Stop", "StopFailure", "UserPromptSubmit", "SessionStart", "SessionEnd":
		s.Resolved(&ev, provider.PermissionClosed, s.Requests.CloseAll(ev.HookEventName == "SessionEnd"))
	case "SubagentStop":
		// The subagent stopped: the agent shows none of its requests. If it
		// goes on, it asks again.
		s.Resolved(&ev, provider.PermissionClosed, s.Requests.AgentEnded(ev.AgentID))
	}
	return AskedRequest{}
}

// PermissionAsked opens the permission request an agent that pairs by id
// (PairByCallID) names on a channel of its own: callID is the call it is
// about, as the call's tool hooks name it, ref the agent's own id of the
// request (Request.Ref), and suggested whether it offered a rule to keep.
// It is reported (EvPermissionRequested) with the call's tool and input
// as its PreToolUse gave them.
func (s *Session) PermissionAsked(callID, ref string, suggested bool) {
	a := s.Requests.AskedByID(callID, ref, suggested)
	tool, input := s.Requests.Call(a.Call)
	e := provider.Event{Kind: provider.EvPermissionRequested, Time: time.Now(), AgentSessionID: s.AgentSessionID(), Signal: provider.SignalProtocol}
	e = s.Translator.Requested(e, ToolName(HookEvent{ToolName: tool}), input, "", suggested)
	e.ToolUseID, e.ToolCallID, e.SubagentID = a.ID, a.Call, a.AgentID
	s.Queue.Emit(e)
}

// Resolved reports requests ids closed with outcome, by hook ev (nil from
// another of the agent's signals).
func (s *Session) Resolved(ev *HookEvent, outcome provider.PermissionOutcome, ids []string) {
	for _, id := range ids {
		e := provider.Event{Kind: provider.EvPermissionResolved, Time: time.Now(), ToolUseID: id, Resolution: outcome}
		if ev != nil {
			e.AgentSessionID, e.HookName = ev.SessionID, ev.HookEventName
		} else {
			e.AgentSessionID = s.AgentSessionID()
		}
		s.Queue.Push(e)
	}
}

// OnProgramStatus acts on one of the agent's reports
// (term.Spec.ProgramStatus): the adapter (ProgramStatus) checks it is the
// agent's own; the requests take what every agent's report says of them;
// the extension reads what else it means (StatusReported); and, when the
// profile says so (WentOnGrants), working after blocked closes the request
// the agent showed, granted (Requests.WentOn), after what the extension
// reported of the same report.
//
// What every report says of the requests: blocked, what the agent shows
// now is not an answer the engine typed (Requests.Shown); at rest, a call
// that started before is not what a later blocked report is about
// (Requests.Settle).
func (s *Session) OnProgramStatus(pr term.ProgramStatus) {
	r, ok := s.Status.Report(pr)
	if !ok {
		return
	}
	if r.State == term.StatusBlocked {
		s.Requests.Shown()
	}
	if r.AtRest {
		s.Requests.Settle()
	}
	s.ext.StatusReported(r)
	if r.WentOn && s.Profile.WentOnGrants {
		// The call the agent asked about goes ahead: its request closes
		// now, not when the call ends, which may be minutes later.
		s.Resolved(nil, provider.PermissionGranted, s.Requests.WentOn())
	}
}

// SendPrompt sends the prompt on the profile's prompt channel. In the
// terminal it is typed once the agent takes input, which its extension
// tells (TypePrompt). On the input file it is written as the agent's
// Submit command, only while the main thread runs no turn and was sent no
// prompt that opens one (Gate): else nothing is written
// (provider.ErrBusy), and the engine sends it once the turn ended. Nothing
// is typed in the terminal for it.
func (s *Session) SendPrompt(ctx context.Context, p provider.Prompt) error {
	switch s.Profile.Prompt {
	case ChannelTerminal:
		return s.ext.TypePrompt(ctx, p)
	case ChannelInputFile:
		return s.submit(p)
	}
	return ErrNoChannel
}

// submit writes prompt p to the input file. A command opens no turn by
// itself (one that does, says so with its hook), so nothing waits for one
// after it.
func (s *Session) submit(p provider.Prompt) error {
	if s.input == nil {
		return ErrNoChannel
	}
	if strings.TrimSpace(p.Text) == "" {
		return ErrEmptyPrompt
	}
	if err := s.Gate.ask(agentkit.Slash(p.Text) == ""); err != nil {
		return err
	}
	if err := s.input.Submit(p.Text); err != nil {
		s.Gate.unask()
		return err
	}
	return nil
}

// AnswerPermission types the answer to the request the agent shows, its
// oldest open one (Requests), with the profile's keys. With none open, or
// naming another open request, it types nothing (provider.ErrNotPending):
// the keys would land in the prompt box or answer the wrong request. The
// request typed is closed without a report: the engine closed it with its
// answer. On the input file it is written instead (answerOnFile).
func (s *Session) AnswerPermission(ctx context.Context, a provider.PermissionAnswer) error {
	if s.Profile.Permission == ChannelInputFile {
		return s.answerOnFile(a)
	}
	if s.Profile.Permission != ChannelTerminal || s.Profile.Keys.Permission == nil {
		return ErrNoChannel
	}
	key, req, err := s.Requests.Answering(a.ToolUseID)
	if err != nil {
		return err
	}
	keys, then, err := s.Profile.Keys.Permission(a, req.Question, req.Suggested)
	if err != nil || keys == "" {
		return err
	}
	s.Requests.Typing(key)
	if err := s.Keyboard.Press(ctx, keys, then...); err != nil {
		return err
	}
	s.Requests.Answered(key)
	return nil
}

// answerOnFile writes the answer to the request it names on the input
// file, as the agent's Answer command with the request's own id
// (Request.Ref): any of its open requests, each answered by its own key
// alone (Requests.Claim). The file answers allowed once or refused: any
// other answer (always, an option of the agent's) is
// provider.ErrInvalidAnswer, and a request not open (the terminal answered
// it first) provider.ErrNotPending; neither writes anything. The request
// written is closed without a report: the engine closed it with its
// answer.
func (s *Session) answerOnFile(a provider.PermissionAnswer) error {
	if s.input == nil {
		return ErrNoChannel
	}
	if a.Option != nil || a.Always {
		return fmt.Errorf("tuihooks: the input file answers only allow once or deny: %w", provider.ErrInvalidAnswer)
	}
	key, req, err := s.Requests.Claim(a.ToolUseID)
	if err != nil {
		return err
	}
	if err := s.input.Answer(req.Ref, a.Granted); err != nil {
		s.Requests.Unclaim(key)
		return err
	}
	s.Requests.Answered(key)
	return nil
}

// AnswerQuestion types the chosen option of the question the agent shows
// with its own tool (QuestionsOwnTool), with the profile's keys. The
// request stays open until its call ends (PostToolUse).
func (s *Session) AnswerQuestion(ctx context.Context, a provider.QuestionAnswer) error {
	if s.Profile.Questions != QuestionsOwnTool || s.Profile.Keys.Question == nil {
		return ErrNoChannel
	}
	key, req, err := s.Requests.Answering(a.ToolUseID)
	if err != nil {
		return err
	}
	if !req.Question {
		return fmt.Errorf("tuihooks: the request open is not a question: %w", provider.ErrInvalidAnswer)
	}
	keys, then, err := s.Profile.Keys.Question(a)
	if err != nil {
		return err
	}
	s.Requests.Typing(key)
	return s.Keyboard.Press(ctx, keys, then...)
}

// Cancel interrupts the agent's turn on the profile's cancel channel. The
// engine calls it only while the session shows a turn; whether that turn
// is still in the agent is the session's to know, from the agent's own
// signals. In the terminal, a prompt still being typed is stopped before
// its Enter (Keyboard.StopTyping); then the extension cancels, told
// whether one was (CancelTurn), or, with a cancel key in the profile
// (TerminalKeys.Cancel), the session presses it (pressCancel).
func (s *Session) Cancel(ctx context.Context) error {
	if s.Profile.Cancel != ChannelTerminal {
		return ErrNoChannel
	}
	stopped, err := s.Keyboard.StopTyping(ctx)
	if err != nil {
		return err
	}
	// Before the cancel reaches the agent: the prompts it flushes on it
	// come right after (PromptTurns.Cancelling).
	undo := s.Turns.Cancelling()
	if s.Profile.Keys.Cancel == "" {
		err = s.ext.CancelTurn(ctx, stopped)
	} else if stopped {
		err = provider.ErrPromptStopped
	} else {
		err = s.pressCancel(ctx)
	}
	if err != nil {
		undo()
	}
	return err
}

// promptQueued reports whether ev, a UserPromptSubmit, is of a prompt the
// agent only queues for a turn of its own (PromptTurns.Queued): the main
// thread's, of the turn the engine cancels (HookRouteConfig.Queued).
func (s *Session) promptQueued(ev HookEvent) bool {
	return ev.AgentID == "" && s.Turns.Queued(ev.PromptID)
}

// pressCancel presses the profile's cancel key, through the session's
// keyboard, once for the turn the main thread runs (Gate): with none,
// nothing (provider.ErrNoTurn); a repeat within CancelRepeat of the press
// that cancelled this turn is that cancel, and presses nothing; a press
// for another turn that soon waits for the rest of CancelRepeat first, so
// two presses never come closer (a second one may exit the CLI). The
// agent's own signals end the turn (CancelSent tells its extension the
// engine pressed).
func (s *Session) pressCancel(ctx context.Context) error {
	for {
		at := s.now()
		press, wait, err := s.Gate.cancel(at)
		if err != nil || (!press && wait == 0) {
			return err
		}
		if wait > 0 {
			if err := Sleep(ctx, wait); err != nil {
				return err
			}
			continue
		}
		if err := s.Keyboard.Press(ctx, s.Profile.Keys.Cancel); err != nil {
			s.Gate.uncancel(at)
			return err
		}
		return nil
	}
}

// History is the conversation of the agent's own reader (ReadHistory).
func (s *Session) History(ctx context.Context) ([]koewire.ChatItem, error) {
	return s.ext.ReadHistory(ctx)
}

// Close stops the session's route and what its extension watches, ends
// its events, closes its files and removes its hook file, with its folder
// when it has one (HookInstall.File).
func (s *Session) Close() error {
	s.closed.Store(true)
	s.Route.Unregister()
	s.ext.Closing()
	s.Queue.Close()
	s.closeFiles()
	return s.Profile.Hooks.Remove(s.Config.StateDir, s.Config.SessionID)
}

var _ provider.Session = (*Session)(nil)

// NoExtension is the shared handling alone, and no channel of the
// agent's own: the extension of a session whose provider gives none, and
// what an extension embeds to write only the methods it needs. It reads a
// stream (StreamExtension) and acts on nothing it gives.
type NoExtension struct{}

func (NoExtension) BeforeHook(HookEvent) bool                         { return true }
func (NoExtension) AfterHook(HookEvent)                               {}
func (NoExtension) Translated(HookEvent, *provider.Event)             {}
func (NoExtension) TurnEnding()                                       {}
func (NoExtension) StatusReported(StatusReport)                       {}
func (NoExtension) OwnAsking() bool                                   { return false }
func (NoExtension) Attached(provider.PTY)                             {}
func (NoExtension) TypePrompt(context.Context, provider.Prompt) error { return ErrNoChannel }
func (NoExtension) CancelTurn(context.Context, bool) error            { return ErrNoChannel }
func (NoExtension) ReadHistory(context.Context) ([]koewire.ChatItem, error) {
	return nil, nil
}
func (NoExtension) Closing()                     {}
func (NoExtension) StreamStarted(StreamStart)    {}
func (NoExtension) StreamLine(StreamLine)        {}
func (NoExtension) StreamEnded(StreamEnd, error) {}

// Terminal channels supply local paths without changing read permissions.
func (s *Session) ImageInput() bool { return true }

func (s *Session) ImageText(text string, images []provider.PromptImage) string {
	var lines []string
	for _, im := range images {
		lines = append(lines, "[Image: "+im.Path+"]")
	}
	if text != "" {
		text += "\n\n"
	}
	return text + strings.Join(lines, "\n")
}
