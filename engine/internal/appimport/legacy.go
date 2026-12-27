// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

// legacy.import: the Mac app hands the engine a project, or the global
// layers, and the engine copies them from the app's data, replacing the
// copy it had. The sources are the ones the engine was configured with (a
// fixture in the tests, none with --data-dir); the app's data is only read.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/foldertrust"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/domain/processes"
	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/projectimage"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// legacyGlobalKey is the in-progress key of the global import.
const legacyGlobalKey = "global"

// Legacy is the engine's LegacyImporter: it imports from the app's data
// folder and preferences into the engine's sessions and areas. An area the
// engine runs without is nil.
type Legacy struct {
	// AppDir is the app's data folder and Prefs its preferences: none
	// (""/nil) when the engine has no source of the app's data.
	AppDir string
	Prefs  Source
	Log    *slog.Logger

	Sessions  *session.Manager
	Plans     *plans.Service
	Processes *processes.Service
	Tasks     *tasks.Store
	Autonomy  *autonomy.Store
	Decisions *autonomy.DecisionService
	Trust     *foldertrust.Store

	// Held, when set, is called once the project's checks hold it and
	// before it is written (tests).
	Held func(projectID string)

	// busy are the imports in progress, by project id (legacyGlobalKey for
	// the global one): a second import of the same one is a conflict, so
	// two never mix.
	busy   importsInProgress
	taskMu sync.Mutex // Different projects share one task ledger.
}

var _ LegacyImporter = (*Legacy)(nil)

// importsInProgress is a set of keys taken by the imports running.
type importsInProgress struct {
	mu   sync.Mutex
	keys map[string]bool
}

// take claims key; false when an import of it is in progress. release
// frees it.
func (b *importsInProgress) take(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.keys[key] {
		return false
	}
	if b.keys == nil {
		b.keys = map[string]bool{}
	}
	b.keys[key] = true
	return true
}

func (b *importsInProgress) release(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.keys, key)
}

// sources checks that the engine has the app's sources: without them the
// import reads nothing.
func (li *Legacy) sources() error {
	if li.Prefs == nil || li.AppDir == "" {
		return rpc.New(koewire.RPCErrorCodeUnavailable, "this engine has no source of the app's data")
	}
	return nil
}

// ImportProject replaces the engine's copy of the app's project id: the
// project and its sessions from the app's preferences, the trust in its
// folders, then its session task lists. Every check
// comes before the first write: nothing changes when it fails.
func (li *Legacy) ImportProject(ctx context.Context, id string) (*koewire.LegacyImportResult, error) {
	if err := li.sources(); err != nil {
		return nil, err
	}
	if !li.busy.take(id) {
		return nil, rpc.Errorf(koewire.RPCErrorCodeConflict, "another import of project %s is in progress", id)
	}
	defer li.busy.release(id)

	app, err := Load(ctx, li.Prefs)
	if err != nil {
		li.log().Warn("legacy.import: the app's preferences cannot be read", "project", id, "err", err)
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the app's projects and sessions cannot be read: %v", err)
	}
	ap, ok := app.Project(id)
	if !ok {
		return nil, rpc.Errorf(koewire.RPCErrorCodeNotFound, "project %s is not among the app's projects", id)
	}
	var recs []session.Record
	for i, s := range app.SessionsOf(id) {
		rec, err := appSessionRecord(s, i)
		if err != nil {
			li.log().Warn("legacy.import: a session of the project cannot be read", "project", id, "session", s.ID, "err", err)
			return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "session %s of the app cannot be read: %v", s.ID, err)
		}
		recs = append(recs, rec)
	}
	// No active plan and no running process, held until the project is
	// written: a plan launch or a process start of it is refused until
	// then (one that came first is the conflict).
	release, err := li.holdProject(id)
	if err != nil {
		return nil, err
	}
	defer release()
	if li.Held != nil {
		li.Held(id)
	}
	project, mainMissing := appProject(ap, recs)
	// The picture is read before anything changes; one that cannot be read
	// keeps the engine's (the project's areas' rule).
	picture, pictureSource, pictureErr := li.appPicture(ap)
	if pictureErr != nil {
		if current, ok := li.Sessions.Project(id); ok {
			project.Image = current.Image
		}
	}

	removed, err := li.Sessions.ReplaceProject(project, recs)
	if err != nil {
		if errors.Is(err, session.ErrRunning) {
			return nil, rpc.Errorf(koewire.RPCErrorCodeConflict, "a session of project %s is running", id)
		}
		return nil, err
	}
	// An error, not one of the result's failures: the app would not ask for
	// the project again, and the user would be asked about each folder.
	if err := li.trustFolders(project, recs); err != nil {
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "keep the trust in the folders of project %s: %v", id, err)
	}
	res := &koewire.LegacyImportResult{Imported: koewire.LegacyImportCounts{Projects: new(int64(1)), Sessions: new(int64(len(recs)))}}
	if mainMissing {
		res.MainSessionMissing = new(true)
	}
	// The project's areas. The project and its sessions are already the
	// app's: a source that cannot be read, or a store that fails to write,
	// does not undo them, it is named in the result.
	li.importTasks(app, &project.ID, res)
	li.importPicture(project.ID, picture, pictureSource, pictureErr, res)
	li.log().Info("app project imported", "project", id, "sessions", len(recs), "removed", len(removed), "main_session_missing", mainMissing,
		"tasks", countOf(res.Imported.Tasks), "failed", len(res.Failed))
	return res, nil
}

// trustFolders trusts the folders the app had for the project, as an upgrade
// does with the engine's own (foldertrust.Store.TrustImported). It takes them
// from the app's data and not from the engine's copy, which any client may
// have moved to another folder.
func (li *Legacy) trustFolders(project koewire.Project, recs []session.Record) error {
	if li.Trust == nil {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	sessions := make([]koewire.Session, len(recs))
	for i, r := range recs {
		sessions[i] = r.Session
		sessions[i].ProjectID = &project.ID
	}
	return li.Trust.TrustImported(home, project, sessions)
}

// holdProject holds project id in the plans and the processes (each
// one the engine runs with): «plan N of project P is active» or «a process
// of project P is running» when it cannot, with nothing held.
func (li *Legacy) holdProject(id string) (release func(), err error) {
	var releases []func()
	release = func() {
		for _, r := range slices.Backward(releases) {
			r()
		}
	}
	if li.Plans != nil {
		r, err := li.Plans.HoldProject(id)
		if err != nil {
			return nil, err
		}
		releases = append(releases, r)
	}
	if li.Processes != nil {
		r, err := li.Processes.HoldProject(id)
		if err != nil {
			release()
			return nil, err
		}
		releases = append(releases, r)
	}
	return release, nil
}

func (li *Legacy) importTasks(app *App, project *string, res *koewire.LegacyImportResult) {
	if li.Tasks == nil {
		return
	}
	li.taskMu.Lock()
	defer li.taskMu.Unlock()
	n, failed, err := (Tasks{Store: li.Tasks, Log: li.Log}).Import(app, project)
	res.Imported.Tasks = new(int64(n))
	res.Failed = append(res.Failed, failed...)
	if err != nil {
		res.Failed = append(res.Failed, koewire.LegacyImportFailure{Area: koewire.LegacyImportAreaTasks, Source: SessionsKey, Error: err.Error()})
	}
}

// legacyPicturesKey is the in-progress key of the pictures' import.
const legacyPicturesKey = "project_images"

// appPicturesDir is the app's folder of project pictures, in its data folder.
const appPicturesDir = "ProjectIcons"

// maxAppPicture is the largest picture file of the app read: the app
// writes PNGs of a few hundred KB.
const maxAppPicture = 16 << 20

// appPicture is the app's picture of project ap: its file in the app's
// ProjectIcons folder (only the name of customIconPath counts, so nothing
// outside that folder is read) and its source for LegacyImportFailure.
// No picture is nil data; one that cannot be read, an error.
func (li *Legacy) appPicture(ap Project) (data []byte, source string, err error) {
	if ap.CustomIconPath == nil || strings.TrimSpace(*ap.CustomIconPath) == "" {
		return nil, "", nil
	}
	name := filepath.Base(strings.TrimSpace(*ap.CustomIconPath))
	source = path.Join(appPicturesDir, name)
	if name == "." || name == string(filepath.Separator) {
		return nil, source, fmt.Errorf("customIconPath %q names no file", *ap.CustomIconPath)
	}
	file := filepath.Join(li.AppDir, appPicturesDir, name)
	info, err := os.Stat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// The app shows its icon then: so does the engine.
		return nil, source, nil
	case err != nil:
		return nil, source, err
	case !info.Mode().IsRegular() || info.Size() > maxAppPicture:
		return nil, source, fmt.Errorf("%s is not a picture file of the app", name)
	}
	data, err = os.ReadFile(file) //nolint:gosec // a file of the app's ProjectIcons folder, by its base name
	if err != nil {
		return nil, source, err
	}
	// Checked now, before the import changes anything.
	data, err = projectimage.Normalize(data)
	if err != nil {
		return nil, source, err
	}
	return data, source, nil
}

// importPicture sets the project's picture to the app's (none when the app
// has none), counting it in res, or names in res.Failed the one that
// could not be read or kept.
func (li *Legacy) importPicture(id string, data []byte, source string, readErr error, res *koewire.LegacyImportResult) {
	err := readErr
	if err == nil {
		_, err = li.Sessions.SetProjectImage(id, data)
	}
	if err != nil {
		li.log().Warn("legacy.import: picture not imported", "project", id, "source", source, "err", err)
		res.Failed = append(res.Failed, koewire.LegacyImportFailure{Area: koewire.LegacyImportAreaProjectImage, Source: source, Error: err.Error()})
		return
	}
	n := int64(0)
	if len(data) > 0 {
		n = 1
	}
	res.Imported.ProjectImages = new(countOf(res.Imported.ProjectImages) + n)
}

// ImportProjectImages copies the app's pictures of the projects the engine
// has: each project of both with a picture in the app gets it; the rest
// stays as it is. It can run at any time and be repeated: it is how an
// engine that took its projects before pictures existed gets them.
func (li *Legacy) ImportProjectImages(ctx context.Context) (*koewire.LegacyImportResult, error) {
	if err := li.sources(); err != nil {
		return nil, err
	}
	if !li.busy.take(legacyPicturesKey) {
		return nil, rpc.New(koewire.RPCErrorCodeConflict, "another import of the project pictures is in progress")
	}
	defer li.busy.release(legacyPicturesKey)

	app, err := Load(ctx, li.Prefs)
	if err != nil {
		li.log().Warn("legacy.import: the app's preferences cannot be read", "err", err)
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the app's projects cannot be read: %v", err)
	}
	res := &koewire.LegacyImportResult{Imported: koewire.LegacyImportCounts{ProjectImages: new(int64(0))}}
	for _, p := range li.Sessions.Projects() {
		ap, ok := app.Project(p.ID)
		if !ok {
			continue
		}
		data, source, err := li.appPicture(ap)
		if err == nil && len(data) == 0 {
			continue
		}
		li.importPicture(p.ID, data, source, err, res)
	}
	li.log().Info("app project pictures imported", "pictures", countOf(res.Imported.ProjectImages), "failed", len(res.Failed))
	return res, nil
}

// ImportGlobal replaces the engine's copy of the app's global layers: the
// open decisions and loose sessions’ tasks. Projects, their sessions and
// Koe are not touched. A file that cannot be read keeps the engine's
// copy of its area and is named in the result.
func (li *Legacy) ImportGlobal(ctx context.Context) (*koewire.LegacyImportResult, error) {
	if err := li.sources(); err != nil {
		return nil, err
	}
	if !li.busy.take(legacyGlobalKey) {
		return nil, rpc.New(koewire.RPCErrorCodeConflict, "another import of the global layers is in progress")
	}
	defer li.busy.release(legacyGlobalKey)

	res := &koewire.LegacyImportResult{}
	if li.Tasks != nil {
		app, err := Load(ctx, li.Prefs)
		if err != nil {
			return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "cannot read sessions: %v", err)
		}
		li.importTasks(app, new(string), res)
	}
	fail := func(area koewire.LegacyImportArea, source string, err error) {
		li.log().Warn("legacy.import: not imported", "area", area, "source", source, "err", err)
		res.Failed = append(res.Failed, koewire.LegacyImportFailure{Area: area, Source: source, Error: err.Error()})
	}
	src := filepath.Join(li.AppDir, AutonomyDirName)
	if li.Decisions != nil {
		source := path.Join(AutonomyDirName, autonomy.DecisionsFile)
		items, err := ReadOpenDecisions(src)
		if err != nil {
			fail(koewire.LegacyImportAreaDecisions, source, err)
		} else if _, err := li.Decisions.ReplaceOpen(items); err != nil {
			fail(koewire.LegacyImportAreaDecisions, source, err)
		} else {
			res.Imported.Decisions = new(int64(len(items)))
		}
	}
	li.log().Info("app global layers imported",
		"decisions", countOf(res.Imported.Decisions), "failed", len(res.Failed))
	return res, nil
}

// appProject is the engine's Project of the app's: its main session only
// when it is among the project's sessions (mainMissing otherwise, when the
// app names one).
func appProject(ap Project, recs []session.Record) (p koewire.Project, mainMissing bool) {
	p = koewire.Project{
		ID:    ids.Norm(ap.ID),
		Name:  ap.Name,
		Color: nonEmptyOr(ap.Color, DefaultProjectColor),
		Icon:  nonEmptyOr(ap.Icon, DefaultProjectIcon),
	}
	if root := ap.root(); root != "" {
		p.RootDirectory = &root
	}
	if ap.Context != nil {
		p.Context = session.SanitizeProjectContext(*ap.Context)
	}
	if c := ap.ContextChange; c != nil && p.Context != nil {
		at := c.Date.Time().UnixMilli()
		p.ContextUpdatedAt = &at
		by := c.Source
		if c.Source == "session" && c.SessionName != "" {
			by = c.SessionName
		}
		if by != "" {
			p.ContextUpdatedBy = &by
		}
	}
	if ap.MainSessionID != nil && strings.TrimSpace(*ap.MainSessionID) != "" {
		main := ids.Norm(*ap.MainSessionID)
		for _, r := range recs {
			if r.ID() == main {
				p.MainSessionID = &main
			}
		}
		mainMissing = p.MainSessionID == nil
	}
	return p, mainMissing
}

// appSessionRecord is the engine's record of the app's session, the i-th
// of its project: stopped, with its providerSessionId as the conversation
// its first start resumes.
func appSessionRecord(s Session, i int) (session.Record, error) {
	id := ids.Norm(s.ID)
	if !ids.IsUUID(id) {
		return session.Record{}, fmt.Errorf("id %q is not a UUID", s.ID)
	}
	dir, err := s.Dir()
	if err != nil {
		return session.Record{}, err
	}
	rec := session.Record{
		Session: koewire.Session{
			ID:       id,
			Name:     s.Name,
			Kind:     koewire.SessionKindAgent,
			Path:     filepath.Base(dir),
			FullPath: dir,
		},
	}
	// The app sorts a session without sortOrder last, in the list's order.
	rec.Session.SortOrder = math.MaxInt32 + int64(i)
	if s.SortOrder != nil {
		rec.Session.SortOrder = int64(*s.SortOrder)
	}
	if s.Kind() == SessionTypeShell {
		rec.Session.Kind = koewire.SessionKindShell
	} else {
		prv := appProvider(s.Provider())
		rec.Session.Provider = &prv
		if s.ProviderSessionID != nil {
			rec.AgentSessionID = strings.TrimSpace(*s.ProviderSessionID)
		}
	}
	rec.Session.TaskArea = s.taskArea()
	if s.CreatedAt != nil {
		rec.CreatedAt = s.CreatedAt.Time()
	}
	if s.LastActivityAt != nil {
		rec.LastActivityAt = s.LastActivityAt.Time()
	}
	return rec, nil
}

// appProvider is the KoeWire agent of the app's agentProvider: the app writes
// OpenCode as open_code (AgentProviderType); any other value is kept.
func appProvider(app string) koewire.AgentProvider {
	if app == "open_code" {
		return koewire.AgentProviderOpencode
	}
	return koewire.AgentProvider(app)
}

// nonEmptyOr is *s trimmed, or def when it is nil or empty.
func nonEmptyOr(s *string, def string) string {
	if s != nil {
		if v := strings.TrimSpace(*s); v != "" {
			return v
		}
	}
	return def
}

// countOf is a count of the result, 0 when absent.
func countOf(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func (li *Legacy) log() *slog.Logger { return orDiscard(li.Log) }
