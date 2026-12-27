// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The common agent interface: an Agent is
// a Provider that describes itself, and PrintRunners picks the executor of
// plan agents by the agent's kind. Sessions and plans reach every agent
// through them; only the composition root (builtin) names the agents.
//
// Nothing here carries or asks for an agent's credentials: every agent
// uses its own login, which the engine neither reads nor copies.

// AgentUnavailable is why an agent the engine knows cannot run here. More
// reasons may be added; readers treat one they do not know as unavailable.
type AgentUnavailable string

const (
	// AgentNotInstalled: its CLI is not found.
	AgentNotInstalled AgentUnavailable = "not_installed"
	// AgentTooOld: its CLI is older than the oldest the engine supports.
	AgentTooOld AgentUnavailable = "too_old"
	// AgentNoAnswer: its CLI is there and did not answer in time when the
	// engine asked for its version.
	AgentNoAnswer AgentUnavailable = "no_answer"
	// AgentRemoved: the session's agent is no longer in the catalogue (the
	// user removed it); its text is AgentRemovedText.
	AgentRemoved AgentUnavailable = "removed"
)

// AgentRemovedText is the localized error of a session whose agent, by its
// catalogue id, is no longer in the catalogue.
func AgentRemovedText(id string) koewire.Text { return texts.AgentRemoved(id) }

// AgentOrigin is where an agent of the catalogue comes from.
type AgentOrigin = koewire.AgentOrigin

const (
	// AgentIncluded: the engine knows it (the native agents and the ACP
	// agents it ships with); it cannot be removed.
	AgentIncluded = koewire.AgentOriginIncluded
	// AgentFromUser: the user added it by its command.
	AgentFromUser = koewire.AgentOriginUser
)

// AgentLogin is whether an agent is signed in, as far as the engine knows
// from what the agent said in the protocol: the engine never reads an
// agent's credentials.
type AgentLogin = koewire.AgentLogin

const (
	// AgentLoginOK: its last session started.
	AgentLoginOK = koewire.AgentLoginOk
	// AgentLoginRequired: it asked the user to sign in with its own CLI.
	AgentLoginRequired = koewire.AgentLoginRequired
	// AgentLoginUnknown: no session of it started since the engine started
	// (KoeWire's `unchecked`).
	AgentLoginUnknown = koewire.AgentLoginUnchecked
)

// AgentModel is a model an agent offers.
type AgentModel struct {
	// ID is the value given to the agent (SessionConfig.Model, PrintJob.Model).
	ID string
	// Name is the model's name as the user sees it.
	Name string
}

// AgentEffort is an effort level an agent offers (how hard it thinks).
type AgentEffort struct {
	// ID is the value given to the agent (SessionConfig.Effort).
	ID string
	// Name is the level's name as the user sees it; "" is ID.
	Name string
}

// StandardEfforts are the levels Claude Code and Codex share, by their
// own ids: low, medium and high.
func StandardEfforts() []AgentEffort {
	return []AgentEffort{{ID: "low", Name: "Low"}, {ID: "medium", Name: "Medium"}, {ID: "high", Name: "High"}}
}

// AgentInfo describes an agent: what it is, whether it runs here and what
// it can do.
type AgentInfo struct {
	Kind koewire.AgentProvider
	// Name is the product's name ("Claude Code"), never translated.
	Name string
	// Available: the engine can run its sessions here.
	Available bool
	// Unavailable is why it is not available; "" when it is.
	Unavailable AgentUnavailable
	// UnavailableText is the localized text of Unavailable (the one a
	// session's start would fail with); zero when it is available.
	UnavailableText koewire.Text
	// Version is the version its CLI declares ("2.1.4"), as the check of
	// Available read it, also of one too old; "" when that check reads
	// none or could not.
	Version string
	// Capabilities are its sessions' (Provider.Capabilities).
	Capabilities []koewire.ProviderCapability
	// MCP: its sessions register MCP servers, so they get KoeCode's own
	// tools (SessionConfig.KoeCodeMCP).
	MCP bool
	// PermissionModes are the KoeCode permission modes it applies.
	PermissionModes []koewire.PermissionMode
	// ModelChoice: a session may ask for a model.
	ModelChoice bool
	// Models are the models it offers; nil when they are not known.
	Models []AgentModel
	// Efforts are the effort levels it offers (agents.settings' default
	// effort); nil when it has none to choose.
	Efforts []AgentEffort
	// Unattended: it can run plan agents (PrintRunners.For gives it an
	// executor).
	Unattended bool
	// InstructionFile is the name of the file of project instructions it
	// reads (CLAUDE.md, AGENTS.md, GEMINI.md); the plans' prompts name it.
	// "" is DefaultInstructionFile.
	InstructionFile string
	// Skills is how its sessions get the knowledge base's procedures
	// (SessionConfig.KnowledgeDirs): as skills of their own, or through
	// the `knowledge` tool when zero. Internal to the engine: KoeWire has no
	// field for it.
	Skills SkillDelivery

	// The catalogue's fields (AgentCatalog). A native agent's Describe
	// leaves them zero but for DefaultPermissionMode; the catalogue fills
	// ID, Origin and Login.

	// ID is its stable id in the catalogue: its Kind for a native agent
	// (claude_code), the included ACP agent's (gemini), or user- and the
	// name of one the user added. What SessionConfig.Agent and
	// session.create.agent take.
	ID string
	// Origin: included with the engine, or added by the user.
	Origin AgentOrigin
	// Login is its sign-in state as far as the engine knows.
	Login AgentLogin
	// Preview: it, or its ACP support, is a preview or a beta.
	Preview bool
	// InstallURL is the official page that tells how to install it (an
	// https URL), for a client to open while it is not installed; "" when
	// none is known (an agent the user added). Every agent the engine
	// ships with has one (TestCatalogAgentsHaveInstallPages).
	InstallURL string
	// Limitations is what is known not to work with it; zero when nothing.
	Limitations koewire.Text
	// LastError is the error of its last session that failed to start
	// because of the agent (a protocol version the engine does not speak),
	// in memory until the engine restarts; zero when none.
	LastError koewire.Text
	// DefaultPermissionMode is the mode a new session takes when none is
	// chosen.
	DefaultPermissionMode koewire.PermissionMode
	// AutoKind is how its Auto mode decides what runs without asking; ""
	// when it has no Auto mode.
	AutoKind AutoKind
	// Command and Args are the executable and its arguments an ACP agent
	// runs with; empty for a native agent.
	Command string
	Args    []string
	// FolderTrust is how it is told that the user trusts a session's
	// folder, as its maker documents it; zero for an agent the user added,
	// which the engine tells nothing. Every agent the engine ships with
	// declares it (TestCatalogAgentsDeclareFolderTrust). Internal to the
	// engine: KoeWire has no field for it.
	FolderTrust FolderTrust
}

// AgentCatalog is the agents the engine can run as sessions: the native
// agents, the ACP agents it ships with and the ones the user added. The
// session manager validates session.create with it, and the server serves
// agents.* through it.
type AgentCatalog interface {
	// List is every agent, in order (native, included ACP, the user's),
	// as it is now: it looks for each CLI again.
	List(ctx context.Context) []AgentInfo
	// Lookup is the agent with that id, as it is now.
	Lookup(ctx context.Context, id string) (AgentInfo, bool)
	// Add adds an ACP agent by its command. A name or command that is
	// empty, an id that exists, or a command that is a package launcher or
	// a known third-party adapter is an *AgentError that wraps
	// ErrAgentNameRequired, ErrAgentCommandRequired, ErrAgentIDTaken,
	// ErrAgentLauncher or ErrAgentAdapter; the catalogue does not change.
	Add(ctx context.Context, name, command string, args []string) (AgentInfo, error)
	// Remove removes an agent the user added. An id it does not know wraps
	// ErrAgentUnknown, an included agent ErrAgentIncluded.
	Remove(ctx context.Context, id string) error
}

// LookupAgent is the entry of the agent with catalogue id id in c: false
// when c is nil or has no agent with that id. Sessions and plans look an
// agent up only through it and AgentName.
func LookupAgent(ctx context.Context, c AgentCatalog, id string) (AgentInfo, bool) {
	if c == nil {
		return AgentInfo{}, false
	}
	return c.Lookup(ctx, id)
}

// AgentSnapshotter is a catalogue that keeps every agent as its last read
// saw it: asking for them starts no program (no login shell, no CLI) and
// calls nobody back.
type AgentSnapshotter interface {
	Snapshot() []AgentInfo
}

// LastRead is the catalogue c as its last read saw it: its List and its
// Lookup read no agent again, for who tells what the engine would choose
// now and launches nothing. A catalogue that is not an AgentSnapshotter is
// c itself.
func LastRead(c AgentCatalog) AgentCatalog {
	s, ok := c.(AgentSnapshotter)
	if !ok {
		return c
	}
	return lastRead{AgentCatalog: c, infos: s.Snapshot()}
}

type lastRead struct {
	AgentCatalog
	infos []AgentInfo
}

func (c lastRead) List(context.Context) []AgentInfo { return c.infos }

func (c lastRead) Lookup(_ context.Context, id string) (AgentInfo, bool) {
	for _, info := range c.infos {
		if info.ID == id {
			return info, true
		}
	}
	return AgentInfo{}, false
}

// AgentNamer is a catalogue that knows its agents' names without reading
// how each agent is now: a name never depends on whether the agent's CLI is
// installed, so asking for it starts no program (no login shell, no CLI).
type AgentNamer interface {
	// AgentName is the name of the agent with that id; false when the
	// catalogue has no such agent.
	AgentName(id string) (string, bool)
}

// AgentName is the name the person sees for the agent with catalogue id
// id: its Name in c, else the id (also when c is nil, has no such agent
// or the entry has no name). It is what the texts of messages, holds and
// errors name an agent with, so it reads only what the catalogue already
// knows (AgentNamer); a catalogue that is not one is looked up.
func AgentName(ctx context.Context, c AgentCatalog, id string) string {
	if n, ok := c.(AgentNamer); ok {
		if name, ok := n.AgentName(id); ok && name != "" {
			return name
		}
		return id
	}
	if info, ok := LookupAgent(ctx, c, id); ok && info.Name != "" {
		return info.Name
	}
	return id
}

// The sentinel errors of the catalogue, wrapped by an *AgentError that
// carries their text for the person.
var (
	// ErrAgentUnknown: no agent has that id (not_found for agents.remove,
	// invalid_params for session.create).
	ErrAgentUnknown = errors.New("unknown agent")
	// ErrAgentProviderMismatch: session.create names an agent with a
	// provider that is not its kind.
	ErrAgentProviderMismatch = errors.New("the agent does not run as that provider")
	// ErrAgentNameRequired: the name is empty, or nothing is left of it as
	// an id.
	ErrAgentNameRequired = errors.New("the agent's name is empty")
	// ErrAgentCommandRequired: the command is empty.
	ErrAgentCommandRequired = errors.New("the agent's command is empty")
	// ErrAgentIDTaken: an agent with that id exists.
	ErrAgentIDTaken = errors.New("an agent with that id exists")
	// ErrAgentLauncher: the command is a package launcher (npx, uvx…).
	ErrAgentLauncher = errors.New("the command is a package launcher")
	// ErrAgentAdapter: the command is a known third-party ACP adapter.
	ErrAgentAdapter = errors.New("the command is a third-party adapter")
	// ErrAgentIncluded: an included agent cannot be removed.
	ErrAgentIncluded = errors.New("an included agent cannot be removed")
	// ErrAgentNotInstalled: session.create names an agent that cannot run
	// here (its CLI is not found): unavailable.
	ErrAgentNotInstalled = errors.New("the agent is not installed")
	// ErrAgentNotSignedIn: the agent asks to sign in with its own CLI.
	ErrAgentNotSignedIn = errors.New("the agent is not signed in")
	// ErrAgentNotInPlans: the user does not allow the agent in plans (the
	// agent settings), or it cannot run unattended.
	ErrAgentNotInPlans = errors.New("the agent is not allowed in plans")
)

// AgentError is an error of the catalogue: it wraps one of the sentinel
// errors and carries its localized text (an RpcError's detail).
type AgentError struct {
	Err  error
	Text koewire.Text
}

func (e *AgentError) Error() string { return e.Text.Text }
func (e *AgentError) Unwrap() error { return e.Err }

// AgentUnknownError: no agent has the id.
func AgentUnknownError(id string) error {
	return &AgentError{ErrAgentUnknown, texts.AgentUnknown(id)}
}

// AgentProviderMismatchError: the agent, by its id, does not run as kind.
func AgentProviderMismatchError(id string, kind koewire.AgentProvider) error {
	return &AgentError{ErrAgentProviderMismatch, texts.AgentProviderMismatch(id, string(kind))}
}

// AgentNameRequiredError: the name is empty.
func AgentNameRequiredError() error {
	return &AgentError{ErrAgentNameRequired, texts.AgentNameRequired()}
}

// AgentCommandRequiredError: the command is empty.
func AgentCommandRequiredError() error {
	return &AgentError{ErrAgentCommandRequired, texts.AgentCommandRequired()}
}

// AgentIDTakenError: an agent with the id exists.
func AgentIDTakenError(id string) error {
	return &AgentError{ErrAgentIDTaken, texts.AgentIDTaken(id)}
}

// AgentLauncherError: the executable, by its name, is a package launcher.
func AgentLauncherError(executable string) error {
	return &AgentError{ErrAgentLauncher, texts.AgentLauncherRejected(executable)}
}

// AgentAdapterError: the executable, by its name, is a third-party adapter.
func AgentAdapterError(executable string) error {
	return &AgentError{ErrAgentAdapter, texts.AgentAdapterRejected(executable)}
}

// AgentNotInstalledError: the agent of info cannot run here; its text is
// the catalogue's (UnavailableText).
func AgentNotInstalledError(info AgentInfo) error {
	text := info.UnavailableText
	if text.Code == "" {
		text = texts.AgentNotFound(info.Name, info.Command)
	}
	return &AgentError{ErrAgentNotInstalled, text}
}

// Installed: its CLI is there, also when the engine cannot run it (too old,
// no answer). Whether it can start is AgentCanRun's to say.
func (i AgentInfo) Installed() bool {
	return i.Available || i.Unavailable != "" && i.Unavailable != AgentNotInstalled
}

// AgentCanRun is nil when the engine can start the agent of info now: it
// is installed (AgentNotInstalledError, with the catalogue's text, when
// not) and it does not ask to sign in (AgentNotSignedInError). A sign-in
// the engine has not checked yet (AgentLoginUnknown) does not stop it.
// Plan agents and the sessions an agent creates (create_session) are
// checked with it before they start.
func AgentCanRun(info AgentInfo) error {
	switch {
	case !info.Available:
		return AgentNotInstalledError(info)
	case info.Login == AgentLoginRequired:
		return AgentNotSignedInError(info)
	}
	return nil
}

// AgentNotSignedInError: the agent of info asks to sign in with its own
// CLI; it wraps ErrAgentNotSignedIn. The engine never signs in for it.
func AgentNotSignedInError(info AgentInfo) error {
	return &AgentError{ErrAgentNotSignedIn, LoginRequiredText(info.ID, info.Name)}
}

// LoginCommand is the interactive command for the catalog id. Never
// suggest transport arguments or arbitrary commands from user entries.
func LoginCommand(id string) string {
	return loginCommands[id]
}

var loginCommands = map[string]string{
	"claude_code":  "claude auth login",
	"codex":        "codex login",
	"opencode":     "opencode auth login",
	"gemini":       "gemini",
	"antigravity":  "agy login",
	"copilot":      "copilot login",
	"grok":         "grok login",
	"qwen":         "qwen",
	"goose":        "goose configure",
	"kimi":         "kimi login",
	"mistral-vibe": "vibe --setup",
	"cline":        "cline auth",
	"kiro":         "kiro-cli login",
	"junie":        "junie",
	"auggie":       "auggie auth login",
}

// LoginRequiredText gives the agent's own instructions when known.
func LoginRequiredText(id, name string) koewire.Text {
	if command := LoginCommand(id); command != "" {
		return texts.AcpLoginRequired(name, command)
	}
	return texts.AgentCheckLogin(name)
}

// AgentNotInPlansError: the user does not allow the agent of info in
// plans; it wraps ErrAgentNotInPlans.
func AgentNotInPlansError(info AgentInfo) error {
	name := info.Name
	if name == "" {
		name = info.ID
	}
	if !info.Unattended {
		return &AgentError{ErrAgentNotInPlans, texts.PlanAgentNotUnattended(name)}
	}
	return &AgentError{ErrAgentNotInPlans, texts.PlanAgentNotAllowed(name)}
}

// AgentIncludedError: the agent, by its name, comes with the engine.
func AgentIncludedError(name string) error {
	return &AgentError{ErrAgentIncluded, texts.AgentIncludedNotRemovable(name)}
}

// DefaultAgent is the catalogue id of the agent that runs what names none:
// a plan's roles without an agent of their own.
const DefaultAgent = string(koewire.AgentProviderClaudeCode)

// DefaultAgentInstructionFile is the default agent's (Claude Code's)
// instruction file: what a text for an agent names when it knows no agent.
// The one place outside Claude Code's provider and Koe's memory where the
// engine names it (TestNoClaudeMDInAgentTexts).
const DefaultAgentInstructionFile = "CLAUDE.md"

// DefaultInstructionFile is the instruction file of an agent that does not
// name its own: the AGENTS.md convention most agents read.
const DefaultInstructionFile = "AGENTS.md"

// Instructions is the name of the agent's instruction file.
func (a AgentInfo) Instructions() string {
	if a.InstructionFile == "" {
		return DefaultInstructionFile
	}
	return a.InstructionFile
}

// SkillNaming is the name under which an agent sees a procedure of the
// knowledge base as one of its skills.
type SkillNaming string

const (
	// SkillsByTool: the agent gets no skills from the engine; it reads the
	// procedures with the `knowledge` tool (the ACP agents).
	SkillsByTool SkillNaming = ""
	// SkillsScoped: each scope's folder is a plugin that namespaces its
	// skills, `global:<slug>` and `project:<slug>` (Claude Code's
	// --plugin-dir).
	SkillsScoped SkillNaming = "scoped"
	// SkillsBare: each scope's skills folder (SkillRoots) is one more
	// folder of skills, named `<slug>` (Codex's extra roots, OpenCode's
	// skills.paths).
	SkillsBare SkillNaming = "bare"
)

// SkillDelivery is how an agent gets the knowledge base's procedures and
// sees those saved while its session runs.
type SkillDelivery struct {
	// Naming is the name it gives a procedure; SkillsByTool for an agent
	// without skills from the engine.
	Naming SkillNaming
	// Reload: the session implements KnowledgeReloader, so a procedure
	// saved later becomes a skill once the engine tells it. Without it,
	// what is saved later is found with the `knowledge` tool only.
	Reload bool
	// ReloadCommand is what the engine types to reload ("/reload-skills"),
	// named in the prompt; "" when it reloads without a command.
	ReloadCommand string
}

// Native: the agent gets the procedures as skills of its own.
func (d SkillDelivery) Native() bool { return d.Naming != SkillsByTool }

// SkillName is the name under which the agent sees the procedure slug of
// scope ("global", "project"); "" without native skills.
func (d SkillDelivery) SkillName(scope, slug string) string {
	switch d.Naming {
	case SkillsScoped:
		return scope + ":" + slug
	case SkillsBare:
		return slug
	}
	return ""
}

// SkillsFolder is the folder of a knowledge plugin folder
// (SessionConfig.KnowledgeDirs) that holds its procedures, one
// `<slug>/SKILL.md` each.
const SkillsFolder = "skills"

// SkillRoots are the skills folders of the knowledge folders dirs that
// exist now, in order: what an agent with SkillsBare is given as folders
// of skills. A scope without any procedure yet has none.
func SkillRoots(dirs []string) []string {
	var roots []string
	for _, d := range dirs {
		root := filepath.Join(d, SkillsFolder)
		if st, err := os.Stat(root); err == nil && st.IsDir() {
			roots = append(roots, root)
		}
	}
	return roots
}

// Agent is a provider that describes itself.
type Agent interface {
	Provider
	// Describe is the agent's description now: it may look for its CLI
	// and check its version.
	Describe(ctx context.Context) AgentInfo
}

// PrintRunners gives the executor of plan agents of each kind of agent.
type PrintRunners interface {
	// For is the executor of the agents of kind, which the caller resolved
	// (there is no default kind). An agent that cannot run plan agents, a
	// kind not known, or none, is an error that wraps ErrNoPrintRunner and
	// names the agent.
	For(kind koewire.AgentProvider) (PrintRunner, error)
}

// ErrNoPrintRunner: the agent cannot run plan agents.
var ErrNoPrintRunner = errors.New("no executor of plan agents")

// NoPrintRunnerError is the error of an agent, by its name as the user
// sees it, that cannot run plan agents: it wraps ErrNoPrintRunner.
func NoPrintRunnerError(agent string) error {
	return &noPrintRunner{agent: agent}
}

type noPrintRunner struct{ agent string }

func (e *noPrintRunner) Error() string { return e.agent + " cannot run plan agents" }
func (e *noPrintRunner) Unwrap() error { return ErrNoPrintRunner }

// AllPermissionModes are the KoeCode permission modes Claude Code,
// OpenCode and the ACP agents apply. Codex announces its presets only
// (codex.PermissionModes).
func AllPermissionModes() []koewire.PermissionMode {
	return []koewire.PermissionMode{
		koewire.PermissionModeDefault,
		koewire.PermissionModeAcceptEdits,
		koewire.PermissionModeAutoMode,
		koewire.PermissionModePlan,
		koewire.PermissionModeBypassPermissions,
	}
}

// FolderTrustKind is how an agent learns that the user trusts a folder.
type FolderTrustKind string

const (
	// FolderTrustUnknown: the engine knows nothing of the agent's folder
	// trust (an agent the user added) and tells it nothing.
	FolderTrustUnknown FolderTrustKind = ""
	// FolderTrustNotNeeded: the agent asks nothing about the folder in the
	// mode the engine runs it in.
	FolderTrustNotNeeded FolderTrustKind = "not_needed"
	// FolderTrustConfig: a key of a JSON file of the agent's
	// (FolderTrust.File, Path).
	FolderTrustConfig FolderTrustKind = "config"
	// FolderTrustSession lets the terminal provider include the trusted
	// workspace in its private session settings.
	FolderTrustSession FolderTrustKind = "session"
	// FolderTrustArgs: options the agent is launched with
	// (FolderTrust.Args).
	FolderTrustArgs FolderTrustKind = "args"
	// FolderTrustUndocumented: the agent has folder trust and its maker
	// documents no way to grant it in the mode the engine runs it in; the
	// agent asks the user itself.
	FolderTrustUndocumented FolderTrustKind = "undocumented"
)

// FolderTrustFolder is the placeholder of the folder's key in
// FolderTrust.Path.
const FolderTrustFolder = "{folder}"

// FolderTrust is how an agent is told that the user trusts a folder: the
// engine applies it at each session's start once the user said so
// (internal/domain/foldertrust), the same for every agent, so a new agent
// only declares it.
type FolderTrust struct {
	// TerminalOnly defers a grant until the terminal is selected.
	TerminalOnly bool
	Kind         FolderTrustKind
	// File is the JSON file of a FolderTrustConfig grant.
	File FolderTrustFile
	// Path is where the grant goes in File, one key per level;
	// FolderTrustFolder stands for the folder's key. With List, the
	// folder's key is added to the list at Path; otherwise Value is set at
	// Path.
	Path  []string
	Value any
	List  bool
	// GitRoot: the folder's key is the root of the git repository that
	// holds it, or the folder outside one; otherwise the folder itself.
	// Either way with its symlinks resolved.
	GitRoot bool
	// Slashes: the key is written with forward slashes, as the agent
	// spells a path on Windows (Claude Code: folderkey.ClaudeProject);
	// otherwise with the system's separator.
	Slashes bool
	// Args are the launch options of a FolderTrustArgs grant, before the
	// agent's own.
	Args []string
	// Doc is the maker's page that documents the grant, or that the agent
	// needs none.
	Doc string
	// Fragile is what the grant depends on that its maker could change,
	// and what is not measured; "" when nothing.
	Fragile string
}

// FolderTrustFile is a file of an agent's: Name in the folder that the
// environment variable DirEnv names when it is set, or else in Dir under
// the user's home. An absolute Dir is already resolved by the provider
// from the login environment and takes precedence over DirEnv.
type FolderTrustFile struct {
	LineComments bool // Preserve leading // lines before the JSON object.
	DirEnv       string
	Dir          string
	Name         string
}
