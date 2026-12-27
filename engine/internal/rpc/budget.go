// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import "unicode/utf8"

// The size of a result: a call has a budget of bytes for its
// encoded result (Call.ResultBudget, 0 is no limit), and the cost of a text
// is estimated in the costliest encoding a connection may use, so a result
// that fits never makes a frame larger than the limit. A handler whose
// result could be large keeps its own overhead (what the result takes
// besides its texts: the keys, the map and array headers, a truncated
// flag) and cuts its texts to the Room left.

// Unlimited is the room of a call with no budget.
const Unlimited = int(^uint(0) >> 1)

// Room is what the texts of a result may take when the call has budget
// bytes (Call.ResultBudget) and the rest of the result takes overhead:
// Unlimited when budget is not positive, never less than 0.
func Room(budget, overhead int) int {
	if budget <= 0 {
		return Unlimited
	}
	return max(budget-overhead, 0)
}

// TextCost is what s takes encoded: the larger of MessagePack (its bytes
// and a header) and JSON (quoted and escaped, with <, > and & as \u00XX,
// as encoding/json writes them). s is valid UTF-8.
func TextCost(s string) int {
	return max(len(s)+5, JSONCost(s)+2)
}

// JSONCost is the length of s escaped in a JSON string, without quotes.
func JSONCost(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case r == '"' || r == '\\' || r == '\n' || r == '\r' || r == '\t' || r == '\b' || r == '\f':
			n += 2
		case r < 0x20 || r == '<' || r == '>' || r == '&' || r == ' ' || r == ' ':
			n += 6
		default:
			n += utf8.RuneLen(r)
		}
	}
	return n
}
