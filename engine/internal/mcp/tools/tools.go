// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package tools is the engine's side of `koecode mcp`: the handler of
// mcp.call, which runs a tool of the catalogue (internal/mcp/catalog) for
// the session or the plan agent that calls.
//
// The caller is what the engine found by the ancestry of the connection's
// process (rpc.Principal, set by the admission of the local socket with
// host.OwnerOf): a session, or a plan agent's job (Principal.Job).
// Nothing in the call names it, and its catalogue role comes from it on every call, never from
// KOECODE_SESSION_ROLE. Only the session role of x-auth reaches mcp.call.
//
// Each tool answers with texts in English for the agent. A tool's own failure
// is a result with is_error, never an rpc error, so the agent reads it.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/domain/processes"
	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// Deps is what the tools use. A tool whose area is missing (nil) answers
// with an error result.
type Deps struct {
	Log *slog.Logger
	// Sessions are the engine's sessions and projects (the session Manager).
	Sessions Sessions
	// Tasks is the task store.
	Tasks *tasks.Store
	// Knowledge is the knowledge base.
	Knowledge *knowledge.Store
	// Processes are the project processes.
	Processes *processes.Service
	// MCPConfig is the MCP configuration (*mcpconfig.Service), which
	// Koe's MCP server tools share with the mcp_config.* methods. Nil:
	// they answer with an error.
	MCPConfig MCPConfig
	// Lifecycle starts, stops and deletes sessions (session.Manager).
	Lifecycle Lifecycle
	// Agents is the engine's agent catalogue, the one agents.list serves:
	// list_agents and create_session's `agent` and `model`. Nil:
	// list_agents fails, and create_session takes neither.
	Agents provider.AgentCatalog
	// AgentSettings are the user's agent settings (*agentsettings.Store):
	// the default agents and what list_agents says of each. Nil: Claude
	// Code is the default of both, every agent shows in «New session» and
	// plans may use those that run unattended.
	AgentSettings AgentSettings
	// Input is the sessions' input gate (session.Manager): open_session
	// {open: false} and a first prompt wait on it. Nil: they fail.
	Input Input
	// Devices makes the device rpcs (*devices.Service).
	Devices Devices
	// Loopback is the same port table used by the device mirror and CONNECT.
	Loopback *loopback.Listeners
	// WebViews clears a session's web view when its page goes to a browser
	// (the session Manager).
	WebViews WebViews
	// Pages serves a local file or folder that open_webview opens
	// (*localpages.Pages). Nil: open_webview takes web URLs only.
	Pages LocalPages
	// Files lets a session's clients read and save the file open_file opens,
	// also outside the session's folder (*files.Opened).
	Files OpenedFiles
	// Voice is what end_voice_mode reads and writes of a session (the
	// session Manager). Nil: end_voice_mode answers with an error.
	Voice Voice
	// Plans is the plans' service, which the plan tools share with the plan.*
	// methods.
	Plans *plans.Service
	// TemplatesDir is the folder of the engine's plan templates, in its
	// data (plan_templates). "": the engine has none of its own.
	TemplatesDir string
	// Jobs are the plan agents' live jobs. Nil: no job is alive, and a
	// caller with a job is refused.
	Jobs plans.Jobs
	// Launcher starts plans (start_plan; the plan run service). Nil:
	// start_plan fails.
	Launcher Launcher
	// Steps runs the plans made of steps (the plan run service): the
	// report of a step's agent and its owner's decisions on a stopped
	// step. Nil: finish_step, answer_step and skip_step fail.
	Steps Steps
	// SessionRole is the catalogue role of a session: orchestrator for Koe,
	// standard for the rest. Nil: every session is standard.
	SessionRole func(sessionID string) catalog.Role
	// Organizer changes projects and sessions for Koe's organisation tools
	// (session.Manager). Nil: they answer with an error.
	Organizer Organizer
	// Chats reads the sessions' chats and last activity for Koe's
	// get_sessions_overview and get_session_history (session.Manager). Nil:
	// the overview has no reply, subagents nor activity, and the history
	// answers with an error.
	Chats Chats
	// Decisions is Koe's decision inbox (autonomy.DecisionService). Nil:
	// the inbox tools answer with an error.
	Decisions Decisions
	// KoeMessages keeps what Koe tells the user with inform_user and
	// alerts them (alerts.Service). Nil: inform_user answers with an
	// error.
	KoeMessages KoeMessages
	// TurnOpening is what opened a session's current turn
	// (session.Manager.TurnOpening), for record_user_answer, Koe's plan
	// rules and Koe's sends. Nil: no turn counts as the user's.
	TurnOpening TurnOpening
	// PlanActions are the checks by Koe's plan rules on integrate_plan and start_plan when Koe
	// calls them in a turn the user did not open (autonomy.DecisionService).
	// Nil: Koe acting alone is refused them.
	PlanActions PlanActions
	// Pause turns «Pause Koe» on or off for pause_koe
	// (autonomy.DecisionService). Nil: pause_koe answers with an error.
	Pause Pause
	// Messages sends send_message's messages (messages.Service). Nil:
	// send_message answers with an error.
	Messages Messages
	// KoeSends is Koe's step before what it sends (send_message from Koe,
	// answer_question; autonomy.KoeSendService). Nil: Koe's
	// send_message goes as any session's, and answer_question answers
	// with an error.
	KoeSends KoeSends
	// NativeAddress is the address of a Claude Code session for Claude
	// Code's own SendMessage, which list_recipients shows. Nil: its name.
	NativeAddress func(s koewire.Session) string
	// Questions asks ask_user's questions (session.Manager). Nil: ask_user
	// answers with an error.
	Questions Questions
	// Approvals asks the user about the calls of the tools that always ask
	// (session.Manager). Nil: a call that would ask is refused.
	Approvals Approvals
	// ContextChanged hears a project's context changed by its main session
	// through project_context (autonomy.Service.ProjectContextChanged:
	// the user's log and Koe's wake). Nil: the change is only saved.
	ContextChanged func(autonomy.LogProjectContextChange)
}

// Sessions is what the tools read of the engine's sessions and projects.
type Sessions interface {
	Session(id string) (koewire.Session, bool)
	Sessions() []koewire.Session
	// SessionWaits is Sessions with the date each session that waits for
	// the user (session.WaitOf) began waiting, read at the same moment.
	SessionWaits() ([]koewire.Session, map[string]time.Time)
	Project(id string) (koewire.Project, bool)
	Projects() []koewire.Project
}

// Call is one tool call: who calls and its context, which ends when the
// connection of koecode mcp closes.
type Call struct {
	Ctx context.Context
	// Role is the caller's catalogue role, resolved by the engine (the zero
	// value is standard).
	Role catalog.Role
	// Session is the calling session's id, found by ancestry; empty for a
	// plan agent.
	Session string
	// Job is the calling plan agent's job (plans.AgentJob.ID); empty for a
	// session.
	Job string
	// Budget is how many bytes the result may take encoded
	// (rpc.Call.ResultBudget; 0 is no limit).
	Budget int
}

// Args are a tool's arguments, as the agent sent them (decoded JSON), already
// checked against the tool's input schema.
type Args map[string]any

// toolFunc runs one tool.
type toolFunc func(c Call, args Args) *koewire.McpCallResult

// Tools runs the catalogue's tools.
type Tools struct {
	deps  Deps
	log   *slog.Logger
	funcs map[string]toolFunc

	// ctx ends the work the tools leave running after a call returns (the
	// wait for what became of a first message queued behind its folder's
	// trust); wg waits for it. Close cancels and waits.
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	mu     sync.Mutex
	closed bool
}

// New makes the tools on deps.
func New(deps Deps) *Tools {
	t := &Tools{deps: deps, log: deps.Log, funcs: map[string]toolFunc{}}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	if t.log == nil {
		t.log = slog.New(slog.DiscardHandler)
	}
	t.addTaskTools()
	t.addKnowledgeTools()
	t.addGuideTools()
	t.addProcessTools()
	t.addMCPServerTools()
	t.addSessionTools()
	t.addSessionAgentTools()
	t.addMessageTools()
	t.addFootprintTools()
	t.addOrganizationTools()
	t.addKoeSessionTools()
	t.addDeviceTools()
	t.addVoiceTools()
	t.addPlanTools()
	t.addPlanStatus()
	t.addAgentTools()
	t.addDecisionTools()
	t.addInformUser()
	t.addKoePauseTools()
	t.funcs[catalog.AskUserTool] = t.askUserTool
	return t
}

// Register makes the tools on deps and registers mcp.call on reg. The
// caller closes them (Close) when the engine stops.
func Register(reg *rpc.Registry, deps Deps) *Tools {
	t := New(deps)
	rpc.Handle(reg, koewire.RPCMcpCall, t.handle)
	return t
}

// Close ends the work the tools left running after their calls and waits
// for it. Calls made afterwards still answer, but leave nothing running.
func (t *Tools) Close() {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	t.cancel()
	t.wg.Wait()
}

// background runs fn after the call returns, until it ends or Close ends
// t.ctx. Once the tools are closed fn runs at once instead, on the ended
// context, so it gives up straight away.
func (t *Tools) background(fn func()) {
	t.mu.Lock()
	closed := t.closed
	if !closed {
		t.wg.Add(1)
	}
	t.mu.Unlock()
	if closed {
		fn()
		return
	}
	go func() {
		defer t.wg.Done()
		fn()
	}()
}

// handle is mcp.call.
func (t *Tools) handle(c rpc.Call, p *koewire.McpCallParams) (*koewire.McpCallResult, error) {
	caller, err := t.caller(c.Principal)
	if err != nil {
		return nil, err
	}
	tool, ok := catalog.Lookup(p.Tool)
	if !ok {
		return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%s", catalog.NotAvailable(p.Tool))
	}
	if !caller.Role.Allows(tool.Name) {
		// Outside the caller's role: NotAvailable, never a success.
		return Failure(catalog.NotAvailable(tool.Name)), nil
	}
	args := Args(p.Arguments)
	if args == nil {
		args = Args{}
	}
	if err := tool.CheckArguments(args); err != nil {
		return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%s", err.Error())
	}
	caller.Ctx, caller.Budget = c.Ctx, c.ResultBudget
	if refusal := t.approve(caller, tool.Name, args); refusal != "" {
		return Failure(refusal), nil
	}
	return t.Run(caller, tool.Name, args), nil
}

// caller is who calls mcp.call and its role, resolved again on every call:
// koecode mcp keeps its connection open, and a plan agent's job may have
// ended or Koe's session changed since the last one.
func (t *Tools) caller(p *rpc.Principal) (Call, error) {
	if p == nil || p.Role != rpc.RoleSession {
		// x-auth lets only the session role in; this is the second lock.
		return Call{}, rpc.Errorf(koewire.RPCErrorCodeUnauthorized, "only a process of a KoeCode session may call the koecode tools")
	}
	switch {
	case p.Job != "":
		var job plans.AgentJob
		ok := false
		if t.deps.Jobs != nil {
			job, ok = t.deps.Jobs.Job(p.Job)
		}
		if !ok {
			return Call{}, rpc.Errorf(koewire.RPCErrorCodeUnauthorized, "the plan agent's job %s has ended", p.Job)
		}
		return Call{Role: job.Role, Job: job.ID}, nil
	case p.Session != "":
		role := catalog.RoleStandard
		if t.deps.SessionRole != nil {
			if r := t.deps.SessionRole(p.Session); r != "" {
				role = r
			}
		}
		return Call{Role: role, Session: p.Session}, nil
	}
	return Call{}, rpc.Errorf(koewire.RPCErrorCodeUnauthorized, "only a process of a KoeCode session may call the koecode tools")
}

// Run runs the tool name of the catalogue for c with args, already checked.
// A tool that panics answers with an error result; the engine goes on.
func (t *Tools) Run(c Call, name string, args Args) (res *koewire.McpCallResult) {
	if c.Ctx == nil {
		c.Ctx = context.Background()
	}
	fn, ok := t.funcs[name]
	if !ok {
		// Every tool of the catalogue has a function (TestEveryToolHasAFunction):
		// only a name outside it gets here.
		return Failure(catalog.NotAvailable(name))
	}
	defer func() {
		if r := recover(); r != nil {
			t.log.Error("koecode tool panicked", "tool", name, "session", c.Session, "panic", r)
			res = Failure(fmt.Sprintf("Tool '%s' failed: internal error", name))
		}
	}()
	return fn(c, args)
}

// resolveProject is the project named by query (UUID or exact name,
// regardless of case), else the calling session's; failure is the error's
// text.
func (t *Tools) resolveProject(sessionID, query string) (koewire.Project, string) {
	if query != "" {
		if p, ok := t.findProjectStrict(query); ok {
			return p, ""
		}
		return koewire.Project{}, "project '" + query + "' not found (use UUID or exact name)"
	}
	if s, ok := t.deps.Sessions.Session(sessionID); ok && s.ProjectID != nil {
		if p, ok := t.deps.Sessions.Project(*s.ProjectID); ok {
			return p, ""
		}
	}
	return koewire.Project{}, "this session has no project; pass `project` (UUID or exact name)"
}

// toolBody is one tool's work: its result, or the error whose text
// (errorText) follows the tool's failure heading.
type toolBody func(c Call, args Args) (*koewire.McpCallResult, error)

// jsonBody is the work of a tool whose response is shown as JSON.
type jsonBody func(c Call, args Args) (map[string]any, error)

// toolSpec is what a tool checks before its body runs, and how its
// failures read.
type toolSpec struct {
	// required are string arguments that must be there and not empty:
	// without one the call fails with «Missing required parameter: <key>».
	required []string
	// unavailable says what the engine lacks for the tool now, "" when
	// nothing; nil never lacks anything.
	unavailable func() string
	// failed heads a failure's text for the call's arguments; nil is
	// «<name> failed: ».
	failed func(Args) string
}

// toolFailure is a tool's refusal in words for the agent, after the tool's
// failure heading.
type toolFailure string

func (f toolFailure) Error() string { return string(f) }

// bareFailure is a refusal whose text is the whole result, without the
// tool's failure heading.
type bareFailure string

func (f bareFailure) Error() string { return string(f) }

// errorText is what an agent is told of a failure: an rpc error's English
// message, else the error's text.
func errorText(err error) string {
	if re, ok := errors.AsType[*rpc.Error](err); ok {
		return re.Message
	}
	return err.Error()
}

// tool is the way every tool runs: a required string argument missing or
// empty fails with «Missing required parameter: <key>»; when the engine lacks
// what the tool needs it fails with the heading and what it lacks; otherwise
// fn's error is the heading and its text (a bareFailure alone), and its
// result is the tool's.
func tool(name string, s toolSpec, fn toolBody) toolFunc {
	failed := s.failed
	if failed == nil {
		failed = heading(name + " failed: ")
	}
	return func(c Call, args Args) *koewire.McpCallResult {
		for _, key := range s.required {
			if args.str(key) == "" {
				return Failure("Missing required parameter: " + key)
			}
		}
		if s.unavailable != nil {
			if what := s.unavailable(); what != "" {
				return Failure(failed(args) + what)
			}
		}
		res, err := fn(c, args)
		if bare, ok := errors.AsType[bareFailure](err); ok {
			return Failure(string(bare))
		}
		if err != nil {
			return Failure(failed(args) + errorText(err))
		}
		return res
	}
}

// jsonTool is a tool whose response is shown as JSON, its failures
// «<name> failed: <text>».
func jsonTool(name string, required []string, unavailable func() string, fn jsonBody) toolFunc {
	return tool(name, toolSpec{required: required, unavailable: unavailable}, func(c Call, args Args) (*koewire.McpCallResult, error) {
		out, err := fn(c, args)
		if err != nil {
			return nil, err
		}
		return Text(jsonText(out)), nil
	})
}

// heading is a failure heading that does not depend on the call.
func heading(text string) func(Args) string {
	return func(Args) string { return text }
}

// unless is a tool's unavailable: text while ready reports false.
func unless(text string, ready func() bool) func() string {
	return func() string {
		if ready() {
			return ""
		}
		return text
	}
}

// Text is a result of one text block.
func Text(text string) *koewire.McpCallResult {
	return &koewire.McpCallResult{Content: []koewire.McpContent{{Type: koewire.McpContentTypeText, Text: &text}}}
}

// Failure is an error result of one text block.
func Failure(text string) *koewire.McpCallResult {
	r := Text(text)
	yes := true
	r.IsError = &yes
	return r
}

// jsonText is v as a response shows it: indented JSON with sorted keys (Go's
// maps marshal sorted), slashes and HTML unescaped.
func jsonText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return "{}"
	}
	return strings.TrimRight(b.String(), "\n")
}

// isoTime is a unix-ms time as Foundation's ISO8601DateFormatter writes it.
func isoTime(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

// Image is a result of one image block (data in base64).
func Image(data, mimeType string) *koewire.McpCallResult {
	return &koewire.McpCallResult{Content: []koewire.McpContent{{Type: koewire.McpContentTypeImage, Data: &data, MimeType: &mimeType}}}
}
