// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package processes is the engine's domain of project processes: the
// long-running commands of a project (dev servers, watchers) that the user
// defines, starts, stops, restarts, reads and removes.
//
// The definitions live in <data>/processes/, one jsonfile per project: the
// engine keeps its own data and never writes the app's files. Their live
// state is in memory: nothing starts by itself, and an engine that starts
// again has every process idle. The processes run through internal/host
// with the owner project/<id> and the slot proc:<name>, so they are
// tracked and cleaned up as the sessions' are.
//
// The package imports neither transport, server nor any other domain
// package.
package processes
