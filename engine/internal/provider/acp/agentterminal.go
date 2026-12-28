// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Terminal is an ACP agent's own terminal interface, which another
// provider runs on the engine's shared core of terminals with hooks
// (tuihooks): Qwen Code's. builtin, which names both, gives it by the
// profile an included entry names (entry.terminal). A session of the agent
// stays this provider's in KoeWire (provider acp, its agent's id), with
// the capabilities its terminal announces.
type Terminal struct {
	// Open opens an interactive session of the agent in its terminal, with
	// the CLI found at exe.
	Open func(ctx context.Context, cfg provider.SessionConfig, host provider.Host, exe string) (provider.Session, error)
	// MinVersion is the oldest CLI the terminal's profile was recorded
	// with: an older one runs over ACP.
	MinVersion agentkit.Version
	// Systems are the operating systems (runtime.GOOS) where the profile's
	// recordings passed: on the others the agent runs over ACP.
	Systems []string
}

// TerminalChoice is the terminal a session of an agent opens in, and the
// CLI it runs (Catalog.Terminal).
type TerminalChoice struct {
	Terminal
	Exe     string
	Version agentkit.Version
	catalog *Catalog
}

// cliVersion is the version a CLI file declared, while the file stays the
// same.
type cliVersion struct {
	mod     time.Time
	version agentkit.Version
}

// terminalFailure is a timeout starting an agent's terminal, with the
// CLI it ran: remembered until the CLI's path or version changes.
type terminalFailure struct {
	exe     string
	version agentkit.Version
	reason  koewire.Text
}

// Terminal is the agent terminal a session of agent id opens in, the one
// decision of it: false, the session opens over ACP. It opens in its
// terminal only when the agent's entry names a terminal the catalogue was
// given (CatalogOptions.Terminals), on a system its profile passed on, its
// CLI is found and declares the profile's minimum version or a newer one
// (`--version`), and no start in that terminal timed out with this same CLI
// (TerminalFailed). Whether the session is interactive (not a plan agent,
// not a read of its history) is the provider's to tell.
func (c *Catalog) Terminal(ctx context.Context, id string) (TerminalChoice, bool) {
	c.mu.Lock()
	e := c.find(id)
	var es []entry
	if e != nil {
		es = []entry{*e}
	}
	c.mu.Unlock()
	if es == nil || es[0].terminal == "" {
		return TerminalChoice{}, false
	}
	t, ok := c.opts.Terminals[es[0].terminal]
	if !ok || t.Open == nil || !slices.Contains(t.Systems, c.system()) {
		return TerminalChoice{}, false
	}
	command := c.lookup(ctx, es)[0]
	if command == "" {
		return TerminalChoice{}, false
	}
	exe, err := c.cli(command).Path(ctx)
	if err != nil {
		return TerminalChoice{}, false
	}
	v, err := c.cliVersion(ctx, id, exe)
	if err != nil || !v.AtLeast(t.MinVersion) {
		c.log.Info("acp: the agent runs over ACP, not in its terminal: its CLI's version", "agent", id, "path", exe,
			"found", v, "minimum", t.MinVersion, "err", err)
		return TerminalChoice{}, false
	}
	c.mu.Lock()
	f, failed := c.terminalFailed[id]
	c.mu.Unlock()
	if failed && f.exe == exe && f.version == v {
		return TerminalChoice{}, false
	}
	return TerminalChoice{Terminal: t, Exe: exe, Version: v, catalog: c}, true
}

// TerminalFailed remembers that a start of agent id in its terminal timed out
// for reason (Options.TerminalFailed): its sessions open over ACP until its
// CLI's path or version changes.
func (c *Catalog) TerminalFailed(ctx context.Context, id string, reason koewire.Text) {
	choice, ok := c.Terminal(ctx, id)
	if !ok {
		return
	}
	c.mu.Lock()
	c.terminalFailed[id] = terminalFailure{exe: choice.Exe, version: choice.Version, reason: reason}
	c.mu.Unlock()
	c.log.Warn("acp: the agent's terminal did not start: its sessions run over ACP until its CLI changes", "agent", id,
		"path", choice.Exe, "version", choice.Version, "reason", reason.Text)
}

// UsageCLI resolves an included agent through the same shell and version
// cache as its terminal. A standalone command also works on ACP-only hosts.
func (c *Catalog) UsageCLI(ctx context.Context, id string, min agentkit.Version) (string, []string, bool) {
	c.mu.Lock()
	e := c.find(id)
	if e == nil || e.terminal != id {
		c.mu.Unlock()
		return "", nil, false
	}
	command := e.command
	c.mu.Unlock()
	exe, err := c.cli(command).Path(ctx)
	if err != nil {
		return "", nil, false
	}
	v, err := c.cliVersion(ctx, id, exe)
	if err != nil || !v.AtLeast(min) {
		return "", nil, false
	}
	return exe, term.CLIEnv(ctx, c.opts.Shell, exe, os.Environ()), true
}

// system is the operating system the catalogue decides for.
func (c *Catalog) system() string {
	if c.opts.System != "" {
		return c.opts.System
	}
	return runtime.GOOS
}

// Let the CLI select its version just as it does for the user's command,
// including terminal, ACP and usage launches. Copilot can run a newer
// cached package without changing the launcher on disk.
func (c *Catalog) cliVersion(ctx context.Context, id, exe string) (agentkit.Version, error) {
	if id == "copilot" {
		return c.readVersion(ctx, exe)
	}
	fi, err := os.Stat(exe)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	known, ok := c.versions[exe]
	c.mu.Unlock()
	if ok && known.mod.Equal(fi.ModTime()) {
		return known.version, nil
	}
	v, err := c.readVersion(ctx, exe)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	c.versions[exe] = cliVersion{mod: fi.ModTime(), version: v}
	c.mu.Unlock()
	return v, nil
}

func (c *Catalog) readVersion(ctx context.Context, exe string) (agentkit.Version, error) {
	read := c.opts.Version
	if read == nil {
		read = func(ctx context.Context, exe string) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, agentkit.LookupTimeout)
			defer cancel()
			return term.Version(ctx, exe, term.CLIEnv(ctx, c.opts.Shell, exe, os.Environ()))
		}
	}
	out, err := read(ctx, exe)
	if err != nil {
		return "", err
	}
	v, found := agentkit.ParseVersion(out)
	if !found {
		return "", errors.New("acp: no version in the CLI's --version")
	}
	return v, nil
}

// interactive tells whether a session of cfg is one a person follows: not
// a plan agent (nor the print runner's), not a read of its history. Only
// those open in an agent's terminal.
func interactive(cfg provider.SessionConfig) bool {
	return cfg.PlanAgent == nil && !cfg.HistoryOnly
}

// openTerminal opens a session of agent a in its terminal when the
// catalogue chooses it (Options.Terminal) and the session is interactive.
// When it does not open there, notice is the status line of the ACP
// session that opens instead, if it says why: the terminal's start failed
// after it opened (SessionConfig.StartFallback, remembered only for
// timeouts), or the open failed (a machine's system
// defaults file that cannot be read). A session nobody chose a terminal
// for has none.
func (p *Provider) openTerminal(ctx context.Context, cfg provider.SessionConfig, host provider.Host, a Agent) (provider.Session, *koewire.Text) {
	if fb := cfg.StartFallback; fb != nil {
		// A quick exit can be specific to the folder or session. Avoid
		// repeating a full readiness wait on every new session.
		if p.opts.TerminalFailed != nil && errors.Is(fb, context.DeadlineExceeded) {
			p.opts.TerminalFailed(ctx, a.ID, fb.Reason)
		}
		return nil, &fb.Reason
	}
	if p.opts.Terminal == nil || !interactive(cfg) {
		return nil, nil
	}
	t, ok := p.opts.Terminal(ctx, a.ID)
	if !ok {
		return nil, nil
	}
	s, err := t.Open(ctx, cfg, host, t.Exe)
	if err == nil {
		if t.catalog != nil && needsTerminalModes(a.ID) {
			t.catalog.learnModes(a, t, func() (terminalAnnouncement, error) {
				return p.terminalModes(a, t.Exe, cfg.Spawner)
			})
		}
		return s, nil
	}
	p.log.Warn("acp: the agent's terminal did not open: the session runs over ACP", "agent", a.ID, "session", cfg.SessionID, "err", err)
	var fe *provider.FallbackError
	if errors.As(err, &fe) {
		return nil, &fe.Reason
	}
	if errors.Is(err, provider.ErrFolderUntrusted) {
		reason := texts.AgentTerminalUntrusted(a.Name)
		return nil, &reason
	}
	reason := texts.AgentTerminalUnavailable(a.Name)
	return nil, &reason
}

// A terminal has no ACP announcements. Share one in-flight check across
// opens, and prefer modes reported by a real session over a late result.
type modeCheck struct {
	exe     string
	version agentkit.Version
	running bool
}

func needsTerminalModes(id string) bool { return id == "antigravity" || id == "copilot" }

func (c *Catalog) learnModes(a Agent, choice TerminalChoice, probe func() (terminalAnnouncement, error)) {
	id := a.ID
	c.mu.Lock()
	check := c.modeChecks[id]
	if check == nil || check.exe != choice.Exe || check.version != choice.Version {
		if check != nil {
			delete(c.modes, id)
		}
		check = &modeCheck{exe: choice.Exe, version: choice.Version}
		c.modeChecks[id] = check
	}
	if _, known := c.modes[id]; known || check.running {
		c.mu.Unlock()
		return
	}
	check.running = true
	c.mu.Unlock()
	go func() {
		result, err := probe()
		c.mu.Lock()
		check.running = false
		_, known := c.modes[id]
		if c.modeChecks[id] != check || known {
			c.mu.Unlock()
			return
		}
		if err != nil {
			var rpcErr *jsonrpc.Error
			if !errors.As(err, &rpcErr) || rpcErr.Code != codeAuthRequired {
				c.mu.Unlock()
				c.log.Debug("acp: terminal mode check failed", "agent", id)
				return
			}
			c.login[id] = provider.AgentLoginRequired
			c.lastError[id] = provider.LoginRequiredText(a.ID, a.Name)
		} else {
			c.login[id] = provider.AgentLoginOK
			delete(c.lastError, id)
			c.modes[id] = result.modes
			if len(result.models) > 0 {
				c.models[id] = result.models
			}
		}
		c.mu.Unlock()
		c.changed()
	}()
}
