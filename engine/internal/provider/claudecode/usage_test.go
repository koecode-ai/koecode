// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import "testing"

// The CLI writes one API message as several lines with its usage: the
// message counts once, and a later line only adds what grew.
func TestMessageUsageOncePerMessage(t *testing.T) {
	var m messageUsage
	first := Usage{Input: 3, Output: 5, CacheRead: 7, CacheCreate5m: 11, Model: "x", MessageID: "msg_1"}
	if u, ok := m.add(first); !ok || u.Input != 3 || u.Output != 5 || u.CacheRead != 7 || u.CacheCreate5m != 11 || u.Model != "x" {
		t.Fatalf("first line %+v %v", u, ok)
	}
	if u, ok := m.add(first); ok {
		t.Errorf("repeated line counted again: %+v", u)
	}
	grown := first
	grown.Output = 9
	if u, ok := m.add(grown); !ok || u.Input != 0 || u.Output != 4 || u.CacheRead != 0 {
		t.Errorf("grown line %+v %v", u, ok)
	}
	if u, ok := m.add(Usage{Input: 1, Output: 1, MessageID: "msg_2"}); !ok || u.Input != 1 {
		t.Errorf("next message %+v %v", u, ok)
	}
	// A line without a message id always counts.
	if _, ok := m.add(Usage{Input: 1}); !ok {
		t.Error("line without id dropped")
	}
}
