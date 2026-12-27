// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/term"
)

// Profile is one agent whose own terminal interface runs in the session's
// PTY and reports through hooks: what the core is told of it to launch it,
// install and read its hooks, follow its reports and reach it. Every value
// the core takes from an agent is here; what the agent does beyond them
// (its screen, its transcript, its own commands) stays its provider's.
type Profile struct {
	// App is the agent's OSC 7501 app id, and AtRest the states it reports
	// at rest (ProgramStatus). WentOnGrants: working after blocked closes
	// the request the agent showed, granted (Session.OnProgramStatus); an
	// agent whose requests close on a channel of its own leaves it false.
	App          string
	AtRest       []string
	WentOnGrants bool
	// Launch is the agent's command in the session's terminal.
	Launch func(LaunchInput) (term.Spec, error)
	// MinVersion is the oldest CLI the profile was recorded with, and
	// Systems the operating systems (runtime.GOOS) its recordings passed
	// on, for an agent the engine also runs another way (an ACP agent's
	// terminal, which its catalogue entry chooses by them); zero for an
	// agent whose provider checks its CLI itself.
	MinVersion agentkit.Version
	Systems    []string
	// Hooks is how its hooks reach it, and Events its event table: the
	// hooks it is given, each from the version that knows it.
	Hooks  HookInstall
	Events []HookSpec
	// Restarts is its in-place restart rule (the route's and the
	// translator's), and Answers how its hooks read for the engine's
	// answers (HookRouteConfig).
	Restarts Restarts
	Answers  Answers
	// Translation is how its hooks read for the translator.
	Translation Translation
	// Requests is how a permission request is paired with its call, and
	// UnpairedPrefix starts the id of one no open call matched.
	Requests       Pairing
	UnpairedPrefix string
	// InTurnLimit is the most characters of an in-turn message the agent
	// gives the model inline (Session.SendInTurn); 0: no limit.
	InTurnLimit int
	// CleanReply is the agent's cleaning of a reply's text
	// (FinalReply.Clean); nil cleans nothing.
	CleanReply func(string) string
	// Prompt, Permission and Cancel are how a prompt, the answer to a
	// permission request and a cancel reach the agent; Questions, how the
	// agent asks the person a question.
	Prompt, Permission, Cancel Channel
	Questions                  QuestionChannel
	// Keys are the agent's answers as typed in its terminal, for the
	// Permission channel and its own question tool.
	Keys TerminalKeys
	// Files are the session's files the agent is given beside its hook
	// file, and Input the names of its input file's commands
	// (ChannelInputFile).
	Files SessionFiles
	Input InputCommands
}

// SessionFiles are the names of the files a session makes for its agent
// in its own folder (HookInstall.File, HookInstall.Folder), which goes
// with the session. The session makes them before the launch, which
// names them to the CLI (LaunchInput).
type SessionFiles struct {
	// Input is the agent's input file (InputFile), made when the profile's
	// Prompt or Permission is ChannelInputFile.
	Input string
	// Stream, when set, is the agent's stream-json output: a FIFO the
	// session makes (OpenStreamPipe) and reads (ReadStream) as long as it
	// runs, handing what it gives to its extension.
	Stream string
}

// TerminalKeys are the keys that answer an agent's dialogs in its
// terminal, measured on its CLI: the keys typed, then the presses after
// each a pause (Keyboard.Press). Keys "" types nothing.
type TerminalKeys struct {
	// Permission answers a permission request; question: the request is
	// the agent's own question tool's, alwaysRule: it offered a rule to
	// keep (Request.Suggested).
	Permission func(a provider.PermissionAnswer, question, alwaysRule bool) (keys string, then []string, err error)
	// Question answers its own question tool with one of its options.
	Question func(a provider.QuestionAnswer) (keys string, then []string, err error)
	// Cancel, when set, is the key that cancels the agent's turn, which
	// the session presses itself (Session.Cancel) once per cancel, only
	// while a turn runs, and never twice within CancelRepeat; "" leaves
	// the cancel to the extension (Extension.CancelTurn).
	Cancel string
}

// Channel is a way the engine reaches the agent.
type Channel int

const (
	// ChannelTerminal: typed into the agent's terminal by the session's
	// Keyboard, with the keys its provider measured.
	ChannelTerminal Channel = iota
	// ChannelInputFile: written to the agent's input file (InputFile),
	// which the agent reads as it runs: a prompt as its Submit command, an
	// answer as its Answer command.
	ChannelInputFile
)

// QuestionChannel is how an agent asks the person a question.
type QuestionChannel int

const (
	// QuestionsOwnTool: with its own question tool, whose request opens as
	// a permission request does and is answered on the Permission channel.
	QuestionsOwnTool QuestionChannel = iota
	// QuestionsEngine: with the engine's ask_user tool
	// (provider.EngineQuestions), which the engine answers itself; the
	// session answers none (AnswerQuestion).
	QuestionsEngine
)

// LaunchInput is what a profile's Launch is given.
type LaunchInput struct {
	// Config is the session's configuration.
	Config provider.SessionConfig
	// Resume is the conversation the agent resumes; New, the id of the
	// new conversation it starts when Resume is "".
	Resume, New string
	// HookFile is the session's hook file (HookInstall.Write), which the
	// launch names to the CLI as the profile's Hooks say.
	HookFile string
	// InputFile is the session's input file (SessionFiles.Input), and
	// StreamFile the agent's stream (SessionFiles.Stream); "" when it has
	// none.
	InputFile, StreamFile string
	// Executable is the CLI, "" its default name; Shell, the login shell
	// that runs it, "" the user's; Env, what is added to its environment.
	Executable, Shell string
	Env               []string
}

// HookSettings is the settings' hooks of a session whose hooks POST to
// url, for a CLI of version v: the profile's event table, installed as its
// Hooks say.
func (p *Profile) HookSettings(url string, v agentkit.Version) (map[string][]HookMatcher, error) {
	return p.Hooks.Hooks(url, p.Events, v)
}

// Route is cfg with the profile's in-place restart rule and how its hooks
// read for the engine's answers.
func (p *Profile) Route(cfg HookRouteConfig) HookRouteConfig {
	cfg.Restarts, cfg.Answers = p.Restarts, p.Answers
	return cfg
}

// Translator is the translator of a session in folder cwd, with the
// profile's values.
func (p *Profile) Translator(cwd string) *Translator {
	return &Translator{Translation: p.Translation, Cwd: cwd, Pairing: p.Requests, RestartEnds: p.Restarts.Ends}
}
