// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// taskRecord is a task file imported, in the tasks' import record.
type taskRecord struct {
	// ImportedAt is when, in ms since 1970.
	ImportedAt int64 `json:"imported_at"`
	// Tasks is how many tasks the file had; Added how many were new.
	Tasks int `json:"tasks"`
	Added int `json:"added"`
}

// Tasks imports the app's task lists into the engine's task store.
type Tasks struct {
	Store *tasks.Store
	// Log gets what was imported and what failed (discarded when nil).
	Log *slog.Logger
	// Now replaces the clock in tests.
	Now func() time.Time
}

func (t Tasks) log() *slog.Logger { return orDiscard(t.Log) }

func (t Tasks) now() time.Time { return nowOf(t.Now) }

func (t Tasks) ledger() (*Ledger[taskRecord], error) {
	return OpenLedger[taskRecord](filepath.Join(t.Store.Dir(), LedgerName), t.Now, t.log())
}

// Import reads one project, loose sessions for an empty project id,
// or all sessions at startup when project is nil.
func (t Tasks) Import(app *App, project *string) (int, []koewire.LegacyImportFailure, error) {
	led, err := t.ledger()
	if err != nil {
		return 0, nil, err
	}
	done := led.Entries()
	var failures []koewire.LegacyImportFailure
	total := 0
	fail := func(source string, err error) {
		t.log().Warn("app tasks not imported", "source", source, "err", err)
		failures = append(failures, koewire.LegacyImportFailure{Area: koewire.LegacyImportAreaTasks, Source: source, Error: err.Error()})
	}
	read := func(path string, sc tasks.Scope, area *string) error {
		if _, ok := done[path]; ok {
			return nil
		}
		list, err := readAppTasks(path)
		if err != nil {
			fail(path, err)
			return nil
		}
		for i := range list {
			list[i].Area = area
		}
		added, err := t.Store.AppendNew(sc, list)
		if err != nil {
			return err
		}
		record := taskRecord{ImportedAt: t.now().UnixMilli(), Tasks: len(list), Added: added}
		if err := led.Record(path, record); err != nil {
			return err
		}
		total += added
		return nil
	}
	known := map[string]bool{}
	folders := map[string]tasks.Scope{}
	for _, s := range app.Sessions {
		id := ids.Norm(s.ID)
		if !ids.IsUUID(id) {
			fail(s.ID, errors.New("invalid session id"))
			continue
		}
		known[id] = true
		pid := ""
		if s.ProjectID != nil {
			pid = ids.Norm(*s.ProjectID)
		}
		if project != nil && pid != *project {
			continue
		}
		root, err := s.Dir()
		if err != nil {
			fail(s.ID, err)
			continue
		}
		dir := filepath.Join(root, ".koecode", "tasks")
		sc := tasks.SessionScope(id)
		if pid != "" {
			sc = tasks.ProjectScope(pid)
			folders[dir] = sc
		}
		path := filepath.Join(dir, strings.ToUpper(id)+".json")
		if _, ok := done[path]; ok {
			continue
		}
		if _, err := os.Stat(root); err != nil {
			fail(root, err)
			continue
		}
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := read(path, sc, s.taskArea()); err != nil {
			return total, failures, err
		}
	}
	// Recover files left by deleted sessions only after all live ids are known.
	for _, p := range app.Projects {
		if p.RootDirectory != nil && filepath.IsAbs(*p.RootDirectory) && (project == nil || ids.Norm(p.ID) == *project) {
			folders[filepath.Join(*p.RootDirectory, ".koecode", "tasks")] = tasks.ProjectScope(p.ID)
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(folders)) {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			fail(dir, err)
			continue
		}
		for _, e := range entries {
			raw, ok := strings.CutSuffix(e.Name(), ".json")
			id := ids.Norm(raw)
			if !ok || !ids.IsUUID(id) || known[id] || e.IsDir() {
				continue
			}
			if err := read(filepath.Join(dir, e.Name()), folders[dir], nil); err != nil {
				return total, failures, err
			}
		}
	}
	return total, failures, nil
}

func (s Session) taskArea() *string {
	if s.ProjectID == nil {
		return nil
	}
	area := strings.TrimSpace(s.Name)
	if area == "" {
		return nil
	}
	return &area
}

// appTask is the app's TaskItem as its JSONEncoder writes it.
type appTask struct {
	ID          *string  `json:"id"`
	Title       *string  `json:"title"`
	Status      *int     `json:"status"`
	Priority    *int     `json:"priority"`
	CreatedAt   *float64 `json:"createdAt"`
	CompletedAt *float64 `json:"completedAt"`
	VerifiedAt  *float64 `json:"verifiedAt"`
	Notes       *string  `json:"notes"`
	Resolution  *string  `json:"resolution"`
	// IsCompleted is the format before status (TaskItem's legacy key).
	IsCompleted *bool `json:"isCompleted"`
}

// appStatuses and appPriorities are TaskStatus and TaskPriority by their
// raw value.
var (
	appStatuses   = map[int]koewire.TaskStatus{0: koewire.TaskStatusPending, 1: koewire.TaskStatusDone, 2: koewire.TaskStatusDone}
	appPriorities = map[int]koewire.TaskPriority{1: koewire.TaskPriorityHigh, 2: koewire.TaskPriorityMedium, 3: koewire.TaskPriorityNone}
)

// readAppTasks decodes an app task file as the app does (TaskItem's
// init(from:)): a task without id, title, priority or creation date, or
// with a value the app does not know, makes the whole file unreadable.
func readAppTasks(path string) ([]koewire.Task, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw []appTask
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, errors.New("expected a task array")
	}
	out := make([]koewire.Task, 0, len(raw))
	for i, a := range raw {
		t, err := a.task()
		if err != nil {
			return nil, fmt.Errorf("task %d: %w", i, err)
		}
		out = append(out, t)
	}
	return out, nil
}

// task is the app's task in KoeWire.
func (a appTask) task() (koewire.Task, error) {
	if a.ID == nil || !ids.IsUUID(ids.Norm(*a.ID)) {
		return koewire.Task{}, errors.New("no valid id")
	}
	if a.Title == nil || a.Priority == nil || a.CreatedAt == nil {
		return koewire.Task{}, errors.New("missing title, priority or createdAt")
	}
	t := koewire.Task{ID: ids.Norm(*a.ID), Title: *a.Title, Status: koewire.TaskStatusPending, CreatedAt: millis(*a.CreatedAt)}
	var ok bool
	if t.Priority, ok = appPriorities[*a.Priority]; !ok {
		return koewire.Task{}, fmt.Errorf("unknown priority %d", *a.Priority)
	}
	switch {
	case a.Status != nil:
		if t.Status, ok = appStatuses[*a.Status]; !ok {
			return koewire.Task{}, fmt.Errorf("unknown status %d", *a.Status)
		}
	case a.IsCompleted != nil && *a.IsCompleted:
		t.Status = koewire.TaskStatusDone
	}
	if a.CompletedAt != nil {
		v := millis(*a.CompletedAt)
		t.CompletedAt = &v
	}
	if a.VerifiedAt != nil {
		v := millis(*a.VerifiedAt)
		t.VerifiedAt = &v
	}
	t.Notes, t.Resolution = a.Notes, a.Resolution
	return t, nil
}

// millis is an app date (seconds since 2001) in ms since 1970.
func millis(sec float64) int64 {
	return Date(sec).Round(time.Millisecond).UnixMilli()
}

// orDiscard is log, or a logger that discards when it is nil.
func orDiscard(log *slog.Logger) *slog.Logger {
	if log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return log
}

// nowOf is now(), time.Now when it is nil.
func nowOf(now func() time.Time) time.Time {
	if now == nil {
		return time.Now()
	}
	return now()
}
