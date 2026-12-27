// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

// A message of the engine's goes into the running turn through the core
// session (tuihooks.Session.SendInTurn): the additionalContext of the
// answer to the main thread's next PostToolUse hook, which the CLI gives
// the model right after the tool's result.
//
// Measured with the CLI 2.1.331 (HTTP hooks, as the engine's): the text
// arrives whole and in order up to maxInTurnContext characters; one longer
// is saved to a file and the model sees a 2 KB preview of it, so such a
// message does not go in the turn (ErrInTurnUnfit: the profile's
// InTurnLimit). The model takes the text as the user's word: an
// instruction in it is followed with no confirmation asked.

// maxInTurnContext is the most characters of additionalContext the CLI
// gives the model inline (measured: 10,000 inline, 10,001 to a file).
const maxInTurnContext = 10000
