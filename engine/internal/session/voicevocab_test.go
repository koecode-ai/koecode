// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"reflect"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// SetVoiceVocabulary publishes a session.patch with only the vocabulary,
// and only when it changes; the registry does not keep it.
func TestSetVoiceVocabulary(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	rec, err := m.Create(context.Background(), session.CreateRequest{Name: "Motor", Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	if s, _ := m.Session(id); s.VoiceVocabulary != nil {
		t.Fatalf("a new session has a vocabulary: %+v", s.VoiceVocabulary)
	}
	next := patches(t, m, id)
	before, _ := m.Session(id)

	v := koewire.VoiceVocabulary{Terms: []string{"KoeCode", "Koe", "Motor"}, Boosted: []string{"KoeCode"}}
	if !m.SetVoiceVocabulary(id, v) {
		t.Fatal("the first vocabulary published nothing")
	}
	got := next()
	if len(got) != 1 || got[0].Rev != before.Rev+1 || len(got[0].Unset) != 0 ||
		!reflect.DeepEqual(got[0].Changes, koewire.SessionChanges{VoiceVocabulary: &v}) {
		t.Fatalf("patches %+v, want one with only the vocabulary", got)
	}

	// The same again, in other slices: nothing.
	same := koewire.VoiceVocabulary{Terms: append([]string{}, v.Terms...), Boosted: append([]string{}, v.Boosted...)}
	if m.SetVoiceVocabulary(id, same) {
		t.Fatal("the same vocabulary published")
	}
	if got := next(); len(got) != 0 {
		t.Fatalf("patches for the same vocabulary: %+v", got)
	}

	// A change of the boosted alone is a change.
	w := koewire.VoiceVocabulary{Terms: v.Terms, Boosted: []string{}}
	if !m.SetVoiceVocabulary(id, w) {
		t.Fatal("a new boosted list published nothing")
	}
	if got := next(); len(got) != 1 || got[0].Changes.VoiceVocabulary == nil || got[0].Changes.VoiceVocabulary.Boosted == nil ||
		len(got[0].Changes.VoiceVocabulary.Boosted) != 0 {
		t.Fatalf("patches %+v, want one with an empty boosted list", got)
	}

	// The caller's slices are not the table's.
	w.Terms[0] = "changed"
	if s, _ := m.Session(id); s.VoiceVocabulary.Terms[0] != "KoeCode" {
		t.Fatalf("the table shares the caller's slice: %v", s.VoiceVocabulary.Terms)
	}
	if r, _ := m.Store().Session(id); r.Session.VoiceVocabulary != nil {
		t.Fatalf("the registry keeps the vocabulary: %+v", r.Session.VoiceVocabulary)
	}
}

// A Session that replaces another (a reopening) keeps the vocabulary it
// had, so it does not go missing for a moment.
func TestReplacedSessionKeepsVoiceVocabulary(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	rec, err := m.Create(context.Background(), session.CreateRequest{Name: "Motor", Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	v := koewire.VoiceVocabulary{Terms: []string{"Koe", "KoeCode", "Motor"}, Boosted: []string{"KoeCode"}}
	m.SetVoiceVocabulary(id, v)

	sub := m.Subscribe(session.SubscribeOptions{SessionID: id})
	t.Cleanup(sub.Close)
	replacing, _ := m.Session(id)
	replacing.VoiceVocabulary = nil // as recordSession builds it
	m.ReplaceSession(replacing)

	ev, err := sub.Next(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	up, ok := ev.Frame.(*koewire.SessionUpsert)
	if !ok || up.Session.VoiceVocabulary == nil || !reflect.DeepEqual(*up.Session.VoiceVocabulary, v) {
		t.Fatalf("event %#v, want a session.upsert with the vocabulary it had", ev.Frame)
	}
	if s, _ := m.Session(id); s.VoiceVocabulary == nil || !reflect.DeepEqual(*s.VoiceVocabulary, v) {
		t.Fatalf("the table lost the vocabulary: %+v", s.VoiceVocabulary)
	}
}
