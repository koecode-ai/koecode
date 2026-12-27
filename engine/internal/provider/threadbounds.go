// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"unicode/utf8"

	"koecode.ai/engine/internal/wire/koewire"
)

// Bounds of the work thread's items (../protocol/schema/koewire/README.md, «Chat»), the
// same for the live chat (internal/session) and for a provider's history:
// the chat record holds its items in memory, so none may grow with what
// the agent sends. A tool's diff is bounded by linediff and its output by
// OutputTail.
const (
	// MaxToolLocations is how many locations a tool item keeps, the first.
	MaxToolLocations = 64
	// MaxLocationPath is the longest path a location keeps; a longer one
	// is left out.
	MaxLocationPath = 4 << 10
	// MaxPlanEntries is how many entries a plan item keeps, the first, and
	// MaxPlanEntryBytes how much of each entry's content.
	MaxPlanEntries    = 100
	MaxPlanEntryBytes = 2 << 10
	// MaxThoughtBytes is how much of a stretch of thinking its item keeps,
	// the start.
	MaxThoughtBytes = 64 << 10
	// MaxPermissionBytes is how much of what a permission asks its item and
	// the session's pending_permission keep, the start, marked with «…».
	MaxPermissionBytes = 8 << 10
)

// ThreadLocations are a call's locations as the chat shows them, within
// MaxToolLocations: a path longer than MaxLocationPath is left out, place
// gives each one's shown path (provider.RelPath against the session's
// folder; "" leaves it out), and a line below 1 is dropped. Never nil.
func ThreadLocations(in []koewire.ToolLocation, place func(string) string) []koewire.ToolLocation {
	out := make([]koewire.ToolLocation, 0, min(len(in), MaxToolLocations))
	for _, loc := range in {
		if len(out) == MaxToolLocations {
			break
		}
		if len(loc.Path) > MaxLocationPath {
			continue
		}
		if loc.Path = place(loc.Path); loc.Path == "" {
			continue
		}
		if loc.Line != nil && *loc.Line < 1 {
			loc.Line = nil
		}
		out = append(out, loc)
	}
	return out
}

// ThreadPlan is a plan's entries within MaxPlanEntries and
// MaxPlanEntryBytes; never nil.
func ThreadPlan(in []koewire.ChatPlanEntry) []koewire.ChatPlanEntry {
	out := make([]koewire.ChatPlanEntry, 0, min(len(in), MaxPlanEntries))
	for _, e := range in[:min(len(in), MaxPlanEntries)] {
		e.Content = CutUTF8(e.Content, MaxPlanEntryBytes)
		out = append(out, e)
	}
	return out
}

// ThreadPermission is what a permission asks, each of its texts within
// MaxPermissionBytes: an agent may put a tool's whole input in it, and
// whoever approves it must see where it was cut.
func ThreadPermission(t koewire.Text) koewire.Text {
	t.Text = ClipUTF8(t.Text, MaxPermissionBytes)
	args := make(map[string]any, len(t.Args))
	for k, v := range t.Args {
		if s, ok := v.(string); ok {
			v = ClipUTF8(s, MaxPermissionBytes)
		}
		args[k] = v
	}
	if t.Args != nil {
		t.Args = args
	}
	return t
}

// ClipUTF8 is s within n bytes and the «…» that marks a cut (CutUTF8).
func ClipUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return CutUTF8(s, n) + "…"
}

// CutUTF8 is s within n bytes, cut at the start of a character.
func CutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
