// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
)

// DigestFooter closes every entry of events for Koe, in English like the
// rest of the prompt.
const DigestFooter = "This is from KoeCode, not the user: sessions you supervise (with your footprint) or your plans " +
	"need attention. For each session, resolve it (answer_question, send_message), escalate it to the user " +
	"(pass_question with a note, or post_decision tied to the session), or let go of it (release_session). " +
	"If your turn ends without doing one of these, the user gets it."

// ExcerptLimit is how much of a reply a digest line quotes.
const ExcerptLimit = 300

// RenderDigest is the [KoeCode] prompt of one wake: the events oldest first,
// grouped under their project's name in the order the groups first appear,
// loose sessions last under no heading, a header with the time of the
// previous wake (since zero: none) in loc, and the footer.
func RenderDigest(events []WakeEvent, since time.Time, loc *time.Location) string {
	sorted := slices.Clone(events)
	slices.SortStableFunc(sorted, func(a, b WakeEvent) int { return a.At.Compare(b.At) })
	var groups []string
	lines := map[string][]string{}
	for _, e := range sorted {
		if _, ok := lines[e.Group]; !ok {
			groups = append(groups, e.Group)
		}
		lines[e.Group] = append(lines[e.Group], "- "+e.Line)
	}
	// Loose sessions last, under no heading.
	if i := slices.Index(groups, ""); i >= 0 && len(groups) > 1 {
		groups = append(slices.Delete(groups, i, i+1), "")
	}
	blocks := make([]string, 0, len(groups))
	for _, g := range groups {
		list := strings.Join(lines[g], "\n")
		if g != "" {
			list = provenance.Label(g) + "\n" + list
		}
		blocks = append(blocks, list)
	}
	header := "Changes:"
	if !since.IsZero() {
		header = "Changes since " + DigestClock(since, loc) + ":"
	}
	// The lines quote the sessions' names and replies: none of them passes
	// for the engine's [KoeCode] header.
	return provenance.AppMessagePrefix + header + "\n" + provenance.Neutralize(strings.Join(blocks, "\n\n")) + "\n\n" + DigestFooter
}

// DigestClock is t as HH:MM in loc (the local zone when nil).
func DigestClock(t time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	return t.In(loc).Format("15:04")
}

// Excerpt is the first limit characters of a reply, on one line, with «…»
// when cut (empty lines dropped, lines joined with a space, blanks trimmed).
func Excerpt(text string, limit int) string {
	parts := strings.FieldsFunc(text, isNewline)
	return ids.ClipEllipsis(strings.Trim(strings.Join(parts, " "), " \t"), limit)
}

// isNewline is Character.isNewline: LF, VT, FF, CR, NEL, LS and PS.
func isNewline(r rune) bool {
	switch r {
	case '\n', '\v', '\f', '\r', 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}
