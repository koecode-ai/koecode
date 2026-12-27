// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package agentsettings is the engine's agent settings: what every client
// sees and the engine applies when
// it launches each agent.
//
// The common settings are the default agent of new sessions, the default
// agent of plans and whether commits drop the AI co-authorship. Each agent
// of the catalogue has its default permission mode, its default model
// (when it offers models), whether it shows in «New session», whether
// plans may use it (only when it runs unattended). What is not saved is the default, and
// every value can go back to it.
//
// They live in <state>/agents/settings.json (folder 0700, file 0600). The
// user's MCP servers are not here: they stay in ~/.claude.json
// (internal/domain/mcpconfig).
package agentsettings
