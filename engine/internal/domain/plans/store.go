// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// DirName is the store's folder in the engine's data directory.
const DirName = "plans"

// Config configures Open.
type Config struct {
	// Dir is the store's folder (<data>/plans): a <plan-id>.json per plan
	// and, next to it, the <plan-id>/ folder of its documents.
	Dir string
	// Publisher gets plan.upsert and plan.removed (none when nil).
	Publisher session.Publisher
	// Log gets the files set aside and the documents that could not be
	// written (discarded when nil).
	Log *slog.Logger
	// Now and NewID replace the clock and the plan ids in tests. The
	// store and the run service call them from several goroutines at once
	// (an alert publishes outside the store's lock).
	Now   func() time.Time
	NewID func() string
}

// Store is every plan of the engine, one JSON file each.
// It is the single point of change: nobody else writes the files. It is
// safe for concurrent use; its changes apply, and their events are
// published, in the order they arrive.
type Store struct {
	readyReasons map[string]map[string]koewire.PlanReadyReason
	cfg          Config
	docs         Documents

	mu    sync.Mutex
	plans map[string]*jsonfile.File[Record]
	// choose chooses the agent and the model of the steps (chooseWith), and
	// told is what the clients were last told the steps of each plan that
	// have not started would be launched with, by plan and step.
	choose agentChooser
	told   map[string]map[string]koewire.PlanStepLaunch
	// running are told when a plan starts or stops running (OnRunning).
	running []func()
}

// OnRunning calls fn each time a change of the store makes a plan start or
// stop running (its status becomes or leaves running, or a running plan
// is deleted). fn runs under the store's lock and must not block nor call
// the store: it notes the change and acts elsewhere.
func (s *Store) OnRunning(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = append(s.running, fn)
}

// runningChanged tells OnRunning's watchers when before and after differ
// in whether the plan runs (nil: no plan). Called with s.mu held.
func (s *Store) runningChanged(before, after *Record) {
	runs := func(r *Record) bool { return r != nil && r.Plan.Status == koewire.PlanStatusRunning }
	if runs(before) == runs(after) {
		return
	}
	for _, fn := range s.running {
		fn()
	}
}

// Open loads every plan in cfg.Dir (creating it when missing). A file that
// cannot be read is set aside as <id>.corrupt-<stamp>.json, as jsonfile
// does, and its plan is left out: it is never overwritten.
func Open(cfg Config) (*Store, error) {
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.NewID == nil {
		cfg.NewID = ids.UUID
	}
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{cfg: cfg, docs: Documents{Root: cfg.Dir}, plans: map[string]*jsonfile.File[Record]{}}
	entries, err := os.ReadDir(cfg.Dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		stem, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !e.Type().IsRegular() || !ids.IsUUID(stem) {
			continue // a folder of documents, a *.corrupt-*.json, a temporary file
		}
		if err := s.load(strings.ToLower(stem)); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) load(id string) error {
	f, recovered, err := jsonfile.Open(s.path(id), jsonfile.Options[Record]{Now: s.cfg.Now})
	if err != nil {
		return err
	}
	if recovered != "" {
		s.cfg.Log.Warn("plan file unreadable, moved aside", "plan", id, "path", recovered)
		return nil
	}
	var planID string
	var current, knownRecord bool
	f.View(func(r *Record) {
		planID = r.Plan.ID
		// Every current plan keeps its document flag, even a draft
		// whose last step was removed. Older step plans can lack it.
		current = HasSteps(&r.Plan) || r.Document
		knownRecord = r.Version == recordVersion && r.Plan.ProjectID != ""
	})
	if planID != id {
		s.cfg.Log.Warn("plan file holds another plan, left out", "plan", id, "holds", planID)
		return nil
	}
	if !current {
		if !knownRecord {
			return nil
		}
		// Retire only the plan record. Its folders and branches stay untouched.
		return os.Remove(s.path(id))
	}
	s.plans[id] = f
	err = f.Update(func(r *Record) error {
		// What a plan saved by an engine before this one lacks.
		migrated := migrateOwner(r)
		migrated = putCoversRead(r) || migrated
		if !migrated && r.Document {
			return jsonfile.ErrUnchanged
		}
		r.normalize()
		return nil
	})
	if err != nil {
		return err
	}
	rec := f.Snapshot()
	s.writeDocument(&rec)
	return nil
}

// path is the plan's file.
func (s *Store) path(planID string) string { return filepath.Join(s.cfg.Dir, planID+".json") }

// FilePath is the plan's JSON file.
func (s *Store) FilePath(planID string) string { return s.path(ids.Norm(planID)) }

// Documents is the helper of the plans' document folders.
func (s *Store) Documents() Documents { return s.docs }

// NewID is a new lower-case UUID for a plan or step (Config.NewID:
// they share it, so tests get one sequence).
func (s *Store) NewID() string { return ids.Norm(s.cfg.NewID()) }

// Now is the store's clock.
func (s *Store) Now() time.Time { return s.cfg.Now() }

// Get is a copy of the plan; errPlanNotFound when there is none.
func (s *Store) Get(planID string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.plans[ids.Norm(planID)]
	if f == nil {
		return Record{}, errPlanNotFound()
	}
	r := f.Snapshot()
	r.readyReasons = s.readyReasons[r.Plan.ID]
	return r, nil
}

// List is a copy of the project's plans, newest first.
func (s *Store) List(projectID string) []Record {
	projectID = ids.Norm(projectID)
	return s.filter(func(r *Record) bool { return r.Plan.ProjectID == projectID })
}

// All is a copy of every plan, by project, newest first.
func (s *Store) All() []Record {
	return s.filter(func(*Record) bool { return true })
}

// AnyStarted reports whether a plan has been started and has not
// finished: running, paused or needing attention.
func (s *Store) AnyStarted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.plans {
		started := false
		f.View(func(r *Record) {
			switch r.Plan.Status {
			case koewire.PlanStatusRunning, koewire.PlanStatusPaused, koewire.PlanStatusNeedsAttention:
				started = true
			}
		})
		if started {
			return true
		}
	}
	return false
}

// Launched are the plans running or needing attention, the ones the
// scheduler serves: archived, merged and drafting plans are not copied.
func (s *Store) Launched() []Record {
	return s.filter(func(r *Record) bool {
		return r.Plan.Status == koewire.PlanStatusRunning || r.Plan.Status == koewire.PlanStatusNeedsAttention
	})
}

func (s *Store) filter(keep func(*Record) bool) []Record {
	s.mu.Lock()
	var out []Record
	for _, f := range s.plans {
		var ok bool
		f.View(func(r *Record) { ok = keep(r) })
		if ok {
			r := f.Snapshot()
			r.readyReasons = s.readyReasons[r.Plan.ID]
			out = append(out, r)
		}
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		a, b := &out[i].Plan, &out[j].Plan
		if a.ProjectID != b.ProjectID {
			return a.ProjectID < b.ProjectID
		}
		return a.Number > b.Number
	})
	return out
}

// Create makes a plan of the project, drafting, with the next number of
// the project (its plans' highest plus one; the first is 1), applies fn to it and, when fn succeeds and the graph is
// valid, saves it and publishes plan.upsert with all its steps. fn must
// not block (no git, no agents); it cannot change the plan's id, project
// or number.
func (s *Store) Create(projectID string, fn func(*Record) error) (Record, error) {
	projectID = ids.Norm(projectID)
	if !ids.IsUUID(projectID) {
		return Record{}, rpc.New(koewire.RPCErrorCodeInvalidParams, "project_id is not a UUID: "+projectID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var number int64
	for _, f := range s.plans {
		f.View(func(r *Record) {
			if r.Plan.ProjectID == projectID && r.Plan.Number > number {
				number = r.Plan.Number
			}
		})
	}
	id := ids.Norm(s.cfg.NewID())
	if s.plans[id] != nil {
		return Record{}, fmt.Errorf("plans: id %s already taken", id)
	}
	rec := Record{Plan: koewire.Plan{
		ID:        id,
		ProjectID: projectID,
		Number:    number + 1,
		Status:    koewire.PlanStatusDrafting,
		CreatedAt: s.cfg.Now().UnixMilli(),
	}}
	fixed := rec.Plan
	if fn != nil {
		if err := fn(&rec); err != nil {
			return Record{}, err
		}
	}
	rec.Plan.ID, rec.Plan.ProjectID, rec.Plan.Number = fixed.ID, fixed.ProjectID, fixed.Number
	rec.normalize()
	if err := validate(&rec); err != nil {
		return Record{}, err
	}
	f, recovered, err := jsonfile.Open(s.path(id), jsonfile.Options[Record]{Now: s.cfg.Now})
	if err != nil {
		return Record{}, err
	}
	if recovered != "" {
		s.cfg.Log.Warn("plan file unreadable, moved aside", "plan", id, "path", recovered)
	}
	if err := f.Update(func(v *Record) error { *v = rec; return nil }); err != nil {
		return Record{}, err
	}
	s.plans[id] = f
	s.writeDocument(&rec)
	s.publishUpsert(&rec, stepIDs(&rec.Plan))
	s.runningChanged(nil, &rec)
	return jsonfile.Clone(rec), nil
}

// agents inside. It cannot change the plan's id, project or number.
func (s *Store) Update(planID string, fn func(*Record) error) (Record, error) {
	planID = ids.Norm(planID)
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.plans[planID]
	if f == nil {
		return Record{}, errPlanNotFound()
	}
	before := f.Snapshot()
	rec := jsonfile.Clone(before)
	if err := fn(&rec); err != nil {
		return Record{}, err
	}
	rec.Plan.ID, rec.Plan.ProjectID, rec.Plan.Number = before.Plan.ID, before.Plan.ProjectID, before.Plan.Number
	rec.normalize()
	if err := validate(&rec); err != nil {
		return Record{}, err
	}
	// A frozen contract is changed by no save, whatever made it.
	if err := frozenKept(&before, &rec); err != nil {
		return Record{}, err
	}
	if sameJSON(before, rec) {
		return rec, nil
	}
	if err := f.Update(func(v *Record) error { *v = rec; return nil }); err != nil {
		return Record{}, err
	}
	s.writeDocument(&rec)
	before.readyReasons = s.readyReasons[planID]
	if !launchedPlan(&rec) {
		delete(s.readyReasons, planID)
	}
	rec.readyReasons = s.readyReasons[planID]
	s.publishUpsert(&rec, changedSteps(&before, &rec, s.launches(&rec)))
	s.runningChanged(&before, &rec)
	return jsonfile.Clone(rec), nil
}

// Delete removes the plan: its file and its documents folder, and
// publishes plan.removed. Whether the plan may be deleted (not running) is the caller's to check.
func (s *Store) Delete(planID string) (Record, error) { return s.DeleteIf(planID, nil) }

// DeleteIf is Delete when check, called under the store's lock with the
// plan, does not fail (nil: always). check must not block.
func (s *Store) DeleteIf(planID string, check func(*Record) error) (Record, error) {
	planID = ids.Norm(planID)
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.plans[planID]
	if f == nil {
		return Record{}, errPlanNotFound()
	}
	rec := f.Snapshot()
	if check != nil {
		if err := check(&rec); err != nil {
			return Record{}, err
		}
	}
	if err := os.Remove(s.path(planID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Record{}, err
	}
	delete(s.plans, planID)
	delete(s.told, planID)
	delete(s.readyReasons, planID)
	if err := s.docs.DeletePlanFolder(planID); err != nil {
		s.cfg.Log.Warn("plan documents not removed", "plan", planID, "err", err)
	}
	s.publish(rec.Plan.ProjectID, &koewire.PlanRemoved{ProjectID: rec.Plan.ProjectID, PlanID: planID})
	s.runningChanged(&rec, nil)
	return rec, nil
}

func (s *Store) writeDocument(r *Record) {
	if err := s.docs.WritePlanDocument(r); err != nil {
		s.cfg.Log.Warn("plan document not written", "plan", r.Plan.ID, "err", err)
	}
}

func (s *Store) publishUpsert(r *Record, steps []string) {
	if s.cfg.Publisher == nil {
		return
	}
	r.readyReasons = s.readyReasons[r.Plan.ID]
	p := jsonfile.Clone(r.Plan)
	up := &koewire.PlanUpsert{ProjectID: r.Plan.ProjectID, Plan: p}
	if steps != nil {
		up.StepIDs = stepIDs(&p)
		listSteps(r, &up.Plan, func(id string) bool { return slices.Contains(steps, id) }, s.launches(r))
		s.launchesTold(r.Plan.ID, up.Plan.Steps)
	}
	s.publish(r.Plan.ProjectID, up)
}

func (s *Store) publish(projectID string, ev koewire.Message) {
	if s.cfg.Publisher == nil {
		return
	}
	s.cfg.Publisher.Publish(session.Event{Topic: session.ProjectTopic(projectID), Frame: ev, Time: s.cfg.Now()})
}

func validate(r *Record) error {
	return validateSteps(&r.Plan)
}

// sameJSON compares two values by their JSON.
func sameJSON(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// latest is the plan as saved now, or saved when it cannot be read.
func (s *Store) latest(planID string, saved Record) Record {
	if rec, err := s.Get(planID); err == nil {
		return rec
	}
	return saved
}

// setReadyReasons takes ownership of next. A scheduling pass changes no
// document or timestamp. Send only rows whose visible reason changed.
func (s *Store) setReadyReasons(id string, next map[string]koewire.PlanReadyReason) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.readyReasons[id]
	if maps.Equal(old, next) || s.plans[id] == nil {
		return
	}
	r := s.plans[id].Snapshot()
	if !launchedPlan(&r) {
		return
	}
	if s.readyReasons == nil {
		s.readyReasons = make(map[string]map[string]koewire.PlanReadyReason)
	}
	s.readyReasons[id] = next
	status := StepStatuses(&r.Plan)
	var changed []string
	for _, step := range r.Plan.Steps {
		if status[step.ID] == koewire.PlanStepStatusReady && old[step.ID] != next[step.ID] {
			changed = append(changed, step.ID)
		}
	}
	if len(changed) > 0 {
		s.publishUpsert(&r, changed)
	}
}
