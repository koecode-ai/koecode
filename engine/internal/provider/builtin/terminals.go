// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package builtin

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/antigravity"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/copilot"
	"koecode.ai/engine/internal/provider/qwen"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/wire/koewire"
)

// terminals wires the ACP agents' own terminals (acp.Terminal), which no
// agent's package may do: an agent imports no other. Each runs on the
// engine's one hook server, Claude Code's provider's (shared, so one
// server serves both agents), and reads the history the engine did not
// see live through the ACP provider (the agent over ACP, session/load).
type terminals struct {
	mu     sync.Mutex
	claude *claudecode.Provider
	acp    *acp.Provider
}

// set gives the providers New made; nil before (a terminal then cannot
// open, and its session runs over ACP).
func (t *terminals) set(claude *claudecode.Provider, a *acp.Provider) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.claude, t.acp = claude, a
	t.mu.Unlock()
}

func (t *terminals) providers() (*claudecode.Provider, *acp.Provider) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.claude, t.acp
}

// catalog are the terminals the ACP catalogue chooses from, by the profile
// its entries name: each with its profile's minimum version
// and systems, bounded at its start as an ACP start is (opts.StartTimeout).
func (t *terminals) catalog(opts acp.Options) map[string]acp.Terminal {
	bound := opts.StartTimeout
	if bound <= 0 {
		bound = acp.DefaultStartTimeout
	}
	return map[string]acp.Terminal{
		"antigravity": {MinVersion: antigravity.MinVersion, Systems: antigravity.Systems(),
			Open: func(ctx context.Context, cfg provider.SessionConfig, host provider.Host, exe string) (provider.Session, error) {
				claude, a := t.providers()
				if claude == nil || a == nil {
					//lint:ignore ST1005 Antigravity is a product name in the fallback notice.
					return nil, errors.New("Antigravity terminal unavailable")
				}
				server, err := claude.Server()
				if err != nil {
					return nil, err
				}
				s, err := antigravity.Start(server, host, tuihooks.LaunchInput{Config: cfg, Executable: exe, Shell: opts.Shell, Env: opts.Env}, bound)
				if err != nil {
					return nil, err
				}
				s.HistoryReader = acpHistory(a)
				return s, nil
			}},
		"copilot": {MinVersion: copilot.MinVersion, Systems: copilot.Systems(),
			Open: func(ctx context.Context, cfg provider.SessionConfig, host provider.Host, exe string) (provider.Session, error) {
				claude, a := t.providers()
				if claude == nil || a == nil {
					//lint:ignore ST1005 Copilot is a product name in the fallback notice.
					return nil, errors.New("Copilot terminal unavailable")
				}
				log := opts.Logger
				if log == nil {
					log = slog.Default()
				}
				env := agentkit.ServerEnv(ctx, cfg, agentkit.ServerOptions{Shell: opts.Shell, Env: opts.Env}, "copilot", log)
				home, err := copilot.Preflight(cfg, env)
				if err != nil {
					return nil, err
				}
				server, err := claude.Server()
				if err != nil {
					return nil, err
				}
				s, err := copilot.Start(server, host, tuihooks.LaunchInput{Config: cfg, Executable: exe, Shell: opts.Shell, Env: opts.Env, New: ids.UUID()}, filepath.Join(home, "session-state"))
				if err != nil {
					return nil, err
				}
				s.StartTimeout = bound
				s.HistoryReader = acpHistory(a)
				return s, nil
			}},
		"qwen": {
			MinVersion: qwen.MinVersion,
			Systems:    qwen.Systems(),
			Open: func(ctx context.Context, cfg provider.SessionConfig, host provider.Host, exe string) (provider.Session, error) {
				claude, a := t.providers()
				if claude == nil || a == nil {
					return nil, errors.New("builtin: Qwen Code's terminal has no hook server")
				}
				p := qwen.New(qwen.Options{
					Executable: exe, Shell: opts.Shell, Env: opts.Env, StartTimeout: bound, Logger: opts.Logger,
					Server:  func() (*tuihooks.HookServer, error) { return claude.Server() },
					History: acpHistory(a),
				})
				return p.Open(ctx, cfg, host)
			},
		},
	}
}

// acpHistory reads a conversation of an ACP agent through the ACP
// provider: a session opened only to read it (HistoryOnly), in the slot
// of the session's own owner its ACP server takes.
func acpHistory(a *acp.Provider) qwen.HistoryFunc {
	return func(ctx context.Context, cfg provider.SessionConfig) ([]koewire.ChatItem, error) {
		cfg.HistoryOnly, cfg.KoeCodeMCP, cfg.StartFallback, cfg.InitialPrompt = true, nil, nil, ""
		s, err := a.Open(ctx, cfg, provider.AllowAll{})
		if err != nil {
			return nil, err
		}
		defer s.Close()
		go func() {
			for range s.Events() {
			}
		}()
		return s.History(ctx)
	}
}
