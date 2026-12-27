// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import "testing"

func TestVersion(t *testing.T) {
	v := Version("2.1.30")
	if !v.Known() || Version("").Known() {
		t.Error("Known")
	}
	if v.String() != "2.1.30" || Version("").String() != "" {
		t.Errorf("String: %q", v.String())
	}
	for _, c := range []struct {
		w    Version
		want int
	}{{Version("2.1.30"), 0}, {Version("2.1.4"), 1}, {Version("2.2.0"), -1}, {Version("10.0.0"), -1}} {
		if got := v.Compare(c.w); got != c.want {
			t.Errorf("%s vs %s = %d, want %d", v, c.w, got, c.want)
		}
	}
	if !v.AtLeast(Version("2.1.30")) || v.AtLeast(Version("2.1.31")) || Version("").AtLeast(Version("")) {
		t.Error("AtLeast")
	}
}

// A pre-release is older than its release and newer than the release
// before it; a version is only at least a known one.
func TestVersionPreRelease(t *testing.T) {
	for _, c := range []struct {
		v, min Version
		want   bool
	}{
		{"0.175.0", "0.175.0", true},
		{"0.175.0-alpha.3", "0.175.0", false},
		{"0.176.0-alpha.1", "0.175.0", true},
		{"0.175.0", "0.175.0-alpha.1", true},
		{"0.175.0-alpha.2", "0.175.0-alpha.1", true},
		{"garbage", "0.1.0", false},
		{"0.1.0", "", false},
	} {
		if got := c.v.AtLeast(c.min); got != c.want {
			t.Errorf("%q.AtLeast(%q) = %v", c.v, c.min, got)
		}
	}
	if v, ok := ParseVersion("codex-cli 0.175.0-alpha.3\n"); !ok || v != "0.175.0-alpha.3" || v.Numbers() != [3]int{0, 175, 0} {
		t.Errorf("ParseVersion = %q %v", v, ok)
	}
	if NewVersion(2, 1, 335) != "2.1.335" {
		t.Error("NewVersion")
	}
}
