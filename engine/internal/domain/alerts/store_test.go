// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package alerts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

func openStore(t *testing.T, path string) *Store {
	t.Helper()
	s, recovered, err := OpenStore(path)
	if err != nil || recovered != "" {
		t.Fatalf("OpenStore: %v (recovered %q)", err, recovered)
	}
	return s
}

func boolp(v bool) *bool { return &v }

func TestSettingsDefaultsAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := openStore(t, path)
	got := s.Settings()
	if !got.NeedsYou || *got.TurnEnded || got.NeedsYouAt != nil || got.TurnEndedAt != nil {
		t.Fatalf("defaults = %+v, want waiting alerts on and session replies off, never changed", got)
	}

	now := time.UnixMilli(10_000)
	got, changed, err := s.UpdateSettings(koewire.AlertUpdateSettingsParams{TurnEnded: boolp(true)}, now)
	if err != nil || !changed {
		t.Fatalf("UpdateSettings: %v, changed %v", err, changed)
	}
	if !got.NeedsYou || !*got.TurnEnded || got.TurnEndedAt == nil || *got.TurnEndedAt != 10_000 || got.NeedsYouAt != nil {
		t.Fatalf("after the change = %+v", got)
	}

	// It survives a restart.
	if again := openStore(t, path).Settings(); !*again.TurnEnded || again.TurnEndedAt == nil || *again.TurnEndedAt != 10_000 {
		t.Fatalf("after reopening = %+v", again)
	}
}

func TestSettingsOlderChangeIgnored(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), FileName))
	at := func(v int64) *int64 { return &v }
	if _, _, err := s.UpdateSettings(koewire.AlertUpdateSettingsParams{NeedsYou: boolp(false), At: at(5000)}, time.UnixMilli(1)); err != nil {
		t.Fatal(err)
	}

	// An older change of the same switch is ignored; another switch's
	// change in the same call applies on its own.
	got, changed, err := s.UpdateSettings(koewire.AlertUpdateSettingsParams{NeedsYou: boolp(true), TurnEnded: boolp(true), At: at(4000)}, time.UnixMilli(1))
	if err != nil || !changed {
		t.Fatalf("UpdateSettings: %v, changed %v", err, changed)
	}
	if got.NeedsYou || *got.NeedsYouAt != 5000 || !*got.TurnEnded || *got.TurnEndedAt != 4000 {
		t.Fatalf("settings = %+v, want the older waiting alerts ignored", got)
	}

	// Only older changes: nothing changes.
	got, changed, err = s.UpdateSettings(koewire.AlertUpdateSettingsParams{NeedsYou: boolp(true), At: at(4999)}, time.UnixMilli(1))
	if err != nil || changed || got.NeedsYou {
		t.Fatalf("UpdateSettings = %+v, changed %v, %v", got, changed, err)
	}

	// The same value again at the same time: nothing changes.
	if _, changed, _ = s.UpdateSettings(koewire.AlertUpdateSettingsParams{NeedsYou: boolp(false), At: at(5000)}, time.UnixMilli(1)); changed {
		t.Fatal("repeating the kept change changed it")
	}

	// A newer one wins.
	if got, changed, _ = s.UpdateSettings(koewire.AlertUpdateSettingsParams{NeedsYou: boolp(true), At: at(6000)}, time.UnixMilli(1)); !changed || !got.NeedsYou {
		t.Fatalf("newer change = %+v, changed %v", got, changed)
	}
}

func TestKoeMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := openStore(t, path)
	m, err := s.AddKoeMessage("  The release is out.  ", time.UnixMilli(7000))
	if err != nil {
		t.Fatal(err)
	}
	if m.ID == "" || m.Text != "The release is out." || !m.At.Equal(time.UnixMilli(7000)) {
		t.Fatalf("message = %+v", m)
	}

	// It survives a restart with its id, so its alert keeps its own.
	again := openStore(t, path)
	got := again.KoeMessages()
	if len(got) != 1 || got[0].ID != m.ID {
		t.Fatalf("after reopening = %+v", got)
	}
	before := Events(Inputs{KoeMessages: []KoeMessage{m}})[0].ID
	if after := Events(Inputs{KoeMessages: got})[0].ID; after != before {
		t.Fatalf("id after a restart = %s, want %s", after, before)
	}

	if cleared, err := again.ClearKoeMessages(); err != nil || !cleared {
		t.Fatalf("ClearKoeMessages = %v, %v", cleared, err)
	}
	if cleared, err := again.ClearKoeMessages(); err != nil || cleared {
		t.Fatalf("ClearKoeMessages again = %v, %v", cleared, err)
	}
	if left := openStore(t, path).KoeMessages(); len(left) != 0 {
		t.Fatalf("after clearing = %+v", left)
	}
	// Clearing the messages leaves the switches as they were.
	if st := again.Settings(); !st.NeedsYou || *st.TurnEnded {
		t.Fatalf("settings = %+v", st)
	}
}

func TestIndependentAlertSwitches(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := openStore(t, path)
	check := func(s *Store, plan, koe, turn bool) {
		t.Helper()
		for reason, want := range map[koewire.AlertReason]bool{koewire.AlertReasonPlanFinished: plan, koewire.AlertReasonKoeMessage: koe, koewire.AlertReasonTurnEnded: turn} {
			if Sounds(koewire.Alert{Family: koewire.AlertFamilyInformsYou, Reason: reason}, s.Settings()) != want {
				t.Fatalf("%s wanted %v", reason, want)
			}
		}
	}
	check(s, true, true, false)
	if err := os.WriteFile(path, []byte(`{"needs_you":{"on":false,"at":3},"informs_you":{"on":false,"at":5}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s = openStore(t, path)
	check(s, false, false, false)
	if st := s.Settings(); st.NeedsYou || *st.KoeMessageAt != 5 || *st.PlanFinishedAt != 5 || *st.TurnEndedAt != 5 {
		t.Fatal(st)
	}
	update := func(p koewire.AlertUpdateSettingsParams, at int64) {
		if _, _, err := s.UpdateSettings(p, time.UnixMilli(at)); err != nil {
			t.Fatal(err)
		}
	}
	update(koewire.AlertUpdateSettingsParams{PlanFinished: boolp(true)}, 4)
	check(s, false, false, false)
	update(koewire.AlertUpdateSettingsParams{KoeMessage: boolp(true)}, 7)
	check(s, false, true, false)
	update(koewire.AlertUpdateSettingsParams{TurnEnded: boolp(false)}, 9)
	update(koewire.AlertUpdateSettingsParams{PlanFinished: boolp(true)}, 8)
	check(openStore(t, path), true, true, false)
	update(koewire.AlertUpdateSettingsParams{TurnEnded: boolp(true)}, 10)
	check(s, true, true, true)
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "informs_you") {
		t.Fatalf("migrated store: %s (%v)", data, err)
	}
}
