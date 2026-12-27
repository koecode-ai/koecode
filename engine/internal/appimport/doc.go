// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package appimport is the hand-over from the closed Mac app to the engine:
// everything that knows the app's own formats lives here, so it can go as a
// whole once the app no longer needs it.
//
//   - the app's preferences (its projects and sessions) and session task files,
//     read at headless startup and on legacy.import, plus open decisions;
//   - the app's identity and trusted devices, handed over by identity.import;
//   - the import records (Ledger) and the app's dates (Date).
//
// It only reads the app's data, never writes it. The engine's areas keep
// generic operations (append, replace a scope's list); this package turns
// the app's files into their values and calls them.
package appimport
