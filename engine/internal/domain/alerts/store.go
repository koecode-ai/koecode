// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package alerts

import (
	"encoding/json"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/wire/koewire"
)

// FileName is the store's file in the engine's state folder.
const FileName = "alerts.json"

// switchState is one switch as the user last set it, with when.
type switchState struct {
	On bool `json:"on"`
	// At is when it was set, Unix milliseconds.
	At int64 `json:"at"`
}

// fileState is alerts.json: the switches (absent: the default, never
// changed) and Koe's messages in force.
type fileState struct {
	NeedsYou     *switchState `json:"needs_you,omitempty"`
	PlanFinished *switchState `json:"plan_finished,omitempty"`
	KoeMessage   *switchState `json:"koe_message,omitempty"`
	TurnEnded    *switchState `json:"turn_ended,omitempty"`
	KoeMessages  []KoeMessage `json:"koe_messages,omitempty"`
}

// Read the former group only on import. The next save writes individual
// values with their original timestamps, preserving any later edits.
func (st *fileState) UnmarshalJSON(data []byte) error {
	type state fileState
	var saved struct {
		state
		Legacy *switchState `json:"informs_you"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return err
	}
	*st = fileState(saved.state)
	for _, field := range []**switchState{&st.PlanFinished, &st.KoeMessage, &st.TurnEnded} {
		if *field == nil {
			*field = saved.Legacy
		}
	}
	return nil
}

// Store keeps the user's switches and Koe's messages in force in
// alerts.json. It is safe for concurrent use.
type Store struct {
	file *jsonfile.File[fileState]
}

// OpenStore loads the store at path (FileName in the state folder). A
// missing file is the defaults; an unreadable one is moved aside
// (recovered is its new path) and the store starts with the defaults.
func OpenStore(path string) (s *Store, recovered string, err error) {
	f, recovered, err := jsonfile.Open[fileState](path, jsonfile.Options[fileState]{})
	if err != nil {
		return nil, "", err
	}
	return &Store{file: f}, recovered, nil
}

func ptr[T any](v T) *T { return &v }

// Settings are the switches in force.
func (s *Store) Settings() koewire.AlertSettings {
	var out koewire.AlertSettings
	s.file.View(func(st *fileState) { out = settingsOf(st) })
	return out
}

func effective(v *switchState, initial bool) (*bool, *int64) {
	if v == nil {
		return &initial, nil
	}
	return ptr(v.On), ptr(v.At)
}

func settingsOf(st *fileState) koewire.AlertSettings {
	out := koewire.AlertSettings{NeedsYou: true}
	out.PlanFinished, out.PlanFinishedAt = effective(st.PlanFinished, true)
	out.KoeMessage, out.KoeMessageAt = effective(st.KoeMessage, true)
	out.TurnEnded, out.TurnEndedAt = effective(st.TurnEnded, false)
	if v := st.NeedsYou; v != nil {
		out.NeedsYou, out.NeedsYouAt = v.On, ptr(v.At)
	}
	return out
}

// UpdateSettings applies a change of the switches made at p.At (now when
// absent). A switch whose change is older than the one kept is left as it
// is, so that a client of several engines can bring each the latest change
// (the latest wins). changed reports whether anything kept changed: a
// value or the time of its change.
func (s *Store) UpdateSettings(p koewire.AlertUpdateSettingsParams, now time.Time) (settings koewire.AlertSettings, changed bool, err error) {
	at := now.UnixMilli()
	if p.At != nil {
		at = *p.At
	}
	set := func(cur **switchState, v *bool) bool {
		if v == nil || *cur != nil && at < (*cur).At {
			return false
		}
		if *cur != nil && (*cur).On == *v && (*cur).At == at {
			return false
		}
		*cur = &switchState{On: *v, At: at}
		return true
	}
	err = s.file.Update(func(st *fileState) error {
		changed = set(&st.NeedsYou, p.NeedsYou)
		changed = set(&st.PlanFinished, p.PlanFinished) || changed
		changed = set(&st.KoeMessage, p.KoeMessage) || changed
		changed = set(&st.TurnEnded, p.TurnEnded) || changed
		settings = settingsOf(st)
		if !changed {
			return jsonfile.ErrUnchanged
		}
		return nil
	})
	if err != nil {
		return s.Settings(), false, err
	}
	return settings, changed, nil
}

// KoeMessages are Koe's messages in force, oldest first.
func (s *Store) KoeMessages() []KoeMessage {
	return s.file.Snapshot().KoeMessages
}

// AddKoeMessage keeps a message Koe sends the user (inform_user), with a
// new id and the time it was sent.
func (s *Store) AddKoeMessage(text string, now time.Time) (KoeMessage, error) {
	m := KoeMessage{ID: ids.UUID(), Text: strings.TrimSpace(text), At: now}
	err := s.file.Update(func(st *fileState) error {
		st.KoeMessages = append(st.KoeMessages, m)
		return nil
	})
	if err != nil {
		return KoeMessage{}, err
	}
	return m, nil
}

// ClearKoeMessages drops Koe's messages, once the user writes to Koe; it
// reports whether there was any.
func (s *Store) ClearKoeMessages() (bool, error) {
	return s.ClearKoeMessagesBefore(time.Time{})
}

// ClearKoeMessagesBefore drops Koe's messages sent before t (all of them
// when t is zero): the user wrote to Koe at t, and what Koe tells them
// within that turn is still news. It reports whether it dropped any.
func (s *Store) ClearKoeMessagesBefore(t time.Time) (bool, error) {
	cleared := false
	err := s.file.Update(func(st *fileState) error {
		var kept []KoeMessage
		for _, m := range st.KoeMessages {
			if !t.IsZero() && !m.At.Before(t) {
				kept = append(kept, m)
			}
		}
		if len(kept) == len(st.KoeMessages) {
			return jsonfile.ErrUnchanged
		}
		st.KoeMessages, cleared = kept, true
		return nil
	})
	if err != nil {
		return false, err
	}
	return cleared, nil
}
