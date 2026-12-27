// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"encoding/json"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// The size of process.output's result: a call has a budget of
// bytes for its encoded result (rpc.Call.ResultBudget, 0 is no limit), and
// the cost of a text is estimated in the costliest encoding a connection
// may use (rpc.TextCost), so a result that fits never makes a frame larger
// than the limit. 1000 lines of up to 4000 bytes (what process.output may
// ask for) do not fit in a KoeWire frame.

// resultOverhead is what the result takes besides its lines and its
// process: the keys and the map and array headers.
const resultOverhead = 256

// fitLines is the newest of lines that fit, with the process pp, in a
// result of budget bytes: the oldest are left out (all are kept when budget
// is not positive). The lines are valid UTF-8 (outputBuffer).
func fitLines(lines []string, pp koewire.ProjectProcess, budget int) []string {
	if budget <= 0 {
		return lines
	}
	room := budget - resultOverhead
	if b, err := json.Marshal(pp); err == nil {
		room -= len(b)
	}
	return FitLines(lines, room)
}

// FitLines is the newest of lines whose encoded cost (each a string of its
// own, in the costliest encoding) adds up to at most room: the oldest are
// left out. The lines are valid UTF-8, as Service.Output gives them.
func FitLines(lines []string, room int) []string {
	for i := len(lines) - 1; i >= 0; i-- {
		room -= rpc.TextCost(lines[i])
		if room < 0 {
			return lines[i+1:]
		}
	}
	return lines
}
