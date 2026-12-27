// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"path/filepath"
	"slices"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider/builtin"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// modelsFile keeps, in the plans' folder, the last list of models Claude
// Code gave.
const modelsFile = "models.json"

// newModelCatalog is Claude Code's list of models, kept in the plans'
// folder (models.json), as the engine knows it: asked to the installed CLI
// once per start, on the first read (RefreshIfNeeded). A change reaches
// the clients as agents.changed (Claude Code's catalogue entry carries the
// list).
func (e *engine) newModelCatalog(hooks serveHooks) *builtin.ModelCatalog {
	return builtin.NewModelCatalog(builtin.ModelCatalogOptions{
		Executable: hooks.printExecutable,
		Shell:      hooks.printShell,
		Env:        hooks.printEnv,
		File:       filepath.Join(e.dirs.State, plans.DirName, modelsFile),
		// Called from a refresh, which only the clients' reads start:
		// the session manager is made by then.
		OnChange: e.publishAgents,
		Logger:   e.log,
	})
}

// newPowerSource is the machine's power source, read while watched, and
// answers engine.power on reg with it; publish sends its changes
// (engine.power_changed).
func newPowerSource(reg *rpc.Registry, watched func() bool, publish func(koewire.Message)) *platform.PowerSource {
	var power *platform.PowerSource
	power = platform.NewPowerSource(platform.PowerSourceConfig{
		Watched:  watched,
		OnChange: func() { publish(&koewire.EnginePowerChanged{OnBattery: power.OnBattery()}) },
	})
	server.RegisterPower(reg, power.OnBattery)
	return power
}

// enginePublisher sends an engine-wide event through the session manager's
// bus.
func enginePublisher(mgr *session.Manager) func(koewire.Message) {
	return func(m koewire.Message) {
		mgr.Publish(session.Event{Topic: session.Topic{Kind: session.TopicEngine}, Frame: m, Time: time.Now()})
	}
}

// userClientConnected tells whether a client of the user's (not a session's
// process) is connected.
func (e *engine) userClientConnected() bool {
	return slices.ContainsFunc(e.srv.Conns(), func(c *server.Conn) bool { return c.Principal().Role != rpc.RoleSession })
}
