// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package mcpconfig is the engine's domain of MCP server configuration: the
// MCP servers each project's sessions get, whatever their agent. Each
// project's own servers and its switch are the engine's (Store); the rest
// is Claude Code's configuration, read and changed in its files as the
// app's MCP editor does.
//
//   - The project's own servers (origin engine) and the names it turned
//     off: <data>/mcpconfig/projects/<project id>.json, private (0600), by
//     the project's id and never in a folder of it nor in ~/.claude.json, so
//     two projects that share a folder keep theirs apart. The file goes
//     when the project is deleted (Service.ForgetProject, on
//     project.removed, Service.FollowRemovals).
//   - User servers: ~/.claude.json → mcpServers.
//   - Local servers and the per-folder disable list: ~/.claude.json →
//     projects[<key>].mcpServers and .disabledMcpServers, where <key> is
//     the folder with symlinks resolved or the root of the git repository
//     that contains it.
//   - Project servers: .mcp.json → mcpServers, from the folder and every
//     parent up to /, the closest file winning; they need approval in each
//     folder (enabledMcpjsonServers, disabledMcpjsonServers,
//     enableAllProjectMcpServers), kept in the entry, the folder's
//     .claude/settings.local.json and settings.json, the git root's and the
//     user's settings.
//   - Tool permissions: permissions.deny of those settings files, with rules
//     mcp__<server>__<tool> (RuleTool), written only in the root's and the
//     Claude Code sessions' folders (ClaudeCodeFolders), which only Claude
//     Code reads.
//
// Precedence of a name defined in several scopes: the project's own, then
// local, then an approved project server, then user (an unapproved project
// server leaves the user one in effect). A name the project turned off,
// or the folder (disabledMcpServers), reaches no session.
//
// What a session gets (Resolver.ForSession, through the engine's one
// Service: Service.ForSession) is that same resolution for its project in
// its folder, the one mcp_config.get shows: the one place that
// decides which servers reach a session, whatever its agent.
//
// Writes: the project's own servers and its switch go to Store, atomically.
// Of Claude Code's files, what the CLI has a command for goes through it;
// the rest (a name taken out of disabledMcpServers, approvals, deny rules)
// through Writer, which patches
// only the text of the key it changes (SetJSONValue), writes atomically,
// re-reads to check and retries once, and keeps a copy of ~/.claude.json in
// <data>/mcpconfig/backups before its first write (the last ten); so it does
// of another agent's file it writes (SetValue, AddToList), each file's
// copies named by its path and kept apart (the last ten of each).
//
// Tools of a server (Lister): Claude Code has no command that lists them, so
// the engine runs the MCP handshake itself, stdio through the login shell in
// the folder and streamable HTTP (401 or 403: needs authentication; legacy
// SSE: not listable), within ten seconds, and keeps each result per
// definition while it runs.
//
// A project's folders are its root plus the folders of its sessions, of
// every agent; the state is read at the root and every other folder is
// compared with it.
//
// The package imports neither transport, server nor any other domain
// package (only the session bus, to hear of a project's removal); it uses
// the KoeWire types of wire/koewire directly.
package mcpconfig
