// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/private"
)

// Every kind of entry is appended, one JSON line each, and read
// back in order; the steps of a delegation keep their common id.
func TestLogAppendAndRead(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "autonomy")
	now := t0
	l := OpenLog(LogConfig{Dir: dir, Now: func() time.Time { return now }})
	if e, err := l.Entries(); err != nil || len(e) != 0 {
		t.Fatalf("missing file %v %v", e, err)
	}
	dec := Decision{ID: "D1", Kind: DecisionAction, Title: "Firma", Status: StatusOpen, CreatedAt: t0}
	want := []LogEntry{
		{Kind: LogWake, Events: []WakeEvent{{Kind: WakeTurnFinished, Key: "k", SessionID: feedSession, Line: "terminó", At: t0}}},
		{Kind: LogDecision, Decision: &dec},
		{Kind: LogDelegation, Delegation: &LogDelegationStep{ID: "X", SessionID: feedSession, Message: "sigue", Outcome: OutcomeQueued}},
		{Kind: LogDelegation, Delegation: &LogDelegationStep{ID: "X", Outcome: OutcomeSent}},
		{Kind: LogAction, Delegation: &LogDelegationStep{ID: "Y", Action: PlanActionIntegrate, PlanID: feedPlan, Outcome: OutcomeDone}},
		PauseEntry(time.Time{}, true),
		PauseEntry(at(time.Hour), false),
	}
	for _, e := range want {
		if err := l.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := l.Entries()
	if err != nil || len(got) != len(want) {
		t.Fatalf("entries %d %v", len(got), err)
	}
	if !got[0].At.Equal(t0) || got[0].Events[0].Line != "terminó" || got[1].Decision.Title != "Firma" ||
		got[2].Delegation.ID != got[3].Delegation.ID || got[3].Delegation.Outcome != OutcomeSent ||
		got[4].Delegation.PlanID != feedPlan || got[5].Detail != PauseDetailPaused || got[6].Detail != PauseDetailResumed || !got[6].At.Equal(at(time.Hour)) {
		t.Fatalf("entries %+v", got)
	}
	b, _ := os.ReadFile(l.Path())
	if lines := strings.Split(strings.TrimSpace(string(b)), "\n"); len(lines) != len(want) || !strings.Contains(lines[2], `"session_id":"`+feedSession) {
		t.Fatalf("file %s", b)
	}
	// A broken line is skipped; the rest still read.
	f, _ := os.OpenFile(l.Path(), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("{nope\n")
	f.Close()
	l.Append(PauseEntry(time.Time{}, true))
	if got, _ := l.Entries(); len(got) != len(want)+1 {
		t.Fatalf("after a broken line %d", len(got))
	}
	private.Check(t, dir)
}

// Past the size limit the file is renamed with its date and a new one
// started; renamed files older than 90 days are deleted then.
func TestLogRotation(t *testing.T) {
	dir := t.TempDir()
	now := t0
	l := OpenLog(LogConfig{Dir: dir, Now: func() time.Time { return now }, RotateBytes: 150})
	old := filepath.Join(dir, "autonomy-log-1.jsonl")
	recent := filepath.Join(dir, "autonomy-log-2.jsonl")
	other := filepath.Join(dir, "decisions.json")
	for _, p := range []string{old, recent, other} {
		os.WriteFile(p, []byte("{}\n"), 0o600)
	}
	os.Chtimes(old, t0.Add(-91*24*time.Hour), t0.Add(-91*24*time.Hour))
	os.Chtimes(recent, t0.Add(-89*24*time.Hour), t0.Add(-89*24*time.Hour))
	os.Chtimes(other, t0.Add(-200*24*time.Hour), t0.Add(-200*24*time.Hour))
	for range 3 {
		if err := l.Append(PauseEntry(time.Time{}, true)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("deleted before any rotation")
	}
	// The file is past 150 bytes now: the next append rotates it.
	l.Append(PauseEntry(time.Time{}, false))
	if _, err := os.Stat(filepath.Join(dir, "autonomy-log-"+strconv.FormatInt(t0.Unix(), 10)+".jsonl")); err != nil {
		t.Fatalf("not rotated: %v", err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("a rotated file older than 90 days stayed")
	}
	for _, p := range []string{recent, other} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s deleted", p)
		}
	}
	got, _ := l.Entries()
	if len(got) != 1 || got[0].Detail != PauseDetailResumed {
		t.Fatalf("current file %+v", got)
	}
	// A second rotation in the same second does not overwrite the first.
	for range 4 {
		l.Append(PauseEntry(time.Time{}, true))
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "autonomy-log-"+strconv.FormatInt(t0.Unix(), 10)+"*.jsonl"))
	if len(matches) != 2 {
		t.Fatalf("rotated %v", matches)
	}
	if names := rotatedNames(t, dir); !slices.Contains(names, "autonomy-log.jsonl") {
		t.Fatalf("no current file: %v", names)
	}
}

func rotatedNames(t *testing.T, dir string) []string {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, de := range des {
		out = append(out, de.Name())
	}
	return out
}

// The log's files together stay under MaxTotalBytes whatever is appended:
// the oldest rotated files go first.
func TestLogTotalCap(t *testing.T) {
	dir := t.TempDir()
	now := t0
	l := OpenLog(LogConfig{Dir: dir, Now: func() time.Time { return now }, RotateBytes: 1000, MaxTotalBytes: 4000})
	for i := range 400 {
		now = t0.Add(time.Duration(i) * time.Second)
		if err := l.Append(LogEntry{Kind: LogDelegation, Delegation: &LogDelegationStep{ID: strconv.Itoa(i), Outcome: OutcomeImitation}}); err != nil {
			t.Fatal(err)
		}
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	rotated := 0
	for _, de := range des {
		fi, _ := de.Info()
		total += fi.Size()
		if de.Name() != LogFile {
			rotated++
		}
	}
	if total > 4000+200 || rotated == 0 {
		t.Fatalf("%d bytes in %d files (%d rotated)", total, len(des), rotated)
	}
	if got, _ := l.Entries(); len(got) == 0 || got[len(got)-1].Delegation.ID != "399" {
		t.Fatalf("the newest entry is not in the current file: %+v", got)
	}
}

// The entries of earlier engines for a plan's event sent up to Koe
// («plan_escalation») still read, and the feed leaves them out; a wake of
// theirs for a plan's event («planTask») still reads as a wake.
func TestLogSkipsRetiredPlanEscalations(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "autonomy")
	l := OpenLog(LogConfig{Dir: dir, Now: func() time.Time { return t0 }})
	if err := l.Append(PauseEntry(t0, true)); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(l.Path(), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"at":"2026-11-20T10:00:00Z","kind":"plan_escalation","plan_escalation":{"plan_id":"p1","plan":"3 · Login","owner":"s1","why":"closed","line":"BLOCKED","woke":true}}` + "\n")
	f.WriteString(`{"at":"2026-11-20T10:01:00Z","kind":"wake","events":[{"kind":"planTask","group":"Web","key":"plan:p1:x","line":"Plan 3 «Login»: BLOCKED","at":"2026-11-20T10:01:00Z"}]}` + "\n")
	f.Close()
	entries, err := l.Entries()
	if err != nil || len(entries) != 3 {
		t.Fatalf("entries %+v %v", entries, err)
	}
	items := LogItems(entries, LogLookup{})
	var kinds []LogKind
	for _, it := range items {
		kinds = append(kinds, it.Kind)
	}
	if !slices.Equal(kinds, []LogKind{LogWake, LogPause}) {
		t.Fatalf("feed kinds %v, want the wake and the pause", kinds)
	}
}
