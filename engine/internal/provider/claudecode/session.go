// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/wire/koewire"
)

// session is a Claude Code session: the core's session
// (tuihooks.Session) of Claude Code's profile (claudeProfile), and its
// extension, which reads what Claude Code tells besides its hooks: its
// transcript (replies, usage, peer messages, local commands, subagents'
// refusals), its dialogs and input box on the screen, its status line, and
// its own hooks (extension.go). Prompts and answers are typed into its PTY
// (typing.go).
type session struct {
	*tuihooks.Session
	p    *Provider
	home string

	kb      *keyboard
	dialogs *dialogWatch
	// heldMessage: the last blocked report was a held message
	// (peerHeld(true)).
	heldMessage atomic.Bool

	wmu     sync.Mutex
	watcher *TranscriptWatcher
	// transcriptPoll is how often the watcher reads the transcript
	// (Options.TranscriptPoll).
	transcriptPoll time.Duration
	// subagents watch the own transcripts of the subagents that started
	// (watchSubagent), by agent id, for their refusals.
	subagents map[string]*TranscriptWatcher
	closed    bool

	// drop is the prompt the CLI last took and the watch for its turn
	// dropped after an Escape (dropwatch.go).
	drop dropWatch
	// elicitation: an MCP server's elicitation is open (its Elicitation
	// hook came, and no ElicitationResult, Stop or SessionEnd since): a
	// blocked report is about it (blockedBy), and no prompt is typed
	// (OwnAsking).
	elicitation atomic.Bool

	usage messageUsage

	// commands are the slash commands the engine typed for prompts that
	// the CLI has not shown what became of yet (localcommand.go).
	commands commandWatch
	// compactTurn: the compaction running is a /compact the engine typed
	// for a prompt, whose turn its manual PostCompact ends (no Stop
	// comes).
	compactTurn atomic.Bool

	// version is the CLI's, read when the session opened (zero: unknown).
	version agentkit.Version
}

// agentkit.Version is the version of the CLI the session runs, read when it
// opened; zero when it could not be read.
func (s *session) CLIVersion() agentkit.Version { return s.version }

// unpairedPrefix starts the id of a request no open call matched.
const unpairedPrefix = "claudecode-request-"

// newSession is a session of cfg, before its hook route and command: the
// core's session of Claude Code's profile (claudeProfile), with Claude's
// keyboard, and itself as its extension.
func newSession(cfg provider.SessionConfig, opts Options) *session {
	s := &session{home: opts.Home, kb: newKeyboard(opts.Typing), transcriptPoll: opts.TranscriptPoll}
	s.Session = tuihooks.NewSession(claudeProfile(), cfg, tuihooks.SessionOptions{Keyboard: s.kb.Keyboard, Logger: opts.Logger, Extension: s})
	s.dialogs = newDialogWatch(opts.DialogPoll, s.dialogChanged, s.typePrompt, s.Asking)
	s.kb.dropped = func(box string) { s.boxDropped(box) }
	return s
}

// Attached watches the CLI's terminal for its dialogs
// (tuihooks.Extension).
func (s *session) Attached(pty provider.PTY) {
	s.dialogs.attach(pty)
}

// OwnAsking reports an MCP server's elicitation, which is no request of the
// session's (tuihooks.Extension). A CLI that reports its state says it is
// blocked too.
func (s *session) OwnAsking() bool { return s.elicitation.Load() }

// InputText is what the CLI's input box holds, read from the screen.
func (s *session) InputText() (string, bool) {
	p, err := s.kb.Terminal()
	if err != nil {
		return "", false
	}
	return boxState(p)
}

var _ provider.InputReader = (*session)(nil)

// DiscardInput marks the CLI's input box as holding text of the engine's:
// the next prompt empties it first (keyboard.Clear).
func (s *session) DiscardInput() {
	s.kb.Lock()
	defer s.kb.Unlock()
	s.kb.Left()
}

var _ provider.InputDiscarder = (*session)(nil)

// peerHeld reports that a peer message waits for approval in the CLI's
// terminal, or no longer does (programstatus.go).
func (s *session) peerHeld(held bool) {
	s.Queue.Push(provider.Event{Kind: provider.EvPeerMessageHeld, Time: time.Now(), Held: held, Signal: provider.SignalProtocol})
}

// dialogChanged reports the CLI's dialog to the engine, with where it was
// read (dialogWatch.check).
func (s *session) dialogChanged(d provider.Dialog, sig provider.WaitSignal) {
	s.Queue.Push(provider.Event{Kind: provider.EvDialog, Time: time.Now(), Dialog: d, Signal: sig})
}

// BeforeHook is what Claude's session does on an accepted hook before the
// core follows its requests and translates it (tuihooks.Extension), and
// reports false for one that gives no events. The transcript is read up to
// date first in two places: before a turn ends (TurnEnding), and before a
// SendMessage call so the text written before it comes first.
func (s *session) BeforeHook(ev tuihooks.HookEvent) bool {
	switch ev.HookEventName {
	case "SessionStart":
		if ev.TranscriptPath != "" {
			s.watchTranscript(ev.TranscriptPath)
		}
		if !s.dialogs.hasStarted() {
			s.holdStart()
		}
		s.dialogs.sessionStarted()
	case "Interrupt", "Elicitation", "ElicitationResult":
		// Claude Code's own hooks (extension.go).
		if !s.onClaudeHook(ev) {
			return false
		}
	case "Stop", "StopFailure":
		// The turn ended (EndTurn): the Escape found it done, nothing was
		// dropped.
		s.drop.ended()
	case "SessionEnd":
		// The conversation's last lines are read before its end.
		s.releaseTranscript(ev.TranscriptPath)
		s.elicitation.Store(false)
		s.drop.ended()
		s.stopSubagentWatches()
		// The conversation ended (/clear, /resume, the CLI's exit): the
		// commands typed into it get no record in the next one.
		s.commands.reset()
	case "UserPromptSubmit":
		// A slash command the CLI starts a turn for (a skill, a custom
		// command) is reported as any prompt: it leaves the watch. Then
		// the core reads whether the prompt opens a turn (promptOfATurn).
		s.commands.remove(UnwrapPasted(ev.Prompt))
	case "SubagentStart":
		s.watchSubagent(ev.AgentID, ev.TranscriptPath)
	case "PreCompact":
		if ev.Trigger == "manual" {
			// The CLI took a /compact, which sends no UserPromptSubmit: the
			// engine typed it, or the user did in the terminal. It is the
			// prompt the CLI puts back in its box if it drops the compaction
			// (testdata/interrupt/compact).
			text := compactCommand(ev.CustomInstructions)
			s.drop.took(text, "", ev.PromptID, true)
			// One the engine typed opened a turn in the session: the CLI
			// took it (as a local command's record says, localcommand.go),
			// and its PostCompact ends that turn.
			typed := s.commands.remove(text)
			s.compactTurn.Store(typed)
			if typed {
				s.promptTaken(text)
			}
		}
	case "PostCompact":
		if ev.Trigger == "manual" && ev.AgentID == "" {
			// The /compact ended; it has no Stop. An automatic one is part
			// of the turn that runs. Its turn ends after the hook's events
			// (AfterHook).
			s.drop.ended()
		}
	case "PreToolUse":
		if ev.AgentID == "" {
			// The model answered with a tool: the CLI keeps the turn.
			s.drop.answer(ev.PromptID)
			// What the agent wrote before the call (its thinking, its
			// text) comes before the call, as in its transcript.
			s.flushTranscript()
		}
		if ev.ToolName == sendMessageToolName {
			s.flushTranscript()
		}
	case "PermissionRequest":
		// A subagent that started before the engine watched it.
		s.watchSubagent(ev.AgentID, ev.TranscriptPath)
	}
	return true
}

// AfterHook ends the turn of a /compact once its PostCompact's events
// went (tuihooks.Extension): the manual compaction of the main thread
// ended, and it has no Stop.
func (s *session) AfterHook(ev tuihooks.HookEvent) {
	if ev.HookEventName == "PostCompact" && ev.Trigger == "manual" && ev.AgentID == "" {
		s.compactEnded()
	}
}

// Translated pairs a prompt the CLI took with its transcript line, and
// remembers it as the prompt the CLI puts back in its box if it drops the
// turn (tuihooks.Extension).
func (s *session) Translated(ev tuihooks.HookEvent, pe *provider.Event) {
	// A terminal prompt gets its message id from the core after the hook.
	// An acknowledgement of a chat prompt must not consume the draft the
	// CLI restored, or keys another device typed after its Enter.
	if ev.HookEventName == "UserPromptSubmit" && ev.AgentID == "" && ev.MessageID == "" &&
		(pe.Kind == provider.EvPromptSubmitted || pe.Kind == provider.EvPromptAbsorbed) {
		s.kb.InputAccepted()
	}
	if pe.Kind == provider.EvPromptSubmitted {
		// A prompt typed in the terminal got its id from the core: its
		// transcript line gets the same one in the history.
		s.prompts().submitted(s.Config.SessionID, pe.Text, pe.MessageID)
	}
	if pe.Kind == provider.EvPromptAbsorbed && ev.HookEventName == "UserPromptSubmit" {
		// A prompt the running turn took (promptOfATurn): its transcript
		// line pairs with it.
		s.prompts().submitted(s.Config.SessionID, pe.Text, pe.MessageID)
	}
	if pe.Kind == provider.EvPeerMessage && ev.HookEventName == "UserPromptSubmit" && ev.MessageID == "" {
		// A prompt the app typed with no id of the engine's (SendPrompt
		// paired the others): its transcript line (Injected, the same
		// body) gets the live item's id in the history.
		s.prompts().submitted(s.Config.SessionID, pe.Text, pe.ID)
	}
	if ev.HookEventName == "UserPromptSubmit" && (pe.Kind == provider.EvPromptSubmitted || pe.Kind == provider.EvPeerMessage) {
		// The prompt the CLI took, as typed, which it puts back in its
		// box if it drops the turn.
		id := pe.MessageID
		if pe.Kind == provider.EvPeerMessage {
			id = ev.MessageID
		}
		s.drop.took(ev.Prompt, id, ev.PromptID, true)
	}
}

// holdStart holds the events of the process's first SessionStart (its
// EvStarted) until the CLI takes input: its screen shows the input box and
// no dialog (dialogWatch.awaitInput), or another hook of the CLI's comes.
// Until then the session is still starting, so nothing is typed into a
// dialog the CLI shows at its start, and that dialog is one of its start
// (startup_dialog). A terminal whose screen cannot be read holds nothing.
func (s *session) holdStart() {
	s.Queue.HoldStart(s.dialogs.awaitInput, s.dialogs.stopAwaiting)
}

// onStatusLine reports the subscription windows of the status line's
// data to the engine's meter.
func (s *session) onStatusLine(r provider.SubscriptionReport) {
	s.Queue.Push(provider.Event{Kind: provider.EvSubscriptionUsage, Time: time.Now(), Subscription: &r})
}

// ReadHistory is the conversation of the session's transcript (history.go;
// tuihooks.Extension).
func (s *session) ReadHistory(context.Context) ([]koewire.ChatItem, error) {
	// What the watcher has not read yet is paired first (promptIDs), so a
	// line names its prompt as the live chat does.
	s.flushTranscript()
	return LoadHistory(TranscriptPath(s.home, s.Config.Cwd, s.AgentSessionID()), s.Config.SessionID, s.Config.Cwd, provider.HistoryItemLimit, TailWindowBytes, s.prompts().get), nil
}

// PromptItem is the transcript line uuid of the prompt sent under
// messageID (provider.PromptItems), once its line was read.
func (s *session) PromptItem(messageID string) string {
	s.flushTranscript()
	return s.prompts().key(messageID)
}

// prompts is the provider's record of prompt ids (nil for a session made
// without its provider, in tests).
func (s *session) prompts() *promptIDs {
	if s.p == nil {
		return nil
	}
	return &s.p.prompts
}

// watchTranscript follows the conversation's transcript, replacing a watcher
// of another path (a /clear or a spurious SessionStart changes it), which
// reads its file to the end first (releaseTranscript) when no SessionEnd let
// it go.
func (s *session) watchTranscript(path string) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if s.closed || (s.watcher != nil && s.watcher.Path() == path) {
		return
	}
	if old := s.watcher; old != nil {
		// Its last lines go before the next file's. Outside wmu: what it
		// reads may end a subagent's watch.
		s.watcher = nil
		s.wmu.Unlock()
		old.Finish()
		s.wmu.Lock()
		if s.closed || s.watcher != nil {
			return
		}
	}
	s.watcher = WatchTranscript(path, s.transcriptPoll, s.onTranscript)
}

// releaseTranscript lets go of the transcript of the conversation that
// ended (its SessionEnd names it): the watch reads the file to its end
// first (TranscriptWatcher.Finish), so the conversation's last lines (the
// turn's last reply and usage, written after its Stop) are its events,
// before its end, however soon the next conversation starts. The watch of
// another file is not this conversation's and stays.
func (s *session) releaseTranscript(path string) {
	s.wmu.Lock()
	w := s.watcher
	if w == nil || w.Path() != path {
		s.wmu.Unlock()
		return
	}
	s.watcher = nil
	s.wmu.Unlock()
	w.Finish()
}

// watchSubagent follows the own transcript of subagent agentID of the
// conversation whose transcript is conversation (the hook's; the watched
// one when the hook gives none), once: a refusal of the subagent's request
// in the terminal is written only there (ParseSubagentLine), and closes
// that request while the subagent goes on.
func (s *session) watchSubagent(agentID, conversation string) {
	if agentID == "" {
		return
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if s.closed || s.subagents[agentID] != nil {
		return
	}
	if conversation == "" && s.watcher != nil {
		conversation = s.watcher.Path()
	}
	path := SubagentTranscriptPath(conversation, agentID)
	if path == "" {
		return
	}
	if s.subagents == nil {
		s.subagents = map[string]*TranscriptWatcher{}
	}
	s.subagents[agentID] = WatchSubagentTranscript(path, 0, s.onSubagentTranscript)
}

// onSubagentTranscript closes a subagent's request refused in the
// terminal. The CLI gives the refusal to the subagent, which goes on: the
// main turn does not end with it (no EvToolRejected).
func (s *session) onSubagentTranscript(te TranscriptEvent) {
	if te.Kind == TranscriptToolRejected {
		s.Resolved(nil, provider.PermissionDenied, s.Requests.Ended(te.ToolUseID))
	}
}

// stopSubagentWatch ends the watch of subagent agentID's transcript (its
// task ended).
func (s *session) stopSubagentWatch(agentID string) {
	s.wmu.Lock()
	w := s.subagents[agentID]
	delete(s.subagents, agentID)
	s.wmu.Unlock()
	if w != nil {
		w.Stop()
	}
}

// stopSubagentWatches ends every subagent's watch (the conversation
// ended).
func (s *session) stopSubagentWatches() {
	s.wmu.Lock()
	ws := s.subagents
	s.subagents = nil
	s.wmu.Unlock()
	for _, w := range ws {
		w.Stop()
	}
}

func (s *session) flushTranscript() {
	s.wmu.Lock()
	w := s.watcher
	s.wmu.Unlock()
	if w != nil {
		w.Flush()
	}
}

// onTranscript turns what the transcript adds into provider events: every
// assistant text is a reply (the single source of replies), every thinking
// block a whole stretch of thought, and the refusals, peer messages,
// continuations and token use hooks do not report. Tool calls and results
// come from the hooks.
func (s *session) onTranscript(te TranscriptEvent) {
	// The turn the lines from here on are of, for the answers read after
	// them (dropwatch.go).
	s.drop.lineOf(te.PromptID)
	ev := provider.Event{Time: time.Now(), AgentSessionID: s.AgentSessionID()}
	switch te.Kind {
	case TranscriptAssistantText:
		ev.Kind, ev.Text, ev.ID = provider.EvResponse, te.Text, te.ID
		// Unless a Stop emitted it already: then its line takes the
		// emitted reply's id.
		s.Reply.Read(ev, s.Queue.Push, s.prompts().replied)
		return
	case TranscriptThought:
		// The CLI writes a thinking block once it is done: the stretch is
		// whole, with the time its lines tell.
		ev.Kind, ev.Text, ev.ID, ev.ThoughtDone, ev.Duration = provider.EvThought, te.Text, te.ID, true, te.Took
	case TranscriptPeerMessage:
		s.Reply.PromptRead()
		if te.Queued {
			// An injected message the running turn took: no turn opens.
			ev.Kind, ev.Text, ev.PeerKind, ev.Source, ev.ID = provider.EvPeerMessage, te.Peer.Body, te.PeerKind, te.Peer.PeerName, te.ID
			break
		}
		// The agent starts a turn for a message it did not queue: the session opens
		// a background turn when idle, or marks the open one mixed.
		now := time.Now()
		s.Queue.Push(provider.Event{Kind: provider.EvBackgroundTurnStarted, Time: now, AgentSessionID: ev.AgentSessionID})
		s.Queue.Push(provider.Event{Kind: provider.EvProcessingStarted, Time: now, AgentSessionID: ev.AgentSessionID})
		ev.Kind, ev.Text, ev.PeerKind, ev.Source, ev.ID = provider.EvPeerMessage, te.Peer.Body, te.Peer.peerKind(), te.Peer.PeerName, te.ID
	case TranscriptUserPrompt:
		s.Reply.PromptRead()
		if !te.Queued {
			s.prompts().written(s.Config.SessionID, te.Text, te.ID)
			return
		}
		if !s.absorbPrompt(te, &ev) {
			return
		}
	case TranscriptTaskEnded:
		// A subagent ended (or a background command, which no subagent
		// list holds): it leaves the running subagents, and its requests
		// close, even when its SubagentStop never came.
		s.stopSubagentWatch(te.ID)
		s.Resolved(nil, provider.PermissionClosed, s.Requests.AgentEnded(te.ID))
		ev.Kind, ev.SubagentID = provider.EvSubagentStopped, te.ID
	case TranscriptContinuedIn:
		ev.Kind, ev.AgentSessionID = provider.EvContinuedIn, te.SessionID
	case TranscriptLocalCommand:
		s.localCommandDone()
		return
	case TranscriptUsage:
		// An assistant message: the model answered, and the CLI keeps the
		// turn (dropwatch.go).
		s.drop.lineAnswered()
		u, ok := s.usage.add(te.Usage)
		if !ok {
			return
		}
		ev.Kind, ev.Usage = provider.EvUsage, &u
	default:
		return
	}
	s.Queue.Push(ev)
}

// absorbPrompt fills ev for a prompt the user wrote while the agent worked
// and the running turn took (EvPromptAbsorbed), or reports false when the
// hook already reported it. The engine's provenance gives it its client id
// (and is consumed, as by the hook); with none, it is named by its line,
// as the history names it.
func (s *session) absorbPrompt(te TranscriptEvent, ev *provider.Event) bool {
	if s.prompts().absorbed(s.Config.SessionID, te.Text, te.ID, "") {
		return false
	}
	var pc provider.PromptContext
	if s.Host != nil {
		pc = s.Host.PromptSubmitted(s.Config.SessionID, te.Text)
	}
	id := te.ID
	if pc.MessageID != "" {
		s.prompts().absorbed(s.Config.SessionID, te.Text, te.ID, pc.MessageID)
		id = pc.MessageID
	}
	ev.Kind, ev.Text, ev.MessageID = provider.EvPromptAbsorbed, te.Text, id
	return true
}

// Closing ends the transcript's watches, the dialog watch and the drop
// watch, and forgets the session's prompt ids (tuihooks.Extension).
func (s *session) Closing() {
	// The project's servers' file goes with the session (writeMCPConfig).
	_ = removeMCPConfig(s.Config)
	s.prompts().forget(s.Config.SessionID)
	s.drop.disarm()
	s.dialogs.close()
	s.wmu.Lock()
	s.closed = true
	w := s.watcher
	s.watcher = nil
	s.wmu.Unlock()
	// The reader may need wmu to end a subagent's watch before it exits.
	if w != nil {
		w.Stop()
	}
	s.stopSubagentWatches()
}

// TerminalYesKeys implements provider.TerminalYes: an MCP tool is allowed
// once, or with «don't ask again», which the engine's ask rule outlives;
// «3» refuses it.
func (s *session) TerminalYesKeys() string { return "12" }
