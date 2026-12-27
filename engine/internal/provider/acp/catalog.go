// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// entry is an ACP agent of the catalogue: one the engine ships with, or
// one the user added by its command.
type entry struct {
	id      string
	name    string
	command string
	args    []string
	preview bool
	origin  provider.AgentOrigin
	// instructions is its instruction file; "" is AGENTS.md.
	instructions string
	// byRule: it runs plan agents in its own mode, with no mode that asks
	// nothing (byRuleAgent).
	byRule bool
	// installURL is the maker's page that tells how to install its CLI;
	// "" for an agent the user added.
	installURL string
	// trust is how it is told the user trusts a folder (folderTrust); zero
	// for an agent the user added.
	trust provider.FolderTrust
	// terminal names the profile of its own terminal interface, run on the
	// engine's core of terminals with hooks (CatalogOptions.Terminals, which
	// declares its minimum version and systems); "" for an agent that runs
	// over ACP only.
	terminal string
}

// included are the ACP agents the engine ships with, in the catalogue's
// order: each runs the official CLI the user installed, never a package
// launcher or a third-party adapter, and the engine installs nothing.
var included = []entry{
	{id: "gemini", name: "Gemini CLI", command: "gemini", args: []string{"--acp"}, instructions: "GEMINI.md", installURL: "https://github.com/google-gemini/gemini-cli", trust: geminiTrust},
	{id: "antigravity", name: "Antigravity CLI", command: "agy", args: []string{"acp"}, installURL: "https://antigravity.google/product/antigravity-cli/", trust: antigravityTrust, terminal: "antigravity"},
	{id: "copilot", name: "GitHub Copilot CLI", command: "copilot", args: []string{"--acp"}, installURL: "https://github.com/github/copilot-cli", trust: copilotTrust, terminal: "copilot"},
	{id: "grok", name: "Grok Build", command: "grok", args: []string{"agent", "stdio"}, preview: true, byRule: true, installURL: "https://x.ai/cli", trust: grokTrust},
	// Qwen Code reads QWEN.md and AGENTS.md: the common one is named.
	{id: "qwen", name: "Qwen Code", command: "qwen", args: []string{"--acp"}, installURL: "https://qwenlm.github.io/qwen-code-docs/en/users/quickstart/", trust: qwenTrust, terminal: "qwen"},
	{id: "goose", name: "Goose", command: "goose", args: []string{"acp"}, installURL: "https://goose-docs.ai/docs/getting-started/installation", trust: gooseTrust},
	// Kimi Code replaces the archived Kimi CLI, with the same command.
	{id: "kimi", name: "Kimi Code", command: "kimi", args: []string{"acp"}, installURL: "https://moonshotai.github.io/kimi-code/en/guides/getting-started", trust: kimiTrust},
	// Mistral Vibe's ACP server is an executable of its own, next to vibe.
	{id: "mistral-vibe", name: "Mistral Vibe", command: "vibe-acp", installURL: "https://docs.mistral.ai/vibe/code/cli", trust: vibeTrust},
	{id: "cline", name: "Cline", command: "cline", args: []string{"--acp"}, installURL: "https://docs.cline.bot/cli/overview", trust: clineTrust},
	{id: "kiro", name: "Kiro CLI", command: "kiro-cli", args: []string{"acp"}, installURL: "https://kiro.dev/docs/getting-started/installation/", trust: kiroTrust},
	{id: "junie", name: "Junie", command: "junie", args: []string{"--acp=true"}, preview: true, installURL: "https://junie.jetbrains.com/docs/junie-cli.html", trust: junieTrust},
	{id: "auggie", name: "Auggie", command: "auggie", args: []string{"--acp"}, preview: true, installURL: "https://docs.augmentcode.com/cli/setup-auggie/install-auggie-cli", trust: auggieTrust},
}

// The folder trust of each included agent (provider.FolderTrust), as its
// maker documents it, checked in December 2026.
var (
	// Gemini CLI's folder trust is on by default (its settings reference;
	// its trusted-folders page says off). Over ACP it asks nothing: an
	// untrusted folder runs in its safe mode, without the folder's settings,
	// .env, MCP servers and commands. --skip-trust trusts the folder for
	// the run; over ACP that is every session of the process, and the
	// engine runs one process per session.
	geminiTrust = provider.FolderTrust{
		Kind: provider.FolderTrustArgs,
		Args: []string{"--skip-trust"},
		Doc:  "https://github.com/google-gemini/gemini-cli/blob/main/docs/cli/trusted-folders.md",
		Fragile: "its documents contradict each other on the default; that ACP skips the dialog and runs an untrusted folder in safe mode " +
			"comes from its source, not its documents; the engine checks no version of the CLI, and one older than --skip-trust " +
			"that refuses an unknown option does not start in a trusted folder",
	}
	// The interactive CLI takes a settings file private to the session.
	antigravityTrust = provider.FolderTrust{TerminalOnly: true, Kind: provider.FolderTrustSession, Doc: "https://antigravity.google/docs/customization-discovery/"}
	// The interactive CLI reads this list before reporting idle.
	copilotTrust = provider.FolderTrust{TerminalOnly: true,
		Kind: provider.FolderTrustConfig, File: provider.FolderTrustFile{LineComments: true, DirEnv: "COPILOT_HOME", Dir: ".copilot", Name: "config.json"},
		Path: []string{"trustedFolders"}, List: true,
		Doc:     "https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference",
		Fragile: "Measured with the interactive CLI only. ACP does not need a grant.",
	}
	// Grok Build trusts a folder launched with --trust and keeps it in
	// ~/.grok/trusted_folders.toml; without it its ACP sessions stay
	// untrusted (project hooks, MCP and LSP servers, instructions).
	grokTrust = provider.FolderTrust{
		Kind: provider.FolderTrustArgs,
		Args: []string{"--trust"},
		Doc:  "https://docs.grok.com/build/features/hooks.md",
		Fragile: "it trusts the folder the process starts in (the session's) and keeps it; that it goes before the subcommand " +
			"comes from its source; the engine checks no version of the CLI, and one older than --trust that refuses an unknown " +
			"option does not start in a trusted folder",
	}
	// Qwen Code's trusted folders are off by default, and then every
	// folder counts as trusted. A user who turns them on gets, over ACP,
	// no dialog: an untrusted folder runs without its settings and .env
	// until the user trusts it in qwen's own terminal.
	qwenTrust = provider.FolderTrust{
		Kind: provider.FolderTrustNotNeeded,
		Doc:  "https://qwenlm.github.io/qwen-code-docs/en/users/configuration/trusted-folders/",
		Fragile: "with security.folderTrust.enabled the user turned on, an untrusted folder over ACP asks nothing (its source) " +
			"and its ~/.qwen/trustedFolders.json has its format only in its source, so the engine writes nothing; project hooks, " +
			"skill grants and .lsp.json servers need that trust even with the feature off",
	}
	// Goose has no folder trust: it loads the folder's AGENTS.md and
	// .goosehints at a session's start, asking nothing.
	gooseTrust = provider.FolderTrust{
		Kind: provider.FolderTrustNotNeeded,
		Doc:  "https://goose-docs.ai/docs/guides/context-engineering/using-goosehints",
	}
	// Kimi Code asks about a folder in its terminal; over ACP it asks
	// nothing, and an untrusted folder runs without its project MCP
	// servers and other trust-gated settings. Its one grant for a run
	// with nobody to ask is an environment variable.
	kimiTrust = provider.FolderTrust{
		Kind: provider.FolderTrustUndocumented,
		Doc:  "https://moonshotai.github.io/kimi-code/en/configuration/env-vars",
		Fragile: "its documents give KIMI_CODE_TRUST_WORKSPACE=1, per process, for runs that cannot ask, and no option; the engine " +
			"tells an agent by options or a file, not by its environment; that `kimi acp` asks nothing comes from its source, " +
			"and its own trust record has no documented format",
	}
	// Mistral Vibe asks about a folder with project settings in its
	// terminal; vibe-acp asks nothing, and an untrusted folder runs
	// without its .vibe settings, skills, agents and AGENTS.md. Its
	// --trust is documented for vibe, not vibe-acp.
	vibeTrust = provider.FolderTrust{
		Kind: provider.FolderTrustUndocumented,
		Doc:  "https://docs.mistral.ai/vibe/code/safety-approvals-permissions",
		Fragile: "vibe-acp takes only --setup and refuses another option (its source); its ACP extension trust/decision and that " +
			"vibe-acp asks nothing come from its source; ~/.vibe/trusted_folders.toml has no documented format",
	}
	// Cline's CLI asks about a folder off its trusted list, and refuses
	// one with nobody to ask unless CLINE_TRUST_WORKSPACE=1; `cline --acp`
	// starts before that check and asks nothing.
	clineTrust = provider.FolderTrust{
		Kind: provider.FolderTrustNotNeeded,
		Doc:  "https://docs.cline.bot/cli/cli-reference",
		Fragile: "that --acp skips the check comes from its source; if it starts checking, the grant it documents is an " +
			"environment variable, which the engine does not pass",
	}
	// Kiro CLI asks about a folder in its interactive V3 sessions; over
	// ACP it asks nothing, and without --workspace-trust (3.9.0 or later)
	// the folder is trusted.
	kiroTrust = provider.FolderTrust{
		Kind: provider.FolderTrustNotNeeded,
		Doc:  "https://kiro.dev/docs/permissions/",
		Fragile: "a folder the user declined is still trusted by Kiro, which only --workspace-trust=untrusted would keep; the " +
			"engine passes options only for a trusted folder",
	}
	// Junie asks about a project in its terminal; ACP launches ask nothing
	// and keep a project untrusted (no .junie settings, MCP servers,
	// hooks, guidelines). --trust-project trusts it for the process, with
	// no marker kept.
	junieTrust = provider.FolderTrust{
		Kind: provider.FolderTrustArgs,
		Args: []string{"--trust-project"},
		Doc:  "https://junie.jetbrains.com/docs/junie-cli-configuration.html",
		Fragile: "its documents give the option for automation and say ACP launches enforce trust, but not the two together; " +
			"the engine checks no version of the CLI, and one older than --trust-project that refuses an unknown option does " +
			"not start in a trusted folder",
	}
	// Auggie has no folder trust: neither its documents nor its CLI
	// (1.2.3) ask about a folder; it loads the folder's rules, skills
	// and extensions.
	auggieTrust = provider.FolderTrust{
		Kind: provider.FolderTrustNotNeeded,
		Doc:  "https://docs.augmentcode.com/cli/reference",
	}
)

// byRuleAgent tells whether e runs plan agents with no mode that asks
// nothing (an included entry's byRule): whatever it does goes through the
// engine, so the plan agent's rule answers and guards all of it. Measured
// with the real agent, such an agent:
//   - asks for the tools it does not run by itself with
//     session/request_permission, with the tool call's kind and
//     locations, which planDecide answers at once;
//   - reads and writes files with the engine's fs/read_text_file and
//     fs/write_text_file, and runs commands with terminal/create, which a
//     plan agent's rule refuses outside its folders (files.go,
//     terminal.go).
//
// Grok Build (1.0.106, December 2026) is one: it announces no session
// mode over ACP, and its always-approve (`--always-approve`,
// `_meta.yoloMode`) would also run the other MCP servers' tools without
// asking, which the rule refuses. That it uses the client's files and
// terminal is measured, not documented (TestRealGrokPlanAgent checks it
// with the real agent); one that stopped would write past the rule. The
// plan B is Grok's own sandbox: `GROK_SANDBOX` with a profile that writes
// only the worktree and the plan's files (`grok agent` has no `--sandbox`,
// and that it reads the variable is not measured).
func byRuleAgent(e entry) bool { return e.origin == provider.AgentIncluded && e.byRule }

// autos are the Auto modes of the agents KoeCode knows, by the name of
// their executable (executableName), so an agent the user adds with one of
// these CLIs gets it too:
//   - Qwen Code's auto, Goose's smart_approve and Mistral
//     Vibe's smart-approve judge each action with a model;
//   - Kimi Code's yolo allows routine actions by its own rules and asks
//     for sensitive ones.
//
// Gemini CLI autoEdit is acceptEdits. Copilot assisted approval awaits measurement.
// Antigravity CLI 1.6.0 announced auto and wrote outside the workspace.
// Only interactiveModes exposes its discovered Auto. No reviewer kind is known.
var autos = map[string]Auto{
	"qwen":     {Modes: []protocol.SessionModeId{"auto"}, Kind: provider.AutoClassifier},
	"goose":    {Modes: []protocol.SessionModeId{"smart_approve"}, Kind: provider.AutoClassifier},
	"vibe-acp": {Modes: []protocol.SessionModeId{"smart-approve"}, Kind: provider.AutoClassifier},
	"kimi":     {Modes: []protocol.SessionModeId{"yolo"}, Kind: provider.AutoRules},
}

// agentAuto is the Auto mode of an agent run by command: its own (autos),
// or none (zero).
func agentAuto(command string) Auto {
	a := autos[executableName(command)]
	a.Modes, a.Args = slices.Clone(a.Modes), slices.Clone(a.Args)
	return a
}

func init() {
	for i := range included {
		included[i].origin = provider.AgentIncluded
	}
}

// UserIDPrefix starts the id of every agent the user added; no included
// agent's starts with it, so one included later never takes a user's id.
const UserIDPrefix = "user-"

// UserAgentsFile is the name of the file that keeps the user's agents, in
// the folder CatalogOptions.File names.
const UserAgentsFile = "user-agents.json"

// CatalogOptions configure the ACP part of the agent catalogue.
type CatalogOptions struct {
	// File keeps the agents the user added (its folder is made 0700, the
	// file is 0600); empty keeps them in memory only.
	File string
	// Shell is the login shell whose PATH the agents' CLIs are looked up
	// in; empty is the user's.
	Shell string
	// OnChange is called, outside any lock, after the catalogue changed:
	// an agent added or removed, an agent's login state or last error, or
	// a read that found an agent installed or gone. Nil drops it.
	OnChange func()
	// Logger gets the file's errors; nil is slog.Default().
	Logger *slog.Logger
	// Terminals are the agents' own terminals by the profile their entry
	// names (entry.terminal), which builtin gives; none: every agent runs
	// over ACP (Terminal).
	Terminals map[string]Terminal
	// System is the operating system Terminal decides for; empty is
	// runtime.GOOS (tests set another).
	System string
	// Version reads a CLI's `--version` output; nil runs it with the login
	// shell's environment (tests replace it).
	Version func(ctx context.Context, exe string) (string, error)
}

// Catalog is the ACP agents of the agent catalogue: the included ones and
// the user's, whether each is installed (looked for again on every read;
// a miss is never kept, so an agent installed later shows at once), and
// what the sessions learned of each since the engine started (its login
// state and last error), in memory only.
type Catalog struct {
	opts CatalogOptions
	log  *slog.Logger

	mu    sync.Mutex
	users []entry
	clis  map[string]*agentkit.CLI
	// found is the command found of each agent read, "" for one not
	// installed.
	found     map[string]string
	login     map[string]provider.AgentLogin
	lastError map[string]koewire.Text
	// modes are the modes each agent's sessions announced (ReportModes).
	modes      map[string][]koewire.PermissionMode
	modeChecks map[string]*modeCheck
	// efforts are the effort levels each agent's sessions announced
	// (ReportEfforts).
	efforts map[string][]string
	models  map[string][]provider.AgentModel
	// versions are the versions the agents' CLIs declared, by path
	// (cliVersion).
	versions map[string]cliVersion
	// terminalFailed is the last start in its terminal that failed of each
	// agent (TerminalFailed).
	terminalFailed map[string]terminalFailure
}

// userAgent is an agent of the user's file: never an environment, so no
// secret is kept.
type userAgent struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

// userFile is the file of the user's agents.
type userFile struct {
	Agents []userAgent `json:"agents"`
}

// NewCatalog is the catalogue with the user's agents read from opts.File.
// A file that cannot be read is an error; one that does not exist is no
// agent.
func NewCatalog(opts CatalogOptions) (*Catalog, error) {
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	c := &Catalog{
		opts: opts, log: log.With("component", "agent-catalog"),
		clis: map[string]*agentkit.CLI{}, found: map[string]string{},
		login: map[string]provider.AgentLogin{}, lastError: map[string]koewire.Text{},
		modeChecks: map[string]*modeCheck{}, modes: map[string][]koewire.PermissionMode{}, efforts: map[string][]string{}, models: map[string][]provider.AgentModel{},
		versions: map[string]cliVersion{}, terminalFailed: map[string]terminalFailure{},
	}
	if opts.File == "" {
		return c, nil
	}
	data, err := os.ReadFile(opts.File)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, fmt.Errorf("acp: user agents: %w", err)
	}
	var f userFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("acp: user agents %s: %w", opts.File, err)
	}
	for _, a := range f.Agents {
		if a.ID == "" || a.Command == "" || c.find(a.ID) != nil {
			c.log.Warn("acp: user agent skipped", "id", a.ID, "command", a.Command)
			continue
		}
		c.users = append(c.users, entry{id: a.ID, name: a.Name, command: a.Command, args: a.Args, origin: provider.AgentFromUser})
	}
	return c, nil
}

// entries are the included agents and the user's, in order.
func (c *Catalog) entries() []entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append(slices.Clone(included), c.users...)
}

// find is the entry of id; c.mu is held.
func (c *Catalog) find(id string) *entry {
	for i := range included {
		if included[i].id == id {
			return &included[i]
		}
	}
	for i := range c.users {
		if c.users[i].id == id {
			return &c.users[i]
		}
	}
	return nil
}

// cli is the lookup of command, kept so a found CLI is not looked for
// again.
func (c *Catalog) cli(command string) *agentkit.CLI {
	c.mu.Lock()
	defer c.mu.Unlock()
	cli := c.clis[command]
	if cli == nil {
		cli = &agentkit.CLI{Name: command, Shell: c.opts.Shell, NotFound: errNotFound}
		c.clis[command] = cli
	}
	return cli
}

// lookup checks each executable in parallel. Missing commands stay empty.
func (c *Catalog) lookup(ctx context.Context, es []entry) []string {
	out := make([]string, len(es))
	var wg sync.WaitGroup
	for i, e := range es {
		wg.Go(func() {
			if _, err := c.cli(e.command).Path(ctx); err == nil {
				out[i] = e.command
			}
		})
	}
	wg.Wait()
	return out
}

// infos describes es with the commands found, and notes whether each is
// installed: it tells whether one changed since the last read.
func (c *Catalog) infos(es []entry, found []string) ([]provider.AgentInfo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	changed := false
	out := make([]provider.AgentInfo, len(es))
	for i, e := range es {
		if was, seen := c.found[e.id]; seen && (was != "") != (found[i] != "") {
			changed = true
		}
		c.found[e.id] = found[i]
		out[i] = c.info(e, found[i])
	}
	return out, changed
}

// info is e's description with the command found ("" when none is); c.mu
// is held.
func (c *Catalog) info(e entry, found string) provider.AgentInfo {
	command := found
	if command == "" {
		command = e.command
	}
	login, ok := c.login[e.id]
	if !ok {
		login = provider.AgentLoginUnknown
	}
	info := provider.AgentInfo{
		Kind:            Kind,
		Name:            e.name,
		Available:       found != "",
		Capabilities:    staticCapabilities(),
		MCP:             true,
		ModelChoice:     true,
		ID:              e.id,
		Origin:          e.origin,
		Login:           login,
		Preview:         e.preview,
		InstallURL:      e.installURL,
		LastError:       c.lastError[e.id],
		Command:         command,
		Args:            slices.Clone(e.args),
		InstructionFile: e.instructions,
		FolderTrust:     e.trust,
		Models:          slices.Clone(c.models[e.id]),
	}
	// Its own modes: the ones its sessions announced, or the ones known
	// before. It runs plan agents only in a mode that asks nothing, or in
	// its own when all it does goes through the engine (byRuleAgent).
	info.PermissionModes = agentModes(command)
	if learned, ok := c.modes[e.id]; ok {
		info.PermissionModes = slices.Clone(learned)
	}
	info.Unattended = slices.Contains(info.PermissionModes, koewire.PermissionModeBypassPermissions) || byRuleAgent(e)
	info.PermissionModes = interactiveModes(e.id, ownModeIDs[executableName(command)], info.PermissionModes)
	info.DefaultPermissionMode = provider.NewSessionMode(info.PermissionModes)
	// Discovery must leave new Antigravity and Copilot sessions manual.
	if e.id == "antigravity" || executableName(command) == "copilot" {
		info.DefaultPermissionMode = koewire.PermissionModeDefault
	}
	for _, level := range c.efforts[e.id] {
		info.Efforts = append(info.Efforts, provider.AgentEffort{ID: level})
	}
	// An Auto mode's kind is known by the command's name, so only for an
	// included agent or a command given by its bare name (found on the
	// PATH, as the included agents are): a binary elsewhere that only
	// shares the name (/tmp/x/qwen) may be anything.
	if (e.origin == provider.AgentIncluded || bareCommand(command)) && slices.Contains(info.PermissionModes, provider.PermissionModeAuto) {
		info.AutoKind = agentAuto(command).Kind
	}
	if e.origin == provider.AgentIncluded {
		info.Limitations = LimitationsText(e.id)
	}
	if found == "" {
		info.Unavailable = provider.AgentNotInstalled
		info.UnavailableText = texts.AgentNotFound(e.name, command)
	}
	return info
}

// changed calls OnChange.
func (c *Catalog) changed() {
	if c.opts.OnChange != nil {
		c.opts.OnChange()
	}
}

// List is every ACP agent, included ones first, as it is now: each CLI is
// looked for again, all at once.
func (c *Catalog) List(ctx context.Context) []provider.AgentInfo {
	es := c.entries()
	infos, changed := c.infos(es, c.lookup(ctx, es))
	if changed {
		c.changed()
	}
	return infos
}

// Snapshot is every ACP agent as the last read saw it, without looking for
// any CLI: what agents.changed sends.
func (c *Catalog) Snapshot() []provider.AgentInfo {
	es := c.entries()
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]provider.AgentInfo, len(es))
	for i, e := range es {
		out[i] = c.info(e, c.found[e.id])
	}
	return out
}

// AgentName is the name of the ACP agent id, without looking for its CLI;
// false when there is no such agent.
func (c *Catalog) AgentName(id string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.find(id); e != nil {
		return e.name, true
	}
	return "", false
}

// Lookup is the ACP agent id as it is now: its CLI is looked for again.
func (c *Catalog) Lookup(ctx context.Context, id string) (provider.AgentInfo, bool) {
	c.mu.Lock()
	e := c.find(id)
	var es []entry
	if e != nil {
		es = []entry{*e}
	}
	c.mu.Unlock()
	if es == nil {
		return provider.AgentInfo{}, false
	}
	infos, changed := c.infos(es, c.lookup(ctx, es))
	if changed {
		c.changed()
	}
	return infos[0], true
}

// Agent is the agent a session of id runs (Options.Agents): one no longer
// in the catalogue (the user removed it) is an *provider.AgentError with
// provider.AgentRemovedText.
func (c *Catalog) Agent(ctx context.Context, id string) (Agent, error) {
	info, ok := c.Lookup(ctx, id)
	if !ok {
		return Agent{}, &provider.AgentError{Err: provider.ErrAgentUnknown, Text: provider.AgentRemovedText(id)}
	}
	return Agent{ID: info.ID, Name: info.Name, Command: info.Command, Args: info.Args, Auto: agentAuto(info.Command), ModeIDs: agentModeIDs(info.Command)}, nil
}

// ReportModes keeps the modes a session of agent id announced
// (Options.ReportedModes), which its entry offers from then on, in memory
// until the engine restarts.
func (c *Catalog) ReportModes(id string, modes []koewire.PermissionMode) {
	c.mu.Lock()
	if c.find(id) == nil {
		c.mu.Unlock()
		return
	}
	was, ok := c.modes[id]
	changed := !ok || !slices.Equal(was, modes)
	c.modes[id] = slices.Clone(modes)
	c.mu.Unlock()
	if changed {
		c.changed()
	}
}

// ReportModels keeps the last nonempty announcement for this agent.
func (c *Catalog) ReportModels(id string, models []provider.AgentModel) {
	c.mu.Lock()
	if len(models) == 0 || c.find(id) == nil || slices.Equal(c.models[id], models) {
		c.mu.Unlock()
		return
	}
	c.models[id] = slices.Clone(models)
	c.mu.Unlock()
	c.changed()
}

// ReportEfforts keeps the effort levels a session of agent id announced
// (Options.ReportedEfforts), which its entry offers from then on, in
// memory until the engine restarts.
func (c *Catalog) ReportEfforts(id string, efforts []string) {
	c.mu.Lock()
	if c.find(id) == nil {
		c.mu.Unlock()
		return
	}
	changed := !slices.Equal(c.efforts[id], efforts)
	c.efforts[id] = slices.Clone(efforts)
	c.mu.Unlock()
	if changed {
		c.changed()
	}
}

// Report keeps what a session learned of agent id (Options.Reported): its
// login state and its last error (zero: none).
func (c *Catalog) Report(id string, login provider.AgentLogin, lastError koewire.Text) {
	c.mu.Lock()
	if c.find(id) == nil {
		c.mu.Unlock()
		return
	}
	was, ok := c.login[id]
	if !ok {
		was = provider.AgentLoginUnknown
	}
	changed := was != login || !reflect.DeepEqual(c.lastError[id], lastError)
	// An agent can sign in to a different account after losing access.
	if needsTerminalModes(id) && login != was && (login == provider.AgentLoginRequired || was == provider.AgentLoginRequired) {
		delete(c.modeChecks, id)
		delete(c.modes, id)
	}
	c.login[id] = login
	if lastError.Code == "" {
		delete(c.lastError, id)
	} else {
		c.lastError[id] = lastError
	}
	c.mu.Unlock()
	if changed {
		c.changed()
	}
}

// launchers are the package launchers an agent's command may not be: they
// download what they run. The ones in launcherVerbs only with that first
// argument.
var (
	launchers     = []string{"npx", "uvx", "bunx"}
	launcherVerbs = map[string][]string{"pnpm": {"dlx", "exec"}, "npm": {"dlx", "exec"}, "yarn": {"dlx", "exec"}}
	// adapters are known third-party ACP adapters of agents KoeCode runs
	// natively or does not ship.
	adapters = []string{"claude-agent-acp", "codex-acp", "amp-acp", "pi-acp"}
)

// executableName is the name of a command's executable, lower case and
// without a Windows extension.
func executableName(command string) string {
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(command, `\`, "/")))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		base = strings.TrimSuffix(base, ext)
	}
	return base
}

// bareCommand tells whether command is a bare name, with no folder.
func bareCommand(command string) bool {
	return command != "" && !strings.ContainsAny(command, `/\`)
}

// checkCommand turns down a package launcher or a known adapter.
func checkCommand(command string, args []string) error {
	exe := executableName(command)
	if slices.Contains(launchers, exe) {
		return provider.AgentLauncherError(exe)
	}
	if verbs, ok := launcherVerbs[exe]; ok && len(args) > 0 && slices.Contains(verbs, strings.ToLower(args[0])) {
		return provider.AgentLauncherError(exe + " " + args[0])
	}
	if slices.Contains(adapters, exe) {
		return provider.AgentAdapterError(exe)
	}
	return nil
}

// UserID is the id of an agent the user adds with name: UserIDPrefix and
// the name in lower case, with a hyphen for each run of other characters;
// "" when nothing is left of the name.
func UserID(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	if b.Len() == 0 {
		return ""
	}
	return UserIDPrefix + b.String()
}

// Add adds an agent the user gives by its name and command: it is saved
// in the file only after the installed agent answers initialize.
func (c *Catalog) Add(ctx context.Context, name, command string, args []string) (provider.AgentInfo, error) {
	return c.add(ctx, name, command, args, c.checkACP)
}

func (c *Catalog) add(ctx context.Context, name, command string, args []string, check func(context.Context, Agent) error) (provider.AgentInfo, error) {
	name, command = strings.TrimSpace(name), strings.TrimSpace(command)
	if name == "" {
		return provider.AgentInfo{}, provider.AgentNameRequiredError()
	}
	if command == "" {
		return provider.AgentInfo{}, provider.AgentCommandRequiredError()
	}
	id := UserID(name)
	if id == "" {
		return provider.AgentInfo{}, provider.AgentNameRequiredError()
	}
	if err := checkCommand(command, args); err != nil {
		return provider.AgentInfo{}, err
	}
	e := entry{id: id, name: name, command: command, args: slices.Clone(args), origin: provider.AgentFromUser}
	c.mu.Lock()
	if c.find(id) != nil {
		c.mu.Unlock()
		return provider.AgentInfo{}, provider.AgentIDTakenError(id)
	}
	c.mu.Unlock()
	if err := check(ctx, Agent{ID: id, Name: name, Command: command, Args: e.args}); err != nil {
		return provider.AgentInfo{}, err
	}
	c.mu.Lock()
	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		return provider.AgentInfo{}, err
	}
	if c.find(id) != nil {
		c.mu.Unlock()
		return provider.AgentInfo{}, provider.AgentIDTakenError(id)
	}
	users := append(slices.Clone(c.users), e)
	if err := c.save(users); err != nil {
		c.mu.Unlock()
		return provider.AgentInfo{}, err
	}
	c.users = users
	c.mu.Unlock()
	info, _ := c.Lookup(ctx, id)
	c.changed()
	return info, nil
}

// Remove removes an agent the user added; its sessions stay saved, and
// starting one fails with provider.AgentRemovedText.
func (c *Catalog) Remove(_ context.Context, id string) error {
	c.mu.Lock()
	e := c.find(id)
	switch {
	case e == nil:
		c.mu.Unlock()
		return provider.AgentUnknownError(id)
	case e.origin == provider.AgentIncluded:
		c.mu.Unlock()
		return provider.AgentIncludedError(e.name)
	}
	users := slices.DeleteFunc(slices.Clone(c.users), func(u entry) bool { return u.id == id })
	if err := c.save(users); err != nil {
		c.mu.Unlock()
		return err
	}
	c.users = users
	delete(c.found, id)
	delete(c.login, id)
	delete(c.lastError, id)
	delete(c.modes, id)
	delete(c.efforts, id)
	delete(c.models, id)
	c.mu.Unlock()
	c.changed()
	return nil
}

// save writes users to the file (folder 0700, file 0600); c.mu is held.
func (c *Catalog) save(users []entry) error {
	if c.opts.File == "" {
		return nil
	}
	f := userFile{Agents: make([]userAgent, 0, len(users))}
	for _, u := range users {
		f.Agents = append(f.Agents, userAgent{ID: u.id, Name: u.name, Command: u.command, Args: u.args})
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := platform.EnsureDir(filepath.Dir(c.opts.File)); err != nil {
		return fmt.Errorf("acp: user agents: %w", err)
	}
	if err := platform.WriteFileAtomic(c.opts.File, data); err != nil {
		return fmt.Errorf("acp: user agents: %w", err)
	}
	return nil
}
