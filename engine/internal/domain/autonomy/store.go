// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"koecode.ai/engine/internal/jsonfile"
)

// DirName is the area's folder in the engine's data directory.
const DirName = "autonomy"

// The files of the store.
const (
	// SettingsFile and FollowedFile are earlier engines' wake settings and
	// followed sessions, deleted when the store opens.
	SettingsFile = "settings.json"
	FollowedFile = "followed.json"
	// DecisionsFile is the decision inbox; it is the engine's own and is
	// never imported (the app's items are tied to its sessions and plans).
	DecisionsFile = "decisions.json"
	// PolicyFile holds «Pause Koe» and Koe's agent, in the file the
	// previous engines kept their delegation policy and Koe's modes in.
	PolicyFile = "delegation.json"
)

const fileVersion = 1

type decisionsFormat struct {
	Version int        `json:"version"`
	Items   []Decision `json:"items"`
}

// UnmarshalJSON reads decisions.json without the plans' own items that
// earlier engines kept in it (isRetiredPlanItem): plans no longer put
// items in the book, so they are neither listed, alerted nor told to Koe.
// They go from the file the next time it is written; they never make it
// unreadable.
func (f *decisionsFormat) UnmarshalJSON(data []byte) error {
	var raw struct {
		Version int               `json:"version"`
		Items   []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	f.Version, f.Items = raw.Version, nil
	if raw.Items != nil {
		f.Items = make([]Decision, 0, len(raw.Items))
	}
	for _, it := range raw.Items {
		if isRetiredPlanItem(it) {
			continue
		}
		var d Decision
		if err := json.Unmarshal(it, &d); err != nil {
			return err
		}
		f.Items = append(f.Items, d)
	}
	return nil
}

// isRetiredPlanItem reports whether raw is an item a plan's event opened
// in an earlier engine: it has `plan_event`, or a `plan_id` of its own (only
// those items had one; an escalation's plan is in its cause).
func isRetiredPlanItem(raw json.RawMessage) bool {
	var probe struct {
		PlanID string `json:"plan_id"`
		Event  string `json:"plan_event"`
	}
	return json.Unmarshal(raw, &probe) == nil && (probe.PlanID != "" || probe.Event != "")
}

// policyFormat is delegation.json: «Pause Koe» and Koe's agent. Its
// decoder is tolerant (UnmarshalJSON): a file of any earlier format keeps
// its pause and Koe's agent, and the rest of it is ignored.
type policyFormat struct {
	Version int  `json:"version"`
	Paused  bool `json:"paused,omitempty"`
	// KoeAgent is the catalogue id of the agent Koe runs on (claude_code,
	// codex, an ACP agent's id); "" until a Koe was created or migrated.
	KoeAgent string `json:"koe_agent,omitempty"`
}

// policyKeys are the keys of delegation.json in its current format; a
// file with any other is rewritten when the store opens.
var policyKeys = []string{"version", "paused", "koe_agent"}

// UnmarshalJSON reads delegation.json of any format: `paused` at the top
// or, as Koe's modes and the previous engine wrote it, in the `policy`
// object, and `koe_agent`. Anything else (`mode`, `manager_until`,
// `rules`…) and a value of the wrong type are ignored; only a file that is
// not a JSON object is unreadable.
func (f *policyFormat) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	var out policyFormat
	field := func(m map[string]json.RawMessage, key string, v any) bool {
		r, ok := m[key]
		return ok && json.Unmarshal(r, v) == nil
	}
	field(raw, "version", &out.Version)
	field(raw, "koe_agent", &out.KoeAgent)
	if !field(raw, "paused", &out.Paused) {
		var policy map[string]json.RawMessage
		if field(raw, "policy", &policy) {
			field(policy, "paused", &out.Paused)
		}
	}
	*f = out
	return nil
}

// StoreConfig configures OpenStore.
type StoreConfig struct {
	// Dir is the store's folder, <data>/autonomy.
	Dir string
	Now func() time.Time
	Log *slog.Logger
}

// Store keeps the decision inbox, «Pause Koe» and Koe's agent in
// <data>/autonomy/decisions.json and delegation.json: written atomically,
// an unreadable file moved aside (.corrupt-<date>.json) and the store
// starting from the defaults. A delegation.json of an earlier format is
// rewritten in the current one when the store opens (rewritePolicy), and
// the wake settings and followed sessions of earlier engines
// (settings.json, followed.json) are deleted then. It is safe for
// concurrent use.
type Store struct {
	cfg       StoreConfig
	decisions *jsonfile.File[decisionsFormat]
	policy    *jsonfile.File[policyFormat]
}

// OpenStore opens (or creates) the store in cfg.Dir.
func OpenStore(cfg StoreConfig) (*Store, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	s := &Store{cfg: cfg}
	s.removeRetired()
	var recovered string
	var err error
	if s.decisions, recovered, err = jsonfile.Open(filepath.Join(cfg.Dir, DecisionsFile), jsonfile.Options[decisionsFormat]{Now: cfg.Now}); err != nil {
		return nil, fmt.Errorf("autonomy: %w", err)
	}
	if recovered != "" {
		cfg.Log.Warn("decision inbox unreadable, moved aside; starting empty", "path", recovered)
	}
	if err := s.rewriteDecisions(); err != nil {
		cfg.Log.Warn("decisions.json not rewritten without the plans' items", "err", err)
	}
	policyPath := filepath.Join(cfg.Dir, PolicyFile)
	if s.policy, recovered, err = jsonfile.Open(policyPath, jsonfile.Options[policyFormat]{Now: cfg.Now}); err != nil {
		return nil, fmt.Errorf("autonomy: %w", err)
	}
	if recovered != "" {
		cfg.Log.Warn("Koe's pause and agent unreadable, moved aside; starting unpaused", "path", recovered)
	}
	if err := s.rewritePolicy(policyPath); err != nil {
		cfg.Log.Warn("delegation.json not rewritten in the current format", "path", policyPath, "err", err)
	}
	return s, nil
}

// removeRetired deletes the files of earlier engines that nothing reads
// any more: the wake settings (settings.json) and the followed sessions
// (followed.json). Koe's footprint replaced them; no session gets one from
// them.
func (s *Store) removeRetired() {
	for _, name := range []string{SettingsFile, FollowedFile} {
		path := filepath.Join(s.cfg.Dir, name)
		switch err := os.Remove(path); {
		case err == nil:
			s.cfg.Log.Info("retired autonomy file deleted", "path", path)
		case !errors.Is(err, fs.ErrNotExist):
			s.cfg.Log.Warn("retired autonomy file not deleted", "path", path, "err", err)
		}
	}
}

// rewritePolicy writes path, delegation.json, in the current format when
// it has any key of an earlier one: the pause and Koe's agent kept, the
// rest dropped. A missing file and one already current are left as they
// are.
func (s *Store) rewritePolicy(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	stale := false
	for k := range raw {
		stale = stale || !slices.Contains(policyKeys, k)
	}
	if !stale {
		return nil
	}
	if err := s.policy.Update(func(v *policyFormat) error {
		v.Version = fileVersion
		return nil
	}); err != nil {
		return err
	}
	s.cfg.Log.Info("delegation.json rewritten without Koe's modes and the delegation policy", "path", path)
	return nil
}

// rewriteDecisions writes decisions.json again when it still has plans'
// items of an earlier engine, which the store already left out when it
// read it (decisionsFormat.UnmarshalJSON). A missing or unreadable file is
// left as it is.
func (s *Store) rewriteDecisions() error {
	path := filepath.Join(s.cfg.Dir, DecisionsFile)
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var raw struct {
		Items []json.RawMessage `json:"items"`
	}
	if json.Unmarshal(b, &raw) != nil || !slices.ContainsFunc(raw.Items, isRetiredPlanItem) {
		return nil
	}
	if err := s.decisions.Update(func(v *decisionsFormat) error {
		v.Version = fileVersion
		return nil
	}); err != nil {
		return err
	}
	s.cfg.Log.Info("decisions.json rewritten without the plans' items of an earlier engine", "path", path)
	return nil
}

// appendLog adds entries to the autonomy log next to the store.
func (s *Store) appendLog(entries []LogEntry) {
	if len(entries) == 0 {
		return
	}
	l := OpenLog(LogConfig{Dir: s.cfg.Dir, Now: s.cfg.Now, Log: s.cfg.Log})
	for _, e := range entries {
		if err := l.Append(e); err != nil {
			s.cfg.Log.Warn("autonomy log entry not written", "kind", e.Kind, "err", err)
		}
	}
}

// Decisions is a copy of the decision inbox.
func (s *Store) Decisions() DecisionBook {
	return DecisionBook{Items: s.decisions.Snapshot().Items}
}

// UpdateDecisions applies change to the inbox and saves it when change
// reports that it changed something. An error of change is returned as it
// is and nothing is saved.
func (s *Store) UpdateDecisions(change func(*DecisionBook) (bool, error)) error {
	var changeErr error
	err := s.decisions.Update(func(v *decisionsFormat) error {
		book := DecisionBook{Items: v.Items}
		changed, err := change(&book)
		if err != nil {
			changeErr = err
			return err
		}
		if !changed {
			return jsonfile.ErrUnchanged
		}
		v.Version = fileVersion
		v.Items = book.Items
		return nil
	})
	switch {
	case changeErr != nil:
		return changeErr
	case err != nil:
		return fmt.Errorf("autonomy: save decisions: %w", err)
	}
	return nil
}

// Paused reports whether «Pause Koe» is on.
func (s *Store) Paused() bool {
	var out bool
	s.policy.View(func(v *policyFormat) { out = v.Paused })
	return out
}

// SetPaused saves «Pause Koe» and reports whether it changed; the rest of
// the file is kept.
func (s *Store) SetPaused(paused bool) (bool, error) {
	changed := false
	if err := s.policy.Update(func(v *policyFormat) error {
		if v.Paused == paused {
			return jsonfile.ErrUnchanged
		}
		v.Version = fileVersion
		v.Paused = paused
		changed = true
		return nil
	}); err != nil {
		return false, fmt.Errorf("autonomy: save Koe's pause: %w", err)
	}
	return changed, nil
}

// Dir is the store's folder.
func (s *Store) Dir() string { return s.cfg.Dir }

// SaveError is a store file that could not be written, as opposed to an
// input that could not be decoded.
type SaveError struct{ Err error }

func (e *SaveError) Error() string { return e.Err.Error() }
func (e *SaveError) Unwrap() error { return e.Err }
