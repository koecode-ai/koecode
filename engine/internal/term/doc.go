// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package term runs PTYs (creack/pty) for the terminals of internal/host (a
// session's agent and shell, a project's processes), keeps their scrollback
// and fans their output out to several viewers, one of which drives the
// size.
package term
