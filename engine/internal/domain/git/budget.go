// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

import (
	"strings"

	"koecode.ai/engine/internal/rpc"
)

// The size of a result: a call has a budget of bytes for its
// encoded result (rpc.Call.ResultBudget, 0 is no limit), and the cost of a
// text is estimated in the costliest encoding a connection may use
// (rpc.TextCost), so a result that fits never makes a frame larger than the
// limit.

// resultOverhead is what a result takes besides its texts: the keys, the
// map and array headers, a truncated flag.
const resultOverhead = 512

// clean is git's output as text: invalid UTF-8 (a latin-1 file in a diff)
// becomes U+FFFD, so it encodes in MessagePack and JSON alike.
func clean(b []byte) string {
	return strings.ToValidUTF8(string(b), "�")
}

// diffStart is how a file's diff starts in git's output.
const diffStart = "diff --git "

// fitDiff cuts diff to cost at most room: at the start of a file's diff, so
// the client never gets half a file. cut is true when something was left
// out.
func fitDiff(diff string, room int) (out string, cut bool) {
	if rpc.TextCost(diff) <= room {
		return diff, false
	}
	// Each file's diff, in order, and what the kept prefix costs so far.
	used := 7 // quotes and headers of the string
	end := 0
	for end < len(diff) {
		next := strings.Index(diff[end+1:], "\n"+diffStart)
		stop := len(diff)
		if next >= 0 {
			stop = end + 1 + next + 1 // after the newline
		}
		// JSON's escapes never take fewer bytes than MessagePack's raw text.
		c := rpc.JSONCost(diff[end:stop])
		if used+c > room {
			break
		}
		used += c
		end = stop
	}
	return diff[:end], true
}

// wholeFiles is a diff that git did not finish (its output overflowed):
// the files whose diff is complete, without the last, cut one.
func wholeFiles(diff string) string {
	if i := strings.LastIndex(diff, "\n"+diffStart); i >= 0 {
		return diff[:i+1]
	}
	return ""
}

// fitList cuts list to cost at most room, at an entry. cut is true when
// something was left out.
func fitList(list []string, room int) (out []string, cut bool) {
	used := 5
	for i, s := range list {
		used += rpc.TextCost(s) + 1
		if used > room {
			return list[:i], true
		}
	}
	return list, false
}

// listCost is what list takes encoded.
func listCost(list []string) int {
	n := 5
	for _, s := range list {
		n += rpc.TextCost(s) + 1
	}
	return n
}

// share splits room among parts that would take costs: each gets what it
// needs when that is less than an even share, and what is left is shared
// again among the rest.
func share(costs []int, room int) []int {
	out := make([]int, len(costs))
	left := room
	open := make([]bool, len(costs))
	n := len(costs)
	for i := range open {
		open[i] = true
	}
	for n > 0 {
		even := left / n
		settled := false
		for i, c := range costs {
			if open[i] && c <= even {
				out[i], open[i] = c, false
				left -= c
				n--
				settled = true
			}
		}
		if !settled {
			for i := range costs {
				if open[i] {
					out[i] = even
				}
			}
			break
		}
	}
	return out
}
