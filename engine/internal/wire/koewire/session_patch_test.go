// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"reflect"
	"strings"
	"testing"
)

// A patch sets and unsets the classifier's fields as any other: a client
// that read a session once follows its state.
func TestPatchedState(t *testing.T) {
	starting, waiting := SessionStateStarting, SessionStateWaitingForUser
	since, queued := int64(1700000000000), int64(2)
	s := &Session{ID: "a", State: &starting}
	s = Patched(s, &SessionPatch{SessionID: "a", Rev: 2, Changes: SessionChanges{State: &waiting,
		WaitingFor: &SessionWait{Kind: SessionWaitKindQuestion, Signal: WaitSignalHook}, WaitingSince: &since, QueuedMessages: &queued}})
	if *s.State != waiting || s.WaitingFor == nil || s.WaitingFor.Kind != SessionWaitKindQuestion || *s.WaitingSince != since || *s.QueuedMessages != queued {
		t.Fatalf("set: %+v", s)
	}
	idle := SessionStateIdle
	s = Patched(s, &SessionPatch{SessionID: "a", Rev: 3, Changes: SessionChanges{State: &idle}, Unset: []string{"waiting_for", "waiting_since", "queued_messages"}})
	if *s.State != idle || s.WaitingFor != nil || s.WaitingSince != nil || s.QueuedMessages != nil {
		t.Fatalf("unset: %+v", s)
	}
}

// Every field of the generated SessionChanges reaches the session, and
// every optional one of Session leaves it when it is unset: one the schema
// adds and Patched does not know fails here.
func TestPatchedKnowsEveryField(t *testing.T) {
	var p SessionPatch
	changes := reflect.ValueOf(&p.Changes).Elem()
	for i := range changes.NumField() {
		fill(changes.Field(i))
	}
	set := reflect.ValueOf(Patched(&Session{}, &p)).Elem()
	var unset SessionPatch
	for i := range changes.NumField() {
		f := changes.Type().Field(i)
		got, want := set.FieldByName(f.Name), changes.Field(i)
		if !got.IsValid() {
			t.Errorf("Session has no %s", f.Name)
			continue
		}
		if got.Kind() != reflect.Pointer && want.Kind() == reflect.Pointer {
			want = want.Elem()
		}
		if !reflect.DeepEqual(got.Interface(), want.Interface()) {
			t.Errorf("%s set: %v, want %v", f.Name, got, want)
		}
		sf, _ := set.Type().FieldByName(f.Name)
		if name, opts, _ := strings.Cut(sf.Tag.Get("json"), ","); opts == "omitempty" {
			unset.Unset = append(unset.Unset, name)
		}
	}
	cleared := reflect.ValueOf(Patched(set.Addr().Interface().(*Session), &unset)).Elem()
	for i := range cleared.NumField() {
		if f := cleared.Type().Field(i); strings.HasSuffix(f.Tag.Get("json"), ",omitempty") && !cleared.Field(i).IsZero() {
			t.Errorf("%s unset: %v", f.Name, cleared.Field(i))
		}
	}
}

// fill gives v, and what it holds, a value that is not zero.
func fill(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem())
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0))
	case reflect.Struct:
		for i := range v.NumField() {
			fill(v.Field(i))
		}
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int64:
		v.SetInt(7)
	case reflect.Float64:
		v.SetFloat(7)
	}
}
