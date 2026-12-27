// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"log/slog"
	"os"

	"koecode.ai/engine/internal/mcp"
	"koecode.ai/engine/internal/mcp/catalog"
)

// SocketEnv is the environment variable through which the engine tells the
// `koecode mcp` of its sessions where its local socket is (--mcp-config). It
// names no session: the engine finds the caller by ancestry.
const SocketEnv = "KOECODE_SOCKET"

// mcpCommand is `koecode mcp`: the `koecode` MCP server a session's agent
// starts over stdio. It talks to the engine only on its
// local socket: --socket, else $KOECODE_SOCKET, else the default one of
// --data-dir.
//
// $KOECODE_SESSION_ROLE (catalog.RoleEnv, standard when unset) filters the
// tools it lists and lets through; the engine checks the role again by
// ancestry on every call.
func mcpCommand(env *cliEnv, args []string) int {
	var o localFlags
	fs := newLocalFlagSet(env, "mcp", &o)
	if fs.Parse(args) != nil || !noArgs(env, fs) {
		return 2
	}
	sock := o.socket
	if sock == "" {
		sock = os.Getenv(SocketEnv)
	}
	if sock == "" || o.dataDir != "" && o.socket == "" {
		var err error
		if _, sock, err = localPaths(localFlags{dataDir: o.dataDir}); err != nil {
			fmt.Fprintln(env.stderr, err)
			return 1
		}
	}
	ctx, stop := signalContext()
	defer stop()
	engine := &mcp.SocketEngine{Socket: sock, Version: version}
	defer engine.Close()
	// Standard output is the protocol; the log goes to standard error, which
	// Claude Code keeps in its MCP log.
	log := slog.New(slog.NewTextHandler(env.stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if err := mcp.Serve(ctx, env.stdin, env.stdout, mcp.Options{
		Engine: engine, Version: version, Log: log,
		Role:    catalog.ParseRole(os.Getenv(catalog.RoleEnv)),
		AskUser: os.Getenv(catalog.AskUserEnv) == "1",
	}); err != nil && ctx.Err() == nil {
		fmt.Fprintln(env.stderr, err)
		return 1
	}
	return 0
}
