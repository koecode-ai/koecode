// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// ErrFolderUntrusted means the engine has no trust grant for this folder.
var ErrFolderUntrusted = errors.New("folder trust required")

// Provider runs one kind of agent. The
// engine holds one value per kind and opens every session of that kind
// through it.
//
// A provider decides:
//   - whether a session runs the agent in a PTY (Claude Code) or talks to it
//     through an API (OpenCode's `opencode serve`), and whether it needs the
//     agent terminal: Session.Launch;
//   - how prompts and permission answers reach the agent: SendPrompt,
//     AnswerPermission, AnswerQuestion, Cancel;
//   - where history comes from: History;
//   - how its own events become the engine's session events: Events.
type Provider interface {
	// Kind is the value of the session's `provider` field.
	Kind() koewire.AgentProvider
	// Capabilities are what sessions of this provider can do, sent to
	// clients as `provider_capabilities` so they hide the rest.
	Capabilities() []koewire.ProviderCapability
	// Open prepares a session: per-session files, the hook route or the API
	// server. It does not start the agent terminal; when Launch says the
	// session needs it, the engine starts it from Launch().Command and
	// hands it over with Attach. Other processes the session needs (an API
	// server) are started through cfg.Spawner.
	Open(ctx context.Context, cfg SessionConfig, host Host) (Session, error)
	// Close releases what the provider shares between sessions (a hook
	// server, say). Sessions are closed first by the engine.
	Close() error
}

// RealPaths is a Provider whose sessions go by their folder's real path,
// its symbolic links resolved, when RealPaths says so: an agent that asks
// for, or sandboxes, what is outside the folder by the path it was given
// (OpenCode's external_directory permission, Codex's sandbox). The others
// keep the client's path (Claude Code finds its transcripts by it).
type RealPaths interface {
	RealPaths() bool
}

// HistoryReader is implemented by a provider that can read the history of
// a session that is not running without opening it. Opening a session
// prepares it to run (Claude Code's hook route and --settings file), which
// would disturb a start of the same session going on at the same time; the
// engine opens the session only for providers without it.
type HistoryReader interface {
	// History is the conversation of the session cfg describes, as
	// Session.History returns it.
	History(ctx context.Context, cfg SessionConfig) ([]koewire.ChatItem, error)
}

// SessionConfig is what the engine knows about a session when it opens it.
// Nothing here is specific to one agent.
type SessionConfig struct {
	// SessionID is the engine's id of the session.
	SessionID string
	// Name is the session's display name.
	Name string
	// Address is the session's address in its agent's own messaging
	// between sessions (NativeAddress: Claude Code's --name); Name when
	// empty.
	Address string
	// Cwd is the session's working directory.
	Cwd string
	// AgentSessionID is the agent's own id of the conversation. Empty for a
	// new conversation, in which case the provider assigns one (see
	// Session.AgentSessionID).
	AgentSessionID string
	// SystemPrompt replaces the default system prompt when not empty.
	SystemPrompt string
	// PermissionMode is the agent's permission mode; empty is the default.
	PermissionMode koewire.PermissionMode
	// Model is the agent's model (session.create.model), empty for the
	// agent's own choice. OpenCode takes "provider/model".
	Model string
	// Effort is the agent's effort level (one of AgentInfo.Efforts, the
	// agent settings' default), empty for the agent's own.
	Effort string
	// DisableCommitAttribution adds the app's «no AI attribution» rule to
	// the default system prompt: co-authorship off, the default.
	DisableCommitAttribution bool
	// InitialPrompt, when not empty, is the first prompt of a new
	// conversation; a provider may pass it at launch.
	InitialPrompt string
	// InitialPromptID is the id of InitialPrompt's provenance record
	// (Prompt.ID), for a provider that sends it through its protocol.
	InitialPromptID string
	// KnowledgeDirs are the knowledge base folders the agent loads at
	// launch, global first (Claude Code: one plugin folder each). The
	// engine gives every session the global folder, and a project's
	// session that is not the orchestrator its project's too.
	KnowledgeDirs []string
	// PromptBlocks are the engine's blocks about the session's place in
	// KoeCode (its project, its task area, the knowledge base), appended in
	// order after the system prompt, whether the default or SystemPrompt.
	PromptBlocks []string
	// CurrentPromptBlocks gives PromptBlocks as they are when it is called
	// (Koe's memory, the project's context and the knowledge base change
	// while the agent runs). A provider that starts another conversation in
	// the same process (/clear) and gives it the prompt itself takes them
	// from here; nil: PromptBlocks.
	CurrentPromptBlocks func() []string
	// KoeCodeMCP is the `koecode` MCP server the agent registers at launch
	// (`koecode mcp`); nil for none. It names no session: the
	// engine finds the caller by ancestry.
	KoeCodeMCP *MCPServer
	// MCPServers are the session's MCP servers, those that are off too
	// (SessionMCPServer, mcpconfig.Resolver.ForSession), read at each
	// launch and resume: every provider delivers the ones that are on by
	// its agent's mechanism (UsableMCPServers), but Claude Code, which
	// reads them itself. Empty for Koe and for a plan agent, which sees
	// its role's tools only.
	MCPServers []SessionMCPServer
	// Orchestrator is set for Koe, the engine's orchestrator session: the
	// provider lets it call the orchestrator's KoeCode tools without asking.
	Orchestrator bool
	// InjectedMemory is the path of a memory file (Koe's CLAUDE.md) whose
	// content the engine already put in PromptBlocks, because the agent
	// does not load it on its own; "" when none. A provider whose agent
	// would still load that file as a fallback (OpenCode's CLAUDE.md,
	// Codex's project_doc_fallback_filenames) turns the fallback off, so
	// the content reaches the agent exactly once.
	InjectedMemory string
	// StateDir is the engine's state directory; providers keep their

	// per-session files under it (0700 directories, 0600 files).
	StateDir string
	// Spawner starts the session's processes in the engine's host, owned
	// by the session: they are tracked and end with it. Nil when the
	// session is only read (HistoryReader).
	Spawner Spawner
	// HistoryOnly is set when the engine opens a session that is not
	// running only to read its history (a provider without
	// HistoryReader): the provider must not create, resume into a turn nor
	// change the agent's conversation, and a conversation it cannot find
	// (AgentSessionID empty or unknown to the agent) has an empty history.
	HistoryOnly bool
	// Agent is the session's id in the agent catalogue (AgentInfo.ID) for a
	// provider that runs several agents (acp): the provider finds the
	// agent's command by it when the session opens. Empty for the native
	// providers.
	Agent string
	// PlanAgent is set for a plan agent (agentkit.NewPrintRunner): nobody
	// answers its permissions, which the runner answers at once with this
	// rule; a provider may also map it to its agent's own settings
	// (sandbox, permission rules) so fewer requests reach the runner.
	PlanAgent *PlanPolicy
	// Env are NAME=value pairs set for the agent's server after the login
	// shell read the user's profile, and PathPrepend folders put first in
	// its PATH then (PrintJob.Env and PathPrepend: a plan agent's build
	// folder and TMPDIR), so the profile cannot undo them; every server
	// started by agentkit gets them (ServerEnv). Claude Code's plan agents
	// get the same through PrintJob.
	Env         []string
	PathPrepend []string
	// FolderTrustArgs are the launch options that tell the agent the user
	// trusts the session's folder (FolderTrust.Args), when the user does
	// and the agent declares such a grant; they go before its own.
	FolderTrustArgs []string
	// GrantTerminalTrust applies a terminal-only config grant on demand.
	GrantTerminalTrust func(configDir string) error `json:"-"`
	// StartFallback is set when the engine opens the session again because
	// its start in the agent's own terminal failed (StartWatcher): the
	// provider opens the same conversation another way, and says why with
	// a status line. Nil on every other open.
	StartFallback *FallbackError
}

// StartWatcher is implemented by a session whose agent terminal may fail
// to start in a way the provider can work around (an ACP agent's own
// terminal: Qwen Code's). The engine calls WaitStarted once, after
// Attach and before the session runs: nil, the agent started; a
// *FallbackError, the engine stops the agent terminal, closes the session
// and opens it once more with SessionConfig.StartFallback; any other
// error fails the start.
type StartWatcher interface {
	WaitStarted(ctx context.Context) error
}

// FallbackError is a start that failed in the agent's own terminal, which
// another way of running the same agent may replace (StartWatcher), or
// an open that could not use that terminal: Reason is the status line
// that says why.
type FallbackError struct {
	Reason koewire.Text
	Err    error
}

func (e *FallbackError) Error() string {
	if e.Err != nil {
		return e.Reason.Text + ": " + e.Err.Error()
	}
	return e.Reason.Text
}

func (e *FallbackError) Unwrap() error { return e.Err }

// MCPServer is an MCP server over stdio: the command, its arguments and the
// variables added to its environment.
type MCPServer struct {
	Command string
	Args    []string
	Env     map[string]string
}

// WithEnv is a copy of s whose Env also has the pairs of kv (name, value,
// name, value…), which win over s's; nil when s is nil. s is not changed.
func (s *MCPServer) WithEnv(kv ...string) *MCPServer {
	if s == nil {
		return nil
	}
	c := *s
	c.Env = make(map[string]string, len(s.Env)+len(kv)/2)
	maps.Copy(c.Env, s.Env)
	for i := 0; i+1 < len(kv); i += 2 {
		c.Env[kv[i]] = kv[i+1]
	}
	return &c
}

// Spawner is the part of the engine's process host a provider session
// uses: processes in named slots of the session's owner, recorded in the
// tracker (and its cgroup on Linux) and ended when the session stops. The
// slots "agent" and "shell" belong to the engine.
type Spawner interface {
	// Start runs spec in slot; an error when something runs in it.
	Start(slot string, spec term.Spec) (*term.Terminal, error)
	// StartPiped runs spec in slot without a terminal (term.StartPiped,
	// with a stdin pipe when spec.Stdin): an agent's server spoken to over
	// stdio (`codex app-server`). ErrRunning (term) when a program runs
	// in the slot.
	StartPiped(slot string, spec term.Spec) (*term.Piped, error)
	// Get is the terminal running in slot, nil when none.
	Get(slot string) *term.Terminal
	// Close ends the process in slot (terminal or not), if any.
	Close(slot string) error
}

// TerminalNeed is when a session needs its agent terminal.
type TerminalNeed int

const (
	// TerminalAlways: the agent is a CLI in a PTY (Claude Code); the engine
	// starts Launch.Command in the agent slot with the session and calls
	// Attach. The session lives as long as that process.
	TerminalAlways TerminalNeed = iota + 1
	// TerminalOnDemand: the provider drives the agent through its API and
	// the agent slot is an optional viewer (OpenCode's TUI, `opencode --server`):
	// the engine starts Launch.Command when a client opens the terminal.
	TerminalOnDemand
	// TerminalNever: the session has no agent terminal.
	TerminalNever
)

// String is the need's name.
func (n TerminalNeed) String() string {
	switch n {
	case TerminalAlways:
		return "always"
	case TerminalOnDemand:
		return "on_demand"
	case TerminalNever:
		return "never"
	}
	return "unknown"
}

// Launch says how to run a session's agent terminal.
type Launch struct {
	Terminal TerminalNeed
	// Command is the agent terminal's command (TerminalAlways and
	// TerminalOnDemand).
	Command term.Spec
	// Waiting, for TerminalOnDemand with no Command, says the agent
	// terminal cannot start yet: it is the line a viewer sees meanwhile, in
	// a terminal with no process. The provider then emits EvLaunchChanged
	// when its launch changes, and the engine reads Launch again to start
	// the command in that same terminal. Empty with no Command: the
	// session has no agent terminal now (unavailable); empty with a
	// Command: the terminal can start at once.
	Waiting string
}

// PTY is the agent's terminal as a provider sees it: it types into it and
// looks at what it shows. *term.Terminal satisfies it.
type PTY interface {
	// Write queues input and returns at once.
	Write(p []byte) error
	// WriteWait queues input after everything queued before and returns
	// once it has reached the PTY (not once the agent read it).
	WriteWait(ctx context.Context, p []byte) error
	// Canonical reports whether the agent does not read its terminal now:
	// it has it in canonical (line) mode, as while a REPL (re)mounts, when
	// input can be cut by the line discipline, or what was written before
	// waits unread, when it would read both together, as a paste.
	Canonical() bool
	// Scrollback is the recent output, oldest first.
	Scrollback() []byte
	// Done is closed once the process has ended.
	Done() <-chan struct{}
}

var _ PTY = (*term.Terminal)(nil)

// InputReader is a Session that can read its agent's input box.
type InputReader interface {
	// InputText is what the agent's input box holds now; known is false
	// when it cannot be read (no terminal, or a menu or dialog shows).
	InputText() (text string, known bool)
}

// InputDiscarder is a Session whose agent's input box may keep a prompt the
// engine typed that the agent never took.
type InputDiscarder interface {
	// DiscardInput says that what the input box holds is the engine's own
	// text, left there: the next prompt empties the box before it is typed.
	DiscardInput()
}

// Session is one agent conversation as seen by the engine.
type Session interface {
	// Launch is how to run the agent terminal for this session.
	Launch() Launch
	// Attach hands over the agent's terminal each time the engine starts it
	// (not called with TerminalNever).
	Attach(pty PTY)
	// Done is closed once the agent has ended by itself (the CLI exited,
	// the API server died): the engine then stops the session. It does not
	// depend on the agent terminal of an on_demand session.
	Done() <-chan struct{}
	// AgentSessionID is the agent's current conversation id; it may change
	// during the session (Claude Code's /clear).
	AgentSessionID() string
	// Events delivers the session's events, translated from the agent's own
	// (hooks, transcript, SSE…). It is closed by Close.
	Events() <-chan Event
	// SendPrompt types or posts a prompt so it arrives whole, as one turn.
	SendPrompt(ctx context.Context, p Prompt) error
	// AnswerPermission answers the pending permission request.
	AnswerPermission(ctx context.Context, a PermissionAnswer) error
	// AnswerQuestion answers a pending question with the chosen option.
	AnswerQuestion(ctx context.Context, a QuestionAnswer) error
	// Cancel interrupts the current turn.
	Cancel(ctx context.Context) error
	// History is the conversation so far as chat items, oldest first, with
	// the ids the live chat gives them: the client's message_id for a
	// prompt, tool_use_id for a tool or subagent,
	// perm-<tool_use_id> for a permission, and the agent's own id of the
	// entry (Event.ID) for replies, peer messages and status lines. Rev is
	// left at zero; the engine merges it with its own chat record.
	History(ctx context.Context) ([]koewire.ChatItem, error)
	// Close stops listening for the agent's events; it does not stop the
	// PTY, which the engine owns.
	Close() error
}

// PromptItems is implemented by a session that can tell how the history
// rebuilt from its agent's transcript names the item of a prompt the
// engine sent: once the engine no longer pairs it with the client's
// message id (after a restart), the history names it by that key. The
// engine keeps the key with the mark of a message delivered on Koe's
// behalf, so the rebuilt history still shows it as Koe's.
type PromptItems interface {
	// PromptItem is the key of the item of the prompt sent under
	// messageID (the transcript line's uuid in Claude Code, the
	// provider's id of the prompt in the others); "" while not known.
	PromptItem(messageID string) string
}

// OpenedCapabilities is implemented by a session whose capabilities are
// known only once its agent has started (an ACP agent announces them in
// its answer to initialize). The engine reads it after the session opened
// and keeps it as the session's provider_capabilities instead of the
// provider's static Capabilities.
type OpenedCapabilities interface {
	// OpenedCapabilities are the session's capabilities: only what its
	// agent announced and the provider fulfils.
	OpenedCapabilities() []koewire.ProviderCapability
}

// KnowledgeReloader is implemented by a session whose agent reads its
// KnowledgeDirs at launch and must be told when they change (Claude Code's
// skills). The engine calls it only while the session is idle.
type KnowledgeReloader interface {
	// ReloadKnowledge makes the agent load the knowledge folders again.
	ReloadKnowledge(ctx context.Context) error
}

// ModeSwitcher is a session that changes its permission mode while it is
// open, keeping its conversation (session.set_permission_mode). It is
// optional: a session without it, or with no SwitchModes, does not
// announce koewire.ProviderCapabilityPermissionModeSwitch and keeps the mode it
// was launched with until it reopens (Claude Code keeps its own way out of
// plan mode).
type ModeSwitcher interface {
	// SwitchModes are the modes the open session can change to; none
	// when it cannot change its mode while open.
	SwitchModes() []koewire.PermissionMode
	// SetPermissionMode makes the session's next turns run with mode, one
	// of SwitchModes. The engine calls it only on an idle session.
	SetPermissionMode(ctx context.Context, mode koewire.PermissionMode) error
}

// ErrModeUnavailable is a ModeSwitcher's refusal of a mode it cannot
// change to while open (not one of its SwitchModes).
var ErrModeUnavailable = errors.New("provider: the session cannot change to that mode while open")

// PartialModeChange reports a confirmed intermediate mode after a later
// request failed. Persist it without continuing the interrupted change.
type PartialModeChange struct{ Effective koewire.PermissionMode }

func (e *PartialModeChange) Error() string {
	return "provider: mode change stopped at " + string(e.Effective)
}
func (e *PartialModeChange) Unwrap() error { return ErrModeUnavailable }

// ErrInvalidAnswer is returned by a session for an answer its pending
// request cannot take: a per-option permission answer (Claude Code's) to a
// provider without them, or an option the question does not have. The
// engine answers it as invalid_params.
var ErrInvalidAnswer = errors.New("provider: the answer does not fit the pending request")

// ErrNotPending is returned by a session for an answer to a request it
// cannot answer: it is not open (answered meanwhile, from another device or
// the terminal), or the agent can only take an answer for another open
// request. Nothing is sent to the agent; the engine answers it as «nothing
// to answer».
var ErrNotPending = errors.New("provider: the request answered is not open")

// ErrNoTurn is what Cancel reports when the agent runs no turn to
// interrupt and nothing was sent to it; the engine still ends the turn the
// session shows (a turn it believed open). Every provider answers both
// errors the same way (providertest.CheckContract). SendPrompt reports it
// for a prompt a cancel stopped before it was sent.
var ErrNoTurn = errors.New("provider: no turn to interrupt")

// ErrPromptStopped is what Cancel reports, in a provider that keeps no turn
// of its own (Claude Code), when it only stopped prompts still being typed,
// before their Enter: nothing reached the agent, and a turn the agent runs
// was not interrupted. Each stopped prompt's SendPrompt reports ErrNoTurn.
// When the session shows a turn the agent confirmed (a prompt was typed
// while it worked), the engine calls Cancel again to interrupt it;
// otherwise the turn it shows ends as with ErrNoTurn.
var ErrPromptStopped = errors.New("provider: a cancel stopped a prompt before it was sent")

// Prompt is one prompt for the agent.
type Prompt struct {
	// Only session.clear requires a standalone command and may discard idle input.
	ClearContext, DiscardDraft bool
	// BindDraft is supplied for direct user sends. An editor that cannot
	// read its draft calls it before Enter with the separator it pasted,
	// so the submit hook can identify the combined prompt.
	BindDraft func(separator string)
	Images    []PromptImage
	// BindImages records the agent's transcript key before dispatch.
	BindImages func(string) error
	// Text is the prompt as the user wrote it, any number of lines and of
	// any length; it must reach the agent whole and as one turn.
	Text string
	// Voice is set when the prompt was spoken: the agent is asked to answer
	// for text to speech.
	Voice bool
	// MessageID is the client's id of the message, empty when it has none.
	// EvPromptSubmitted carries it back when the agent accepts the prompt.
	MessageID string
	// ID is the engine's id of the prompt, the key of its provenance
	// record: a provider that sends the prompt through a protocol of its
	// own finds the record by it (Host.PromptSent). Empty for a prompt the
	// engine did not record.
	ID string
	// NewTurn: the prompt may only open a new turn, never join one in
	// progress (a message the engine sends on its own: from another
	// session, or the app's notice). A provider whose agent is in a turn,
	// or was asked for one, sends nothing and answers ErrBusy; one that
	// cannot tell checks its state before sending.
	NewTurn bool
}

// ErrBusy is a NewTurn prompt for an agent in a turn: nothing was sent,
// and the engine tries again once the session is free.
var ErrBusy = errors.New("provider: the agent is in a turn")

// PromptLeftError is a prompt whose typing failed with Err once part of it
// was in the agent's input box, where it stays: the agent never gets it,
// and the text is the engine's, no draft of the user's.
type PromptLeftError struct{ Err error }

func (e *PromptLeftError) Error() string { return e.Err.Error() }

func (e *PromptLeftError) Unwrap() error { return e.Err }

// InTurnSender is a Session whose agent can take a message of the
// engine's inside the turn it runs, as the user can by writing while it
// works. It is the
// one interface for every provider: each implements it with its agent's
// supported way in, and one without such a way does not implement it (its
// messages wait in the queue for the turn's end).
type InTurnSender interface {
	// InTurn is when the agent takes such a message: at once, or at the
	// turn's next safe point.
	InTurn() InTurnMode
	// SendInTurn hands p, a message of the engine's (its ID and MessageID
	// set), to the turn the agent runs. admit is asked right before the
	// message goes, at the safe point: nil lets it go; ErrNotAdmitted holds
	// it (until the next safe point, or, for an agent that takes it at
	// once, it is not sent); any other error sends nothing and is returned.
	//
	// nil once the agent has it in its open turn: the provider then
	// reports it taken, with p.MessageID (EvPromptAbsorbed, or
	// EvPromptSubmitted for an agent that reports its prompts so). A
	// SendInTurn of a mode InTurnSafePoint waits for that point until ctx
	// ends: the engine ends ctx when the turn closes. Nothing was sent when
	// it answers ctx's error, ErrNoTurn (the agent runs no turn),
	// ErrNotAdmitted or ErrInTurnUnfit (this message can never go into a
	// turn of this agent: the engine sends it when the turn ends).
	SendInTurn(ctx context.Context, p Prompt, admit func() error) error
}

// InTurnMode is when an InTurnSender's agent takes a message in its turn.
type InTurnMode int

const (
	// InTurnNow: at once (Codex's turn/steer).
	InTurnNow InTurnMode = iota + 1
	// InTurnSafePoint: at the turn's next safe point, which a turn may
	// never reach (Claude Code: after a tool of the main thread).
	InTurnSafePoint
)

// ErrNotAdmitted is the engine's admit refusing an in-turn message now
// (the session waits for the user); SendInTurn answers it when it sent
// nothing for that.
var ErrNotAdmitted = errors.New("provider: the engine holds the message now")

// ErrInTurnUnfit is a message the agent's way into a turn cannot carry
// (too long for it, or a command): nothing was sent.
var ErrInTurnUnfit = errors.New("provider: the message cannot go into a turn of this agent")

// PromptPreviewer is a Host that can tell the context a prompt the engine
// recorded will get, without taking its record (PromptSent takes it when
// the prompt goes): a provider checks with it that a message fits its way
// in before waiting to send it.
type PromptPreviewer interface {
	PromptPreview(sessionID string, p Prompt) PromptContext
}

// ErrInputInUse is a NewTurn prompt that found the user's text in the
// agent's input box, before typing it or before its Enter: it is not
// submitted glued to the user's draft, what was typed of it is erased, and
// the engine tries again once the box is the engine's.
var ErrInputInUse = errors.New("provider: the user is typing in the agent's input box")

// PermissionOutcome is how a permission request closed outside the
// engine's answer (EvPermissionResolved).
type PermissionOutcome int

const (
	// PermissionClosed: the request closed and the provider does not know
	// how: answered in the agent's own terminal, dropped by the agent with
	// its turn, gone with the agent. Nothing says it was refused.
	PermissionClosed PermissionOutcome = iota
	// PermissionGranted: the agent ran what it asked for.
	PermissionGranted
	// PermissionDenied: it was refused (in the agent's terminal, by
	// another client, by the engine's own decline).
	PermissionDenied
)

// PermissionAnswer answers a permission request.
type PermissionAnswer struct {
	Granted bool
	// Always grants it for the rest of the session (when the request allows it).
	Always bool
	// Option, when not nil, is the index (from 0) of the numbered option the
	// user chose in a request with options of its own; Granted and Always
	// are then ignored.
	Option *int
	// OptionID is the permission option chosen (koewire.PermissionOption's
	// option_id): one of the request's own options, as the session lists
	// them in pending_permission.options. The session always sets it on a
	// request that is no question, and sets Granted and Always from the
	// option's kind (allow_once: granted; allow_always: granted, always;
	// reject_once and reject_always: neither), so a provider may answer by
	// either. A provider that gave options of its own (Event.Options)
	// answers with the one it names; the engine's own options, for a
	// request that gave none, carry the fixed ids PermissionOptionAllowOnce,
	// PermissionOptionAllowAlways and PermissionOptionRejectOnce.
	OptionID string
	// ToolUseID is the request answered: the one the client names, else
	// the one the session shows (set by the engine). The provider answers
	// that request; one whose agent can only take the answer of another open
	// request (Claude Code answers its oldest) sends nothing
	// (ErrNotPending).
	ToolUseID string
}

// The ids of the options the engine offers for a permission request whose
// agent names none (Event.Options nil): one per kind, named by it, and the
// same for every request.
const (
	PermissionOptionAllowOnce   = "allow_once"
	PermissionOptionAllowAlways = "allow_always"
	PermissionOptionRejectOnce  = "reject_once"
)

// QuestionAnswer answers a question (Claude Code's AskUserQuestion).
type QuestionAnswer struct {
	// Option is the index (from 0) of the chosen option.
	Option int
	// Submit: the answer is the last one of a call with several
	// questions, which the agent then asks to confirm (Claude Code's
	// «Submit answers»); the provider confirms them after the option.
	Submit bool
	// ToolUseID is the tool call of the question the session shows, as
	// PermissionAnswer's.
	ToolUseID string
}

// Host is what the engine offers a provider session: the answers that need
// the engine's own records.
type Host interface {
	// PromptSent is asked when the provider sends a prompt the engine gave
	// it: the engine takes the prompt's record from its provenance
	// registry by the prompt's id (Prompt.ID), never by its
	// text. The returned context goes to the agent with the prompt.
	PromptSent(sessionID string, p Prompt) PromptContext
	// PromptSubmitted is asked when the agent reports a prompt with no id
	// of the engine's (text typed into its own terminal, Claude Code's
	// prompt hook): the engine looks it up by its text. The returned
	// context goes to the agent with the prompt.
	PromptSubmitted(sessionID, text string) PromptContext
	// ToolUse is asked before the agent runs a tool. The engine always
	// allows for now; it is the extension point for tool deny (tripwires).
	ToolUse(sessionID string, req ToolRequest) ToolDecision
}

// QuestionHost is what a Host may also answer, for the providers that see
// an AskUserQuestion's result (Claude Code's PostToolUse): the context the
// agent gets with it, given its answers (question → the chosen option's
// label); "" for none (it tells the agent which answers Koe passed on).
type QuestionHost interface {
	QuestionAnswered(sessionID string, answers map[string]string) string
}

// PromptMatcher is what a Host may also answer, for an agent that reports
// a prompt in a wrapper that does not say exactly what was typed (Claude
// Code's <pasted_content>): PromptMatched is PromptSubmitted for the prompt
// text, whose record is the one whose text, as it was typed, typed accepts.
type PromptMatcher interface {
	PromptMatched(sessionID, text string, typed func(text string) bool) PromptContext
}

// PromptContext is the engine's answer for an accepted prompt.
type PromptContext struct {
	// Voice: the prompt was spoken; the agent gets the voice-mode context.
	Voice bool
	// Language is the user's language code for the voice context; empty
	// is English.
	Language string
	// Extra is more context for the agent, added after the voice context:
	// the answer of the prompt's origin (the digest's note).
	Extra string
	// MessageID is the client's id of the prompt (Prompt.MessageID), found
	// by the engine's record of what it typed; empty for a prompt typed in
	// the terminal.
	MessageID string
}

// ToolRequest is a tool the agent is about to run.
type ToolRequest struct {
	Tool      string
	ToolUseID string
	Input     json.RawMessage
}

// ToolDecision is the engine's answer for a ToolRequest.
type ToolDecision struct {
	// Deny stops the tool with Reason, shown to the agent.
	Deny   bool
	Reason string
}

// AllowAll is a Host that adds no context and allows every tool: the
// behaviour when the engine has no provenance for a prompt.
type AllowAll struct{}

// PromptSent implements Host.
func (AllowAll) PromptSent(string, Prompt) PromptContext { return PromptContext{} }

// PromptSubmitted implements Host.
func (AllowAll) PromptSubmitted(string, string) PromptContext { return PromptContext{} }

// ToolUse implements Host.
func (AllowAll) ToolUse(string, ToolRequest) ToolDecision { return ToolDecision{} }

// EventKind names a provider event: the inputs of the session FSM plus the
// messages that only travel to clients.
type EventKind int

const (
	// EvStarted: the agent's conversation started or changed id
	// (AgentSessionID, Source, Model, TranscriptPath).
	EvStarted EventKind = iota + 1
	// EvEnded: the agent's conversation ended (Reason; Restart when a new
	// one starts in the same process).
	EvEnded
	// EvFailed: the agent could not run (Error, its text for the chat).
	EvFailed
	// EvPromptSubmitted: the agent accepted a prompt (Text; MessageID is
	// the client's id when it was sent with one; for a prompt the user
	// typed elsewhere, the id its history gives it; empty for an engine
	// prompt sent without one, which the chat does not show as the user's).
	EvPromptSubmitted
	// EvProcessingStarted / EvProcessingFinished: a turn began / ended.
	EvProcessingStarted
	EvProcessingFinished
	// EvToolStarted / EvToolFinished: Tool, ToolUseID, Input, Output, Success;
	// SubagentID when a subagent runs the tool. Both may carry ToolKind,
	// Locations and Diff, which the chat shows as soon as they come; an
	// EvToolFinished of a command carries its CommandOutput, and of any
	// call the agent's Duration when it gives one (EvToolUpdated says what
	// a field left empty means).
	EvToolStarted
	EvToolFinished
	// EvPermissionRequested: Tool, ToolUseID, ToolCallID, Permission,
	// AllowAlways, Options, Question, Raw (the request). It is reported when the
	// agent asks, even while other requests are open. ToolUseID is the
	// request's id: never empty and never reused in the session's life, so
	// a tool call that asks twice gets two (the agent's own request id when
	// it has one); ToolCallID is the call it is about.
	// EvPermissionResolved reports its close.
	EvPermissionRequested
	// EvPermissionDenied: the agent itself denied a tool (auto mode): Tool,
	// ToolUseID, Input, Reason (its words, "" for none); the tool is over.
	// One with ToolCallID and no ToolUseID blocked no tool call (a Codex
	// network review): Tool and Input name the action, no item shows it.
	EvPermissionDenied
	// EvNotification: Message, Source (the notification type). Not
	// consumed by the session layer.
	EvNotification
	// EvCompactingStarted / EvCompactingFinished.
	EvCompactingStarted
	EvCompactingFinished
	// EvSubagentStarted / EvSubagentStopped: SubagentID, Source (its type).
	// EvSubagentStopped is also the end of any other work the agent ran in
	// the background (Event.Background), by its id.
	EvSubagentStarted
	EvSubagentStopped
	// EvResponse: Text is the agent's reply of the turn; ID, when not
	// empty, is its stable chat item id (the one History gives it).
	EvResponse
	// EvToolRejected: the agent's own record says the user refused a tool
	// or interrupted the turn (Text; ToolUseID when known). Hooks do not
	// report it.
	EvToolRejected
	// EvPeerMessage: a message the user did not write reached this one
	// (Text; PeerKind says who sent it; Source is the sending session's
	// name, when PeerKind is session and it is known; ID is stable per
	// message).
	EvPeerMessage
	// EvContinuedIn: the conversation moved to AgentSessionID.
	EvContinuedIn
	// EvModelSelected reports a selection before the next turn.
	EvModelSelected
	// EvUsage: Usage of one agent message, or, with every count Unknown,
	// only what the agent tells of its context (Claude Code's status line).
	EvUsage
	// EvBackgroundTurnStarted: a turn the user did not open (a peer message,
	// a background task) began; it comes right before its
	// EvProcessingStarted. Text is the prompt that opened it as the agent
	// accepted it, when the agent reports one: the engine finds that
	// prompt's provenance by it.
	EvBackgroundTurnStarted
	// EvFilesModified: a tool changed Files.
	EvFilesModified
	// EvDialog: the agent shows (Dialog) or no longer shows (DialogNone) a
	// dialog of its own in its terminal that the user answers there;
	// prompts wait while it is open.
	EvDialog
	// EvPromptAbsorbed: a prompt the user wrote while the agent worked
	// reached the agent inside the running turn, with no turn of its own
	// (Text; MessageID as for EvPromptSubmitted).
	EvPromptAbsorbed
	// EvTurnInterrupted: the agent's own signal that the turn ended
	// because it was interrupted (a cancel, or Escape typed in its
	// terminal), as distinct from a normal end of turn (EvProcessingFinished)
	// and from a refused tool (EvToolRejected). Dropped: the agent dropped
	// the cancelled turn before any output and never saw its prompt
	// (MessageID, when known). Only Claude Code drops a turn (the CLI puts
	// the prompt back in its input box); Codex, OpenCode and ACP agents keep
	// it in their history, so their cancelled prompt stays delivered. A
	// dropped one may come after the plain one that ended its turn (Claude
	// Code's Interrupt hook comes first): the prompt is then marked
	// discarded, and the turn stays ended as it was.
	EvTurnInterrupted
	// EvPromptFailed: a prompt SendPrompt took to type later (Claude Code
	// holds it while the CLI shows a dialog of its own or asks the user
	// something) could not be typed after all, so the agent never saw it
	// (Text, MessageID when known, Message the error; TurnOpened when it was
	// to open the turn, no other running; Stopped when a cancel withdrew it).
	EvPromptFailed
	// EvPeerMessageHeld: a message of another session waits for the
	// user's approval in the agent's terminal (Held), or the wait ended on
	// its own (Held false: the agent's dialog expired). The session clears
	// it too when the user writes or types, a turn starts, the message is
	// delivered or the agent ends.
	EvPeerMessageHeld
	// EvSubscriptionUsage: the agent reported its subscription's windows
	// (Subscription), for the engine's meter. The session itself does not
	// change.
	EvSubscriptionUsage
	// EvPermissionResolved: the agent's request ToolUseID (the id its
	// EvPermissionRequested carried) is no longer open, whoever closed it;
	// Resolution says whether it was allowed or denied, or that the
	// provider does not know (PermissionClosed). Providers report it for
	// every request that closes other than through the engine's own answer
	// (answered in the agent's terminal or another client, refused, ended
	// with the turn or the session, gone after a reconnect). After an answer
	// the engine sent, a provider that can tell reports nothing; one whose
	// agent reports every close (OpenCode's permission.replied) reports it
	// too, and the session, which closed the request already, changes
	// nothing.
	EvPermissionResolved
	// EvLaunchChanged: what Launch says changed for the conversation
	// AgentSessionID (its on-demand agent terminal can start now), so the
	// engine reads Launch again. It is not a turn event: it makes no chat
	// item and changes nothing of the session's state.
	EvLaunchChanged
	// EvElicitation: an MCP server asks the user for input in the agent's
	// terminal (Held), or no longer does (Held false: its result came).
	// Prompts wait while it is open, as for a dialog; the turn's or the
	// session's end closes it too. Only Claude Code reports it (its
	// Elicitation and ElicitationResult hooks).
	EvElicitation
	// EvRetrying: the agent retries its open turn on its own after its
	// usage limit, a failure of its service or no answer from it
	// (External, usage_limit, service or network, from a structured field
	// of its event, never its words;
	// RetryAt its next attempt or the reset, zero when it did not say).
	// The session is blocked with that reason until the turn's next
	// activity, its end or the session's. A retry of any other cause is
	// no event of its own: the turn works on.
	EvRetrying
	// EvToolUpdated: the agent told more of a call that has not finished
	// (ToolUseID; Tool, Input, ToolKind, Locations, Diff), as an ACP agent's
	// tool_call_update does before its result, even while the call waits
	// for a permission. It is no turn event: the chat item changes at once
	// and nothing else does. In it, as in EvToolStarted and EvToolFinished,
	// a field left empty keeps what an earlier event of the call gave:
	// ToolKind "" keeps the kind, nil Locations the locations, nil Diff the
	// diff. A call the chat does not show yet appears with it, running.
	EvToolUpdated
	// EvPlan: the agent's plan, whole (Plan, its entries in order, which
	// replace the earlier ones). Each turn shows one plan item: the first
	// EvPlan of a turn opens it, with ID when the provider gives one (the
	// id its History gives that plan, never the same in two turns) and a
	// new id otherwise; every later one in the same turn publishes that
	// same item again with the new entries, whatever its ID. The first
	// EvPlan of a later turn opens another item; one between two turns
	// belongs to the turn before. A subagent's (SubagentID set) is not
	// shown.
	EvPlan
	// EvThought: the agent thought (Text, a part of what it thought, maybe
	// empty when the agent hides it). The parts that follow one another
	// make one stretch, one thought item: the first part opens it (with ID
	// when the provider gives one, a new id otherwise) and each part's Text
	// is added to it. The stretch closes with the next event of the main
	// thread that is not a thought (a reply, a tool call, a plan, a
	// permission request…), with the end of the turn or the session, or
	// with an EvThought whose ThoughtDone is set, whose Text is its last
	// part. Its duration is the agent's (Duration, on the part that closes
	// it) when it gives one, else the engine's time from its first part to
	// its close. A provider that learns of a stretch only once it is over
	// sends one EvThought with the whole Text, ThoughtDone and Duration. A
	// subagent's (SubagentID set) is not shown.
	EvThought
)

// CommandOutput is what a command printed, as the agent gave it in a
// structured field (never read from its words): EvToolFinished's
// CommandOutput. The session cuts it to the tail the chat shows
// (OutputTail), so a provider passes it whole: Text is stdout and stderr
// as the agent gave them, any size and any bytes.
type CommandOutput struct {
	Text string
	// ExitCode is the command's exit status, when the agent gave it.
	ExitCode *int64
	// Signal is the signal that ended the command (SIGTERM, SIGKILL…),
	// when the agent gave it; "" otherwise.
	Signal string
	// Truncated: what printed before Text was dropped before it reached
	// the engine (an ACP terminal keeps its output up to a limit), so
	// the tail shown is not all of it, however short.
	Truncated bool
}

// Dialog is a dialog the agent shows in its terminal.
type Dialog int

const (
	// DialogNone: no dialog.
	DialogNone Dialog = iota
	// DialogFolderTrust: the agent asks whether to trust the session's
	// folder (activity waiting_folder_trust).
	DialogFolderTrust
	// DialogOther: another dialog of the agent, as the first-use questions
	// of a newly installed CLI (activity waiting_dialog).
	DialogOther
)

// WaitSignal is where a provider learned of a wait for the user it
// reports (EvDialog, EvPeerMessageHeld, EvPermissionRequested): the
// session's waiting_for.signal. Only SignalTerminal is a fallback.
type WaitSignal string

const (
	// SignalNone: not said; the session reads it as SignalProtocol for a
	// request or a held message and SignalTerminal for a dialog.
	SignalNone WaitSignal = ""
	// SignalHook: a hook of the agent (Claude Code's PermissionRequest,
	// Elicitation).
	SignalHook WaitSignal = "hook"
	// SignalProtocol: the agent's protocol (Codex, OpenCode and ACP
	// requests, Claude Code's OSC 7501 reports).
	SignalProtocol WaitSignal = "protocol"
	// SignalTerminal: read from the agent's screen, the dialogs of a CLI
	// that did not report them.
	SignalTerminal WaitSignal = "terminal"
	// SignalEngine: what the engine itself knows (a message it could not
	// deliver, an agent that ended, a plan that needs something). No
	// provider reports it.
	SignalEngine WaitSignal = "engine"
)

// Firmer reports whether w is a firmer source than than: hook, then
// protocol and engine (as firm as each other), then terminal, then none.
func (w WaitSignal) Firmer(than WaitSignal) bool { return w.rank() < than.rank() }

func (w WaitSignal) rank() int {
	switch w {
	case SignalHook:
		return 0
	case SignalProtocol, SignalEngine:
		return 1
	case SignalTerminal:
		return 2
	}
	return 3
}

// TokenUsage is the token use of one agent message (its counts are added
// to the session's), or what the agent says of its whole conversation
// (Context, CompactionPercent and Cost, which replace the session's).
type TokenUsage struct {
	Input, Output, CacheRead, CacheCreate5m, CacheCreate1h int
	Model                                                  string
	// Unknown are the counts the agent does not tell: they are left out
	// of the session's usage instead of counting as 0.
	Unknown UsageCounts
	// Context is the tokens in the agent's context now; nil when the agent
	// does not tell. A count only: the engine never divides it by a window.
	Context *int64
	// CompactionPercent is how much of the agent's auto-compact window its
	// context takes, in percent, as the agent tells it (Claude Code 2.1.336
	// or later); nil when it does not tell. Never worked out from Context.
	CompactionPercent *float64
	// ContextStated: Context and CompactionPercent are the agent's whole
	// statement of its context now, so a nil one removes what the session
	// had (Claude Code's status line after /compact, until its next
	// answer). Otherwise a nil one leaves it as it was.
	ContextStated bool
	// Cost is the conversation's cost so far; nil when not told.
	Cost *UsageCost
}

// UsageCounts is a set of the counts of a TokenUsage.
type UsageCounts uint8

// The counts of a TokenUsage (CacheWrite is CacheCreate5m and
// CacheCreate1h).
const (
	CountInput UsageCounts = 1 << iota
	CountOutput
	CountCacheRead
	CountCacheWrite

	CountsAll = CountInput | CountOutput | CountCacheRead | CountCacheWrite
)

// UsageCost is a cost an agent reports: Amount of Unit, an ISO 4217
// currency code or another unit such as "credits".
type UsageCost struct {
	Amount float64
	Unit   string
}

// BackgroundTask is work an agent started in a turn that runs on after the
// turn ended and wakes the agent when it ends: a command, a monitor, a
// subagent. ID is the agent's id of it (a subagent's is its agent id);
// Kind is the agent's own name for what it is (Claude Code: shell,
// monitor, subagent). A subagent can also have a type and description.
type BackgroundTask struct {
	ID          string
	Kind        string
	AgentType   string `json:",omitempty"`
	Description string `json:",omitempty"`
}

// Event is one event of a provider session. Only the fields of its kind
// are set; Hook is the agent's raw event name and payload, for hook_event
// and logs, when the event came from one.
type Event struct {
	Kind EventKind
	Time time.Time

	AgentSessionID string
	Source         string
	Reason         string
	Model          string
	TranscriptPath string
	Error          koewire.Text
	Text           string
	Tool           string
	ToolUseID      string
	Input          json.RawMessage
	Output         json.RawMessage
	Success        bool
	Message        string
	SubagentID     string
	// Launch identifies the child started by this completed parent call.
	Launch *BackgroundTask
	ID     string
	Usage  *TokenUsage
	// Subscription (EvSubscriptionUsage).
	Subscription *SubscriptionReport
	// MessageID (EvPromptSubmitted) is the client's id of the prompt.
	MessageID string
	// Dialog (EvDialog).
	Dialog Dialog
	// Permission (EvPermissionRequested): what the agent asks, for the
	// person.
	Permission koewire.Text
	// ToolCallID (EvPermissionRequested) is the tool call the request is
	// about, the id its tool events carry, "" when it is about none. Its
	// ToolUseID is the request's own id, which a call that asks twice does
	// not share. (EvPermissionDenied of no tool call) it is the block's
	// own id.
	ToolCallID string
	// PeerKind (EvPeerMessage): who sent the message.
	PeerKind koewire.ChatPeerKind
	// AllowAlways (EvPermissionRequested): «always allow» can be offered.
	// It builds the engine's options when Options is nil; with Options, the
	// session tells it from them (an allow_always option).
	AllowAlways bool
	// Options (EvPermissionRequested of no question): the options the agent
	// offers, with its own ids, kinds and names, which the session lists as
	// the request's (bounded) and answers by (PermissionAnswer.OptionID).
	// nil: the agent names none, and the session offers the engine's own
	// (PermissionOptionAllowOnce and its siblings).
	Options []koewire.PermissionOption
	// Approval (EvToolStarted, EvToolFinished) is how the engine approved
	// the call on its own, without asking: "" when it asked nothing or the
	// person answered.
	Approval Approval
	// Question (EvPermissionRequested): the request is a question with these
	// options.
	Question *koewire.Question
	// Files (EvFilesModified).
	Files []koewire.FileChange
	// Diff (EvToolStarted, EvToolUpdated, EvToolFinished) of a file edit,
	// shown as soon as it comes; nil keeps the one an earlier event gave.
	// The provider bounds it (linediff) and gives its path through RelPath.
	Diff *koewire.Diff
	// ToolKind (EvToolStarted, EvToolUpdated, EvToolFinished) is what the
	// call does, from the provider's one translation table, which its live
	// events and its History share; "" keeps the kind an earlier event of
	// the call gave (none: the chat shows no kind).
	ToolKind koewire.ChatToolKind
	// Locations (EvToolStarted, EvToolUpdated, EvToolFinished) are the
	// files the call works on, from structured fields of the agent, with
	// their paths as the agent gave them (absolute, or relative to the
	// session's folder): the session publishes each through RelPath, and
	// keeps the first 64 only. nil keeps the ones an
	// earlier event gave; an empty, non-nil list clears them.
	Locations []koewire.ToolLocation
	// CommandOutput (EvToolFinished) is what the command printed, with its
	// exit status. The chat shows its tail on every finished call of kind
	// execute (an empty one when nil), and on no other kind.
	CommandOutput *CommandOutput
	// Duration (EvToolFinished, EvPermissionDenied; EvThought that closes
	// its stretch) is how long the call, or the thinking, took, when the
	// agent gives it in a structured field (Codex's durationMs); nil
	// otherwise, and the engine measures it with its own clock.
	Duration *time.Duration
	// Plan (EvPlan) is the agent's plan, its entries in order.
	Plan []koewire.ChatPlanEntry
	// ThoughtDone (EvThought): the stretch of thinking ends with this part.
	ThoughtDone bool
	// TurnOpened (EvPromptFailed): the prompt was to open the turn.
	TurnOpened bool
	// Stopped (EvPromptFailed): a cancel withdrew the prompt, which is no
	// failure.
	Stopped bool
	// Dropped (EvTurnInterrupted): the agent dropped the turn unread.
	Dropped bool
	// Restart (EvEnded): the conversation ended to start a new one in the
	// same process (/clear, an in-process /resume), whose EvStarted
	// follows; the agent did not stop.
	Restart bool
	// FromTerminal (EvStarted): the agent terminal moved to this
	// conversation itself (one started or chosen in an on-demand terminal
	// such as OpenCode's), so it already shows it and is not ended as a
	// /clear's would be.
	FromTerminal bool
	// Held (EvPeerMessageHeld): a peer message waits for approval;
	// (EvElicitation) an elicitation is open.
	Held bool
	// Failure (EvProcessingFinished) is the agent's error when the turn
	// ended failed (Claude Code's StopFailure: rate_limit,
	// authentication_failed…); "" for a turn that ended well.
	Failure string
	// Signal (EvDialog, EvPeerMessageHeld, EvPermissionRequested,
	// EvElicitation) is where
	// the provider learned of the wait.
	Signal WaitSignal
	// Resolution (EvPermissionResolved): how the request closed, as far as
	// the provider knows.
	Resolution PermissionOutcome
	// External (EvFailed, EvProcessingFinished of a failed turn,
	// EvRetrying) is why
	// the turn failed when the failure is not the agent's (its usage limit,
	// its credentials, its service), as its provider classified it; "" when
	// it is the agent's or not known.
	External ExternalCause
	// RetryAt (EvFailed, EvProcessingFinished, EvRetrying) is when the agent's service said it can be used
	// again; zero when it did not say.
	RetryAt time.Time
	// Background (EvProcessingFinished) is the work the agent still runs
	// in the background as its turn ends, when BackgroundKnown: the agent
	// said what runs, maybe nothing (Claude Code's Stop hook). Without
	// BackgroundKnown the agent said nothing of it. Each piece of work's
	// end comes as an EvSubagentStopped with its id.
	Background      []BackgroundTask
	BackgroundKnown bool

	HookName string
	Raw      json.RawMessage
}

type PromptImage struct {
	Path, MIMEType string
	Data           []byte
}

// ImageChannel reports whether the active channel accepts image attachments.
type ImageChannel interface{ ImageInput() bool }

var ErrImageChannel = errors.New("provider: channel does not accept images")
