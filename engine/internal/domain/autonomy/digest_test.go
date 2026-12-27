// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"strings"
	"testing"
	"time"
)

// The digest groups by project in the order they first appear, loose sessions
// last with no heading, and ends with the footer.
func TestRenderDigest(t *testing.T) {
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip(err)
	}
	events := []WakeEvent{
		{Group: "Web", Line: "web finished its turn", At: at(2 * time.Second)},
		{Group: "", Line: "scratch finished its turn", At: at(1 * time.Second)},
		{Group: "API", Line: "process «server» exited with code 1", At: at(3 * time.Second)},
		{Group: "Web", Line: "docs has been waiting 6 min for a permission", At: at(4 * time.Second)},
	}
	got := RenderDigest(events, at(-30*time.Minute), madrid)
	want := "[KoeCode] Changes since 10:30:\n" +
		"Web\n- web finished its turn\n- docs has been waiting 6 min for a permission\n\n" +
		"API\n- process «server» exited with code 1\n\n" +
		"- scratch finished its turn\n\n" +
		DigestFooter
	if got != want {
		t.Fatalf("digest:\n%s\n--- want:\n%s", got, want)
	}
	// No previous wake: no time in the header; one group alone keeps it.
	got = RenderDigest(events[1:2], time.Time{}, time.UTC)
	if !strings.HasPrefix(got, "[KoeCode] Changes:\n- scratch finished its turn\n\n") {
		t.Fatalf("first digest: %q", got)
	}
}

func TestExcerpt(t *testing.T) {
	if got := Excerpt("  one\n\ntwo\r\nthree  ", 300); got != "one two three" {
		t.Fatalf("flattened %q", got)
	}
	long := strings.Repeat("ñ", 301)
	if got := Excerpt(long, 300); got != strings.Repeat("ñ", 300)+"…" {
		t.Fatalf("cut %d runes", len([]rune(got)))
	}
	if got := Excerpt(strings.Repeat("a", 300), 300); got != strings.Repeat("a", 300) {
		t.Fatal("cut at the limit")
	}
}

// Koe's events close by saying what to do with each one (resolve,
// escalate or let go) and that a silent turn leaves it to the user, and
// name none of the retired tools.
func TestDigestFooterSaysWhatToDo(t *testing.T) {
	for _, want := range []string{
		"resolve it (answer_question, send_message)",
		"escalate it to the user (pass_question with a note, or post_decision tied to the session)",
		"let go of it (release_session)",
		"If your turn ends without doing one of these, the user gets it.",
	} {
		if !strings.Contains(DigestFooter, want) {
			t.Errorf("the footer lacks %q", want)
		}
	}
	for _, gone := range []string{"show_notification", "follow", "Manager", "Assistant"} {
		if strings.Contains(DigestFooter, gone) {
			t.Errorf("the footer still names %q", gone)
		}
	}
}
