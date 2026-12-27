// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package qwen runs Qwen Code's own terminal interface in the session's
// PTY and follows it through the core of the agents that do so
// (internal/provider/tuihooks), as Claude Code's provider does: its
// profile (profile.go), its launch (launch.go), the system defaults file
// that carries the engine's hooks (defaults.go), its provider
// (provider.go) and its session's extension (session.go), which reads its
// dual output (stream.go).
//
// Qwen Code is a catalogue agent: where its terminal interface cannot be
// followed, its sessions run over ACP (internal/provider/acp), which
// builtin wires to this package. Nothing here imports the ACP provider.
//
// What Qwen Code does is measured on its recordings
// (internal/testutil/fakeqwen/recordings, README.md).
package qwen
