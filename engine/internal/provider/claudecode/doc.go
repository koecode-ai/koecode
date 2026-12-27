// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package claudecode is the Claude Code provider: the command builder, the
// --settings hooks and their HTTP server, the transcript watcher and history,
// and how prompts and permission answers are written into the CLI's PTY.
//
// Prompts are typed into the PTY only while the CLI reads its terminal: its
// tty is in raw mode and what was written before was read. A canonical tty
// (the REPL mounting, at launch or after /clear) is not read, and its line
// discipline throws away input past about 1 KB; a CLI busy for a moment
// reads all that waits in one go, as a paste, and an Enter read with the
// text is one more line break. Every piece and the Enter wait for the CLI
// to read (the PTY's Canonical) up to Typing.RawModeWait, the deadline on
// the CLI; past it the prompt fails with tuihooks.ErrTerminalNotReading and
// nothing more of it is typed, so a prompt never reaches the agent cut.
//
// Ctrl+S parks the draft, including pastes and images. Submitting restores
// it automatically. With an image parked, 2.1.335 added a leading space to
// the submitted text despite an empty editor. 2.1.358 did not. Provenance
// already trims outer whitespace when matching the transcript.
//
// Plan agents run through the one runner core (printrun.Runner), which owns
// the job table, the Ready check, the awake-time and stall limits, the
// stop reason and the finish for every agent. This package is its Claude
// Code driver (PrintRunner): `claude -p` with stream-json, piped. What only
// it does stays here, each with its reason: reading the stream (the reply,
// the usage and the stall signal: the last event, the tool calls pending),
// the live agents' pid record and KillOrphans, and the pipe-drain bound.
package claudecode
