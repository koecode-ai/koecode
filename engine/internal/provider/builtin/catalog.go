// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package builtin

import (
	"context"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/wire/koewire"
)

// CatalogOptions configure the ACP part of the agent catalogue.
type CatalogOptions = acp.CatalogOptions

// UserAgentsFile is the name of the file of the user's agents.
const UserAgentsFile = acp.UserAgentsFile

// Engine is what the engine runs: the providers of its sessions (one per
// kind, the first the default) and the agent catalogue.
type Engine struct {
	Providers []provider.Provider
	Catalog   *Catalog
}

// New composes the engine's agents. natives, when not nil, replaces the
// native providers (tests: the fakes); the ACP provider is added after
// them unless natives gives one. The catalogue describes the native
// agents the engine runs (runs) again on each read, so Claude Code shows
// as its CLI is now; one the engine does not run stays as it was described
// here and shows after a restart, as the engine only runs it then.
//
// The ACP agents with a terminal of their own (Qwen Code's) get it from
// here (terminals): the catalogue chooses it for each session, on the hook
// server Claude Code's provider starts, the engine's only one.
func New(opts Options, natives func() []provider.Provider) (*Engine, error) {
	if opts.ACP.Shell == "" {
		opts.ACP.Shell = opts.Catalog.Shell
	}
	opts.terminals = &terminals{}
	opts.Catalog.Terminals = opts.terminals.catalog(opts.ACP)
	acat, err := acp.NewCatalog(opts.Catalog)
	if err != nil {
		return nil, err
	}
	opts.ACP.Agents = acat.Agent
	opts.ACP.Reported = acat.Report
	opts.ACP.ReportedModels = acat.ReportModels
	opts.ACP.ReportedModes = acat.ReportModes
	opts.ACP.ReportedEfforts = acat.ReportEfforts
	opts.ACP.Terminal = acat.Terminal
	opts.ACP.TerminalFailed = acat.TerminalFailed
	ctx := context.Background()
	cat := &Catalog{acp: acat, onChange: opts.Catalog.OnChange}
	var ps []provider.Provider
	if natives == nil {
		for _, a := range Agents(opts) {
			info := a.Describe(ctx)
			if !runs(info) {
				cat.add(info, nil)
				continue
			}
			ps = append(ps, a)
			if info.Kind != acp.Kind {
				cat.add(info, a)
			}
		}
	} else {
		ps = natives()
		for _, p := range ps {
			if p.Kind() == acp.Kind {
				continue
			}
			info := provider.AgentInfo{Kind: p.Kind(), Name: string(p.Kind()), Available: true,
				Capabilities: p.Capabilities(), PermissionModes: provider.AllPermissionModes()}
			a, _ := p.(provider.Agent)
			if a != nil {
				info = a.Describe(ctx)
			}
			cat.add(info, a)
		}
		if !slices.ContainsFunc(ps, func(p provider.Provider) bool { return p.Kind() == acp.Kind }) {
			ps = append(ps, acp.New(opts.ACP))
		}
		var claude *claudecode.Provider
		var a *acp.Provider
		for _, p := range ps {
			switch p := p.(type) {
			case *claudecode.Provider:
				claude = p
			case *acp.Provider:
				a = p
			}
		}
		opts.terminals.set(claude, a)
	}
	return &Engine{Providers: ps, Catalog: cat}, nil
}

// nativeInfo is a native agent's catalogue entry: its kind is its id, and
// its sign-in unchecked until the agent says what it learned of it.
func nativeInfo(info provider.AgentInfo) provider.AgentInfo {
	info.ID = string(info.Kind)
	info.Origin = provider.AgentIncluded
	if info.Login == "" {
		info.Login = provider.AgentLoginUnknown
	}
	if info.DefaultPermissionMode == "" {
		info.DefaultPermissionMode = provider.NewSessionMode(info.PermissionModes)
	}
	return info
}

// native is a native agent's entry of the catalogue.
type native struct {
	// id is the entry's catalogue id.
	id string
	// agent describes the entry as it is now; nil for an agent the engine
	// does not run, whose entry stays as it was described at the start.
	agent provider.Agent
	// info is the entry as it was last described (Catalog.mu).
	info provider.AgentInfo
}

// Catalog is the agent catalogue (provider.AgentCatalog): the native
// agents, then the ACP agents the engine ships with, then the user's.
type Catalog struct {
	// mu guards the natives' info.
	mu      sync.Mutex
	natives []native
	// onChange is called after a read found a native agent's entry
	// changed, as the ACP catalogue's (acp.CatalogOptions.OnChange).
	onChange func()
	acp      *acp.Catalog
	// claudeModels, when set, is Claude Code's model catalog
	// (UseClaudeModels).
	claudeModels atomic.Pointer[ModelCatalog]
}

// add appends a native agent's entry, described as info; agent describes
// it again on each read, nil never.
func (c *Catalog) add(info provider.AgentInfo, agent provider.Agent) {
	info = nativeInfo(info)
	c.natives = append(c.natives, native{id: info.ID, agent: agent, info: info})
}

// UseClaudeModels makes Claude Code's entry offer the models of m as they
// are on each use, instead of the ones described at start: the engine
// asks the installed CLI for them after it started.
func (c *Catalog) UseClaudeModels(m *ModelCatalog) { c.claudeModels.Store(m) }

var _ provider.AgentCatalog = (*Catalog)(nil)

// List implements provider.AgentCatalog: every agent as it is now. The
// native agents the engine runs are described again, and each ACP agent's
// CLI is looked for again.
func (c *Catalog) List(ctx context.Context) []provider.AgentInfo {
	c.describe(ctx, "")
	return append(c.Natives(), c.acp.List(ctx)...)
}

// Snapshot is the catalogue as the last read saw it, without describing
// any agent nor looking for any CLI: what agents.changed sends.
func (c *Catalog) Snapshot() []provider.AgentInfo {
	return append(c.Natives(), c.acp.Snapshot()...)
}

// describe reads again the native agents the engine runs, the one with
// catalogue id id or all of them for "": each says whether it can run
// now (provider.Agent.Describe: Claude Code looks for its CLI and reads
// the version of an install it has not read). An entry that changed since
// the last read calls onChange.
func (c *Catalog) describe(ctx context.Context, id string) {
	changed := false
	for i := range c.natives {
		n := &c.natives[i]
		if n.agent == nil || (id != "" && n.id != id) {
			continue
		}
		info := nativeInfo(n.agent.Describe(ctx))
		c.mu.Lock()
		if !reflect.DeepEqual(n.info, info) {
			n.info, changed = info, true
		}
		c.mu.Unlock()
	}
	if changed && c.onChange != nil {
		c.onChange()
	}
}

// Natives are the native agents' entries as they were last described.
func (c *Catalog) Natives() []provider.AgentInfo {
	claude := c.claudeModels.Load()
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]provider.AgentInfo, len(c.natives))
	for i, n := range c.natives {
		info := n.info
		info.Capabilities = slices.Clone(info.Capabilities)
		info.PermissionModes = slices.Clone(info.PermissionModes)
		info.Models = slices.Clone(info.Models)
		if claude != nil && info.Kind == koewire.AgentProviderClaudeCode {
			info.Models = claudecode.AgentModels(claude.Models())
		}
		out[i] = info
	}
	return out
}

// Lookup implements provider.AgentCatalog: the agent id as it is now.
func (c *Catalog) Lookup(ctx context.Context, id string) (provider.AgentInfo, bool) {
	c.describe(ctx, id)
	for _, info := range c.Natives() {
		if info.ID == id {
			return info, true
		}
	}
	return c.acp.Lookup(ctx, id)
}

var _ provider.AgentNamer = (*Catalog)(nil)

// AgentName implements provider.AgentNamer: the name of the agent id from
// what the catalogue holds, without describing any agent nor looking for
// any CLI.
func (c *Catalog) AgentName(id string) (string, bool) {
	c.mu.Lock()
	for _, n := range c.natives {
		if n.id == id {
			c.mu.Unlock()
			return n.info.Name, true
		}
	}
	c.mu.Unlock()
	return c.acp.AgentName(id)
}

// Add implements provider.AgentCatalog: the user's agents are ACP agents.
func (c *Catalog) Add(ctx context.Context, name, command string, args []string) (provider.AgentInfo, error) {
	return c.acp.Add(ctx, name, command, args)
}

// Remove implements provider.AgentCatalog: a native agent is included.
func (c *Catalog) Remove(ctx context.Context, id string) error {
	for _, info := range c.Natives() {
		if info.ID == id {
			return provider.AgentIncludedError(info.Name)
		}
	}
	return c.acp.Remove(ctx, id)
}
