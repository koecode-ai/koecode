// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// handed is evs as "id=text" pairs.
func handed(evs []provider.Event) []string {
	var out []string
	for _, ev := range evs {
		if ev.Kind != provider.EvResponse {
			out = append(out, "not a response")
			continue
		}
		out = append(out, ev.ID+"="+ev.Text)
	}
	return out
}

func TestRepliesHandAReplyOnceWhole(t *testing.T) {
	r := NewReplies(8)
	for _, d := range []string{"First ", "sentence. ", "Second ", "sentence. ", "Third sentence."} {
		r.Append("a", d)
	}
	got := handed(r.Complete("a", ""))
	if want := []string{"a=First sentence. Second sentence. Third sentence."}; !slices.Equal(got, want) {
		t.Fatalf("handed %q, want %q", got, want)
	}
	// Late events of a reply handed are ignored.
	r.Append("a", " more")
	if evs := r.Complete("a", "Other text."); evs != nil {
		t.Fatalf("a reply handed twice: %v", handed(evs))
	}
	if evs := r.CloseAll(); evs != nil {
		t.Fatalf("a reply handed twice at the end: %v", handed(evs))
	}
}

func TestRepliesFinalTextWins(t *testing.T) {
	r := NewReplies(8)
	r.Append("a", "draft")
	r.Set("a", "snapshot")
	got := handed(r.Complete("a", "Final."))
	if want := []string{"a=Final."}; !slices.Equal(got, want) {
		t.Fatalf("handed %q, want %q", got, want)
	}
}

// TestRepliesHandEachCompleteOneAtOnce: a complete reply is handed when it
// completes, also while an earlier one is still open (nothing holds
// replies back: a reply streamed while a permission is open reaches the
// session as it comes).
func TestRepliesHandEachCompleteOneAtOnce(t *testing.T) {
	r := NewReplies(8)
	r.Append("a", "One")
	r.Append("b", "Two.")
	if got, want := handed(r.Complete("b", "")), []string{"b=Two."}; !slices.Equal(got, want) {
		t.Fatalf("handed %q, want %q", got, want)
	}
	if !r.IsOpen("a") || r.IsOpen("b") {
		t.Fatal("Complete changed the other open replies")
	}
	if got, want := handed(r.Complete("a", "One.")), []string{"a=One."}; !slices.Equal(got, want) {
		t.Fatalf("handed %q, want %q", got, want)
	}
}

func TestRepliesCloseAllInOrder(t *testing.T) {
	r := NewReplies(8)
	r.Append("a", "Cut ")
	r.Append("a", "short")
	r.Append("b", "   ")
	r.Append("c", "Also cut")
	got := handed(r.CloseAll())
	if want := []string{"a=Cut short", "c=Also cut"}; !slices.Equal(got, want) {
		t.Fatalf("closed %q, want %q", got, want)
	}
	// The reply whose text was only spaces is over too.
	if evs := r.Complete("b", ""); evs != nil {
		t.Fatalf("a reply closed came back: %v", handed(evs))
	}
	if evs := r.CloseAll(); evs != nil {
		t.Fatalf("CloseAll handed again: %v", handed(evs))
	}
}

func TestRepliesEmptyAndUnknownIDs(t *testing.T) {
	r := NewReplies(8)
	if evs := r.Complete("", "text"); evs != nil {
		t.Fatal("a reply without id was handed")
	}
	if evs := r.Complete("a", ""); evs != nil {
		t.Fatal("an empty reply was handed")
	}
	// A reply never streamed is handed whole when it completes.
	if got, want := handed(r.Complete("x", "Whole.")), []string{"x=Whole."}; !slices.Equal(got, want) {
		t.Fatalf("handed %q, want %q", got, want)
	}
}

func TestRepliesRememberTheLastIDs(t *testing.T) {
	r := NewReplies(2)
	for _, id := range []string{"a", "b", "c"} {
		r.Complete(id, "Text.")
	}
	if r.sent.Len() != 2 || r.Handed("a") || !r.Handed("c") {
		t.Fatalf("remembered %v", r.sent.Keys())
	}
}

func TestRepliesBegin(t *testing.T) {
	r := NewReplies(8)
	if evs := r.Begin("a"); evs != nil {
		t.Fatalf("the first reply closed something: %v", handed(evs))
	}
	r.Append("a", "First.")
	if evs := r.Begin("a"); evs != nil {
		t.Fatalf("the reply open closed itself: %v", handed(evs))
	}
	// The agent went on to b: a is over.
	if got, want := handed(r.Begin("b")), []string{"a=First."}; !slices.Equal(got, want) {
		t.Fatalf("began b: %q, want %q", got, want)
	}
	// A late event of a, handed, closes nothing.
	r.Append("b", "Second.")
	if evs := r.Begin("a"); evs != nil || !r.IsOpen("b") {
		t.Fatalf("a late id closed the open reply: %v", handed(evs))
	}
}
