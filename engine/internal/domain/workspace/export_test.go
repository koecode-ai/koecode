// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package workspace

import "slices"

// SkippedDirectories is the list of SkippedDirectory, sorted.
func SkippedDirectories() []string {
	out := make([]string, 0, len(skipped))
	for name := range skipped {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// LessNatural is CompareNatural(a, b) < 0.
func LessNatural(a, b string) bool { return CompareNatural(a, b) < 0 }
