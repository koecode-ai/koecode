// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import "slices"

// cycleIn is a cycle of the graph of nodes whose edges next gives: the
// nodes on it, in the order each leads to the next; nil when the graph has
// none. The nodes are visited in their order, and each node's edges in
// theirs, so the same graph always gives the same cycle.
func cycleIn[K comparable](nodes []K, next func(K) []K) []K {
	const visiting, done = 1, 2
	marks := map[K]int{}
	var stack []K
	var visit func(n K) []K
	visit = func(n K) []K {
		switch marks[n] {
		case done:
			return nil
		case visiting:
			start := slices.Index(stack, n)
			if start < 0 {
				return []K{n}
			}
			return slices.Clone(stack[start:])
		}
		marks[n] = visiting
		stack = append(stack, n)
		for _, m := range next(n) {
			if c := visit(m); c != nil {
				return c
			}
		}
		stack = stack[:len(stack)-1]
		marks[n] = done
		return nil
	}
	for _, n := range nodes {
		if c := visit(n); c != nil {
			return c
		}
	}
	return nil
}
