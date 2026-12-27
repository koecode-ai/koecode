// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// Defaults of Deps.
const (
	// DefaultStopTimeout is how long a stop waits after Ctrl+C before the host
	// closes the process group.
	DefaultStopTimeout = 4 * time.Second
	// DefaultCols and DefaultRows are a process terminal's size while no
	// client drives it: the sessions' terminals'.
	DefaultCols, DefaultRows = 120, 40
)

// Output line counts of process.output.
const (
	defaultOutputLines = 100
	maxOutputLines     = 1000
)

// SlotPrefix starts the host slot of a process: "proc:<name>", with the
// name it had when it started.
const SlotPrefix = "proc:"

// TerminalSlot is the slot of terminal.* calls that names a process's
// terminal, with session_id = the process's id.
const TerminalSlot = "process"

// TerminalRoutes serves terminals of a slot of their own through the
// terminal.* calls (the server's Dispatcher): find gets the session_id of
// the call.
type TerminalRoutes interface {
	RouteTerminals(slot string, find func(id string) (*term.Terminal, error))
}

// Projects reads the engine's projects (the session.Manager).
type Projects interface {
	Project(id string) (koewire.Project, bool)
}

// Events is where the service hears of a project's removal
// (project.removed, the session.Manager's bus).
type Events interface {
	Subscribe(opts session.SubscribeOptions) *session.Subscription
}

// Deps is what the processes need from the engine.
type Deps struct {
	// Dir is the store's folder, <data>/processes (DirName).
	Dir string
	// Host runs the processes (owner project/<id>, slot proc:<name>).
	Host *host.Host
	// Projects finds a project's name and root folder.
	Projects Projects
	// Publisher gets process.upsert and process.removed.
	Publisher session.Publisher
	// Events, when set, is followed from FollowRemovals for project.removed: the processes
	// of a removed project are stopped and forgotten (ForgetProject).
	Events Events
	// Terminals serves the processes' terminals, slot TerminalSlot (none
	// when nil).
	Terminals TerminalRoutes
	// Env is the processes' base environment, the session shell slot's
	// (os.Environ when nil); KOECODE_PROCESS and KOECODE_PROJECT are added.
	Env []string
	// Shell is the login shell the command runs in (the user's when empty).
	Shell string
	// Cols and Rows are a new terminal's size (DefaultCols×DefaultRows when
	// zero).
	Cols, Rows uint16
	// StopTimeout is the wait after Ctrl+C (DefaultStopTimeout when zero).
	StopTimeout time.Duration
	// Now is the clock (time.Now when nil).
	Now func() time.Time
	// Log gets what the area logs (discarded when nil).
	Log *slog.Logger
}

// Service is the project processes: their definitions (Store) and their
// live state, terminals and plain-text output. It is safe for concurrent
// use.
type Service struct {
	cfg   Deps
	store *Store
	log   *slog.Logger
	// rev is the last revision given to a process (process.upsert's rev).
	rev atomic.Int64

	mu    sync.Mutex
	procs map[procKey]*proc
	// starting counts the starts in progress (startLocked, from its check
	// until the process is recorded running or failed) and held are the
	// projects held (HoldProject), by project id.
	starting map[string]int
	held     map[string]bool

	// launchMu orders the launches with Shutdown: once closed, nothing
	// launches, and owners has every project owner a process ran in.
	launchMu sync.Mutex
	closed   bool
	owners   map[string]bool

	// stopFollow ends the following of Events; forgets are the
	// project removals in progress.
	stopFollow context.CancelFunc
	forgets    sync.WaitGroup
}

// procKey names a process's live state.
type procKey struct{ project, id string }

// proc is a process's live state, by id: it survives a rename.
type proc struct {
	key procKey
	// op serializes start, stop, restart and remove of the process: two
	// starts at once launch one process.
	op sync.Mutex
	// out is the plain-text copy of the output, kept across runs.
	out *outputBuffer

	// mu guards the fields below.
	mu        sync.Mutex
	rev       int64
	state     koewire.ProjectProcessState
	exitCode  *int64
	pid       int
	startedAt time.Time
	endedAt   time.Time
	workDir   string
	// term is the last run's terminal (ended or not): the next run
	// continues its screen.
	term *term.Terminal
	// ran is the definition the run was launched with, or is being launched
	// with (launching): Define tells an edit it does not have by it.
	ran       Definition
	launching bool
	// slot is the host slot term runs in.
	slot string
	// stopRequested makes the end of the run stopped, whatever its code.
	stopRequested bool
}

// alive reports whether the process runs (or is stopping). p.mu is held.
func (p *proc) alive() bool {
	return p.state == koewire.ProjectProcessStateRunning || p.state == koewire.ProjectProcessStateStopping
}

// New opens the store in deps.Dir and returns the service, with every
// process idle: nothing starts by itself, and Events is followed only
// once FollowRemovals is called.
func New(deps Deps) (*Service, error) {
	if deps.Host == nil || deps.Projects == nil || deps.Publisher == nil {
		return nil, errors.New("processes: Host, Projects and Publisher are required")
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Cols == 0 || deps.Rows == 0 {
		deps.Cols, deps.Rows = DefaultCols, DefaultRows
	}
	if deps.StopTimeout <= 0 {
		deps.StopTimeout = DefaultStopTimeout
	}
	log := deps.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	store, err := OpenStore(deps.Dir, deps.Now)
	if err != nil {
		return nil, err
	}
	for _, path := range store.Recovered() {
		log.Warn("project processes file corrupt, moved aside", "path", path)
	}
	return &Service{cfg: deps, store: store, log: log, procs: map[procKey]*proc{}, starting: map[string]int{}, held: map[string]bool{}, owners: map[string]bool{}, stopFollow: func() {}}, nil
}

// FollowRemovals follows deps.Events, when set, until Shutdown: the processes of a
// project that is removed are stopped and forgotten. A loop cut off for
// being behind loses no removal: the processes of projects that no longer
// exist are forgotten too. Without Events it does nothing.
func (s *Service) FollowRemovals() {
	if s.cfg.Events == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.stopFollow = cancel
	s.forgets.Go(session.Follow(ctx, s.cfg.Events, session.SubscribeOptions{}, s.event, s.sweep))
}

// event stops and forgets the processes of every project that is removed.
func (s *Service) event(ev session.Event) {
	if f, ok := ev.Frame.(*koewire.ProjectRemoved); ok {
		// Stopping takes up to StopTimeout and the host's grace: the
		// events go on being read meanwhile.
		s.forgets.Go(func() { s.ForgetProject(f.ProjectID) })
	}
}

// sweep forgets the processes of the projects that no longer exist.
func (s *Service) sweep() {
	gone := map[string]bool{}
	for _, id := range s.store.Projects() {
		if _, ok := s.cfg.Projects.Project(id); !ok {
			gone[id] = true
		}
	}
	s.mu.Lock()
	for k := range s.procs {
		if _, ok := s.cfg.Projects.Project(k.project); !ok {
			gone[k.project] = true
		}
	}
	s.mu.Unlock()
	for id := range gone {
		s.forgets.Add(1)
		go func() {
			defer s.forgets.Done()
			s.ForgetProject(id)
		}()
	}
}

// ForgetProject stops the processes of a project that was removed and
// forgets them: their definitions (the project's file), their live state
// and terminals. Each gets process.removed. Afterwards the project's
// processes are not_found, as the project is.
func (s *Service) ForgetProject(projectID string) {
	projectID = ids.Norm(projectID)
	if !validID(projectID) {
		return
	}
	// The definitions go first, so that a start racing with this one
	// finds no definition and launches nothing.
	defs, err := s.store.RemoveProject(projectID)
	if err != nil {
		s.log.Warn("project processes file not removed", "project", projectID, "err", err)
	}
	s.mu.Lock()
	var ps []*proc
	for k, p := range s.procs {
		if k.project == projectID {
			ps = append(ps, p)
		}
	}
	s.mu.Unlock()
	for _, p := range ps {
		p.op.Lock()
		s.stopLocked(p)
		s.mu.Lock()
		if s.procs[p.key] == p {
			delete(s.procs, p.key)
		}
		s.mu.Unlock()
		p.op.Unlock()
	}
	for _, d := range defs {
		s.publish(projectID, &koewire.ProcessRemoved{ProjectID: projectID, ProcessID: d.ID})
	}
	if len(defs) > 0 || len(ps) > 0 {
		s.log.Info("project processes forgotten: the project was removed", "project", projectID, "processes", len(defs), "ran", len(ps))
	}
}

// Store is the definitions' store.
func (s *Service) Store() *Store { return s.store }

// proc is the live state of a process, made idle on first use.
func (s *Service) proc(projectID, id string) *proc {
	k := procKey{projectID, id}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.procs[k]
	if p == nil {
		p = &proc{key: k, out: newOutputBuffer(), rev: s.rev.Add(1), state: koewire.ProjectProcessStateIdle}
		s.procs[k] = p
	}
	return p
}

// project is projectID's project, or not_found.
func (s *Service) project(projectID string) (koewire.Project, error) {
	proj, ok := s.cfg.Projects.Project(projectID)
	if !ok {
		return koewire.Project{}, errProjectNotFound(projectID)
	}
	return proj, nil
}

// lookup finds a project, its definition id and the process's live state.
func (s *Service) lookup(projectID, id string) (koewire.Project, *proc, error) {
	projectID, id = ids.Norm(projectID), ids.Norm(id)
	proj, err := s.project(projectID)
	if err != nil {
		return proj, nil, err
	}
	if _, ok := s.store.Get(proj.ID, id); !ok {
		return proj, nil, errProcessNotFound(id)
	}
	return proj, s.proc(proj.ID, id), nil
}

// root is a project's root folder, "" when it has none.
func root(proj koewire.Project) string {
	if proj.RootDirectory == nil {
		return ""
	}
	return strings.TrimSpace(*proj.RootDirectory)
}

// List is the processes of projectID, or of every project when it is
// empty, in the order they were defined.
func (s *Service) List(projectID string) ([]koewire.ProjectProcess, error) {
	var projects []string
	if projectID != "" {
		proj, err := s.project(ids.Norm(projectID))
		if err != nil {
			return nil, err
		}
		projects = []string{proj.ID}
	} else {
		for _, id := range s.store.Projects() {
			// The processes of a project deleted since are not listed.
			if _, ok := s.cfg.Projects.Project(id); ok {
				projects = append(projects, id)
			}
		}
	}
	out := []koewire.ProjectProcess{}
	for _, pid := range projects {
		for _, def := range s.store.List(pid) {
			p := s.proc(pid, def.ID)
			p.mu.Lock()
			out = append(out, s.wireLocked(def, p))
			p.mu.Unlock()
		}
	}
	return out, nil
}

// Defined is what Define did.
type Defined struct {
	Process  koewire.ProjectProcess
	Created  bool
	Warnings []koewire.ProcessWarning
}

// Define creates or changes a process of projectID and publishes
// it. The definition is saved even when its folder does not resolve now
// (warning folder_unresolved); a command or folder other than those a
// process runs with, or is starting with, applies on its next start (warning
// restart_required).
func (s *Service) Define(projectID string, in Input) (Defined, error) {
	proj, err := s.project(ids.Norm(projectID))
	if err != nil {
		return Defined{}, err
	}
	def, prev, err := s.store.Define(proj.ID, in)
	if err != nil {
		return Defined{}, err
	}
	res := Defined{Created: prev == nil}
	if _, ferr := resolveFolder(def.Folder, root(proj)); ferr != nil {
		res.Warnings = append(res.Warnings, koewire.ProcessWarning{Code: koewire.ProcessWarningCodeFolderUnresolved, Message: ferr.Message})
	}
	p := s.proc(proj.ID, def.ID)
	p.mu.Lock()
	if (p.alive() || p.launching) && (p.ran.Command != def.Command || p.ran.Folder != def.Folder) {
		res.Warnings = append(res.Warnings, koewire.ProcessWarning{Code: koewire.ProcessWarningCodeRestartRequired,
			Message: "the process is running with its previous command or folder; restart it to apply the change"})
	}
	res.Process = s.publishLocked(def, p)
	p.mu.Unlock()
	return res, nil
}

// Start launches a process that is not running; a running
// one is left as it is and alreadyRunning is true.
func (s *Service) Start(projectID, id string) (pp koewire.ProjectProcess, alreadyRunning bool, err error) {
	proj, p, err := s.lookup(projectID, id)
	if err != nil {
		return pp, false, err
	}
	p.op.Lock()
	defer p.op.Unlock()
	return s.startLocked(proj, p)
}

// Stop stops a running process: Ctrl+C, then, after StopTimeout,
// the host closes its group. It returns once the process ended. A process
// that is not running is left as it is.
func (s *Service) Stop(projectID, id string) (koewire.ProjectProcess, error) {
	_, p, err := s.lookup(projectID, id)
	if err != nil {
		return koewire.ProjectProcess{}, err
	}
	p.op.Lock()
	defer p.op.Unlock()
	s.stopLocked(p)
	return s.current(p)
}

// Restart stops the process, waits for its end and starts it.
func (s *Service) Restart(projectID, id string) (koewire.ProjectProcess, error) {
	proj, p, err := s.lookup(projectID, id)
	if err != nil {
		return koewire.ProjectProcess{}, err
	}
	p.op.Lock()
	defer p.op.Unlock()
	s.stopLocked(p)
	pp, _, err := s.startLocked(proj, p)
	return pp, err
}

// Remove stops the process, deletes its definition and publishes
// process.removed.
func (s *Service) Remove(projectID, id string) error {
	proj, p, err := s.lookup(projectID, id)
	if err != nil {
		return err
	}
	p.op.Lock()
	defer p.op.Unlock()
	s.stopLocked(p)
	if err := s.store.Remove(proj.ID, p.key.id); err != nil {
		return err
	}
	s.mu.Lock()
	if s.procs[p.key] == p {
		delete(s.procs, p.key)
	}
	s.mu.Unlock()
	s.publish(proj.ID, &koewire.ProcessRemoved{ProjectID: proj.ID, ProcessID: p.key.id})
	return nil
}

// Output is the last lines of the process's plain-text output:
// lines is clamped to 1…1000, and is 100 when absent (nil). Of those, only
// the newest that fit in a result of budget bytes are given (all when it is
// not positive): 1000 lines of up to 4000 bytes do not fit in a KoeWire frame.
func (s *Service) Output(projectID, id string, lines *int64, budget int) ([]string, koewire.ProjectProcess, error) {
	_, p, err := s.lookup(projectID, id)
	if err != nil {
		return nil, koewire.ProjectProcess{}, err
	}
	n := defaultOutputLines
	if lines != nil {
		n = int(min(max(*lines, 1), maxOutputLines))
	}
	out := p.out.Tail(n)
	if out == nil {
		out = []string{}
	}
	pp, err := s.current(p)
	if err != nil {
		return nil, pp, err
	}
	return fitLines(out, pp, budget), pp, nil
}

// WaitEnded waits up to d (or until ctx ends) for the process's current run
// to end, and returns the process as it is then, so that start_process
// reports an immediate failure. A process that does not run returns at once.
func (s *Service) WaitEnded(ctx context.Context, projectID, id string, d time.Duration) (koewire.ProjectProcess, error) {
	_, p, err := s.lookup(projectID, id)
	if err != nil {
		return koewire.ProjectProcess{}, err
	}
	p.mu.Lock()
	t, alive := p.term, p.alive()
	p.mu.Unlock()
	if t != nil && alive {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-t.Done():
			// The end is recorded once, here or by the run's watcher.
			s.finish(p, t)
		case <-timer.C:
		case <-ctx.Done():
		}
	}
	return s.current(p)
}

// current is the process as it is now.
func (s *Service) current(p *proc) (koewire.ProjectProcess, error) {
	def, ok := s.store.Get(p.key.project, p.key.id)
	if !ok {
		return koewire.ProjectProcess{}, errProcessNotFound(p.key.id)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return s.wireLocked(def, p), nil
}

// startLocked launches p unless it runs. p.op is held.
func (s *Service) startLocked(proj koewire.Project, p *proc) (koewire.ProjectProcess, bool, error) {
	p.mu.Lock()
	// Read under p.mu: an edit saved after this finds p launching with def.
	def, ok := s.store.Get(proj.ID, p.key.id)
	if !ok {
		p.mu.Unlock()
		return koewire.ProjectProcess{}, false, errProcessNotFound(p.key.id)
	}
	if p.alive() {
		pp := s.wireLocked(def, p)
		p.mu.Unlock()
		return pp, true, nil
	}
	prev := p.term
	p.ran, p.launching = def, true
	p.mu.Unlock()
	launched := func() {
		p.mu.Lock()
		p.launching = false
		p.mu.Unlock()
	}
	// Until the run is recorded (below, under p.mu: deferred before it, so
	// it ends after p.mu is released), a hold of the project sees the
	// start; a project held refuses it.
	started, err := s.reserveStart(ids.Norm(proj.ID))
	if err != nil {
		launched()
		pp, _ := s.current(p)
		return pp, false, err
	}
	defer started()

	dir, ferr := resolveFolder(def.Folder, root(proj))
	if ferr != nil {
		launched()
		pp, _ := s.current(p)
		return pp, false, ferr
	}

	spec := term.LoginShell(s.cfg.Shell, def.Command)
	spec.Dir = dir
	spec.Env = s.env(def.Name, proj.Name)
	spec.Observer = func(chunk []byte) { _, _ = p.out.Write(chunk) }
	if prev != nil {
		// The new run continues the last one's screen, after the separator; the
		// plain text gets a blank line.
		spec.Continue = prev
		spec.Preface = s.separator()
		p.out.separate()
	} else {
		spec.Cols, spec.Rows = s.cfg.Cols, s.cfg.Rows
	}
	owner := host.ProjectOwner(proj.ID)
	slot := SlotPrefix + def.Name
	t, err := s.launch(owner, slot, spec)
	now := s.cfg.Now()

	p.mu.Lock()
	defer p.mu.Unlock()
	p.launching = false
	// What is told of the process is its definition now: it may have been
	// edited during the launch.
	saved, ok := s.store.Get(proj.ID, p.key.id)
	if !ok {
		saved = def
	}
	if errors.Is(err, term.ErrRunning) {
		// Another process of the project, renamed while running, still
		// has the slot.
		return s.wireLocked(saved, p), false, errSlotBusy(def.Name)
	}
	if errors.Is(err, errShutdown) {
		return s.wireLocked(saved, p), false, errStopping()
	}
	p.startedAt, p.workDir, p.stopRequested = now, dir, false
	if err != nil {
		s.log.Warn("project process not launched", "project", proj.ID, "process", def.ID, "err", err)
		code := int64(-1)
		p.state, p.exitCode, p.pid, p.endedAt = koewire.ProjectProcessStateFailed, &code, 0, now
		s.publishLocked(saved, p)
		return s.wireLocked(saved, p), false, errLaunch(def.Command)
	}
	p.term, p.slot = t, slot
	p.state, p.exitCode, p.pid, p.endedAt = koewire.ProjectProcessStateRunning, nil, t.Process().Pid(), time.Time{}
	pp := s.publishLocked(saved, p)
	s.log.Info("project process started", "project", proj.ID, "process", def.ID, "name", def.Name, "dir", dir, "pid", p.pid)
	go func() {
		<-t.Done()
		s.finish(p, t)
	}()
	return pp, false, nil
}

// errShutdown is launch's error once Shutdown began.
var errShutdown = errors.New("processes: shut down")

// launch starts spec in owner's slot through the host, unless Shutdown
// began.
func (s *Service) launch(owner host.Owner, slot string, spec term.Spec) (*term.Terminal, error) {
	s.launchMu.Lock()
	defer s.launchMu.Unlock()
	if s.closed {
		return nil, errShutdown
	}
	if err := s.cfg.Host.Open(owner); err != nil {
		return nil, err
	}
	s.owners[owner.ID] = true
	return s.cfg.Host.Start(owner, slot, spec)
}

// Terminal is the terminal of process id, of any project, for the
// terminal.* calls (TerminalSlot): the running one, or the last run's
// when it ended. A process that has not run since the engine
// started is not_found.
//
// The terminal is named by the process id alone, so a process id is
// unique among all projects (Store.Define answers conflict for an id
// another project has). Should two projects still share one (definitions
// saved before that rule), the process that started last is the one
// served, never one picked by the map's order.
func (s *Service) Terminal(id string) (*term.Terminal, error) {
	id = ids.Norm(id)
	s.mu.Lock()
	var found []*proc
	for k, p := range s.procs {
		if k.id == id {
			found = append(found, p)
		}
	}
	s.mu.Unlock()
	var t *term.Terminal
	var at time.Time
	for _, p := range found {
		p.mu.Lock()
		if p.term != nil && (t == nil || p.startedAt.After(at)) {
			t, at = p.term, p.startedAt
		}
		p.mu.Unlock()
	}
	if t == nil {
		return nil, errNeverRun(id)
	}
	return t, nil
}

// Shutdown is the engine's orderly stop: nothing launches any
// more, and every project owner a process ran in is closed, its terminals'
// groups sent SIGHUP and SIGTERM, then SIGKILL after the host's grace. The
// processes end as stopped. When ctx ends first it returns ctx's error;
// the close goes on in the background.
func (s *Service) Shutdown(ctx context.Context) error {
	s.stopFollow()
	s.launchMu.Lock()
	s.closed = true
	owners := make([]string, 0, len(s.owners))
	for id := range s.owners {
		owners = append(owners, id)
	}
	s.launchMu.Unlock()

	s.mu.Lock()
	for _, p := range s.procs {
		p.mu.Lock()
		if p.alive() {
			p.stopRequested = true
		}
		p.mu.Unlock()
	}
	s.mu.Unlock()

	errc := make(chan error, len(owners))
	for _, id := range owners {
		go func() { errc <- s.cfg.Host.CloseOwner(ctx, host.ProjectOwner(id)) }()
	}
	var errs []error
	for range owners {
		errs = append(errs, <-errc)
	}
	if len(owners) > 0 {
		s.log.Info("project processes closed", "projects", len(owners))
	}
	return errors.Join(errs...)
}

// stopLocked stops p if it runs, and returns once its run ended. p.op is
// held.
func (s *Service) stopLocked(p *proc) {
	p.mu.Lock()
	t, slot := p.term, p.slot
	if t == nil || !p.alive() {
		p.mu.Unlock()
		return
	}
	p.stopRequested = true
	p.state = koewire.ProjectProcessStateStopping
	if def, ok := s.store.Get(p.key.project, p.key.id); ok {
		s.publishLocked(def, p)
	}
	p.mu.Unlock()

	// The line discipline sends SIGINT to the foreground job, as the user
	// pressing Ctrl+C: what dev servers expect.
	_ = t.Write([]byte{0x03})
	timer := time.NewTimer(s.cfg.StopTimeout)
	defer timer.Stop()
	select {
	case <-t.Done():
	case <-timer.C:
		// SIGHUP and SIGTERM to the group, SIGKILL after the grace.
		if err := s.cfg.Host.Close(host.ProjectOwner(p.key.project), slot); err != nil {
			s.log.Warn("project process close", "project", p.key.project, "process", p.key.id, "err", err)
		}
		<-t.Done()
	}
	s.finish(p, t)
}

// finish records the end of p's run in t, once: stopped when a stop was
// asked for, exited with code 0, failed otherwise.
func (s *Service) finish(p *proc, t *term.Terminal) {
	code := int64(t.ExitCode())
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.term != t || !p.alive() {
		return
	}
	p.endedAt, p.pid = s.cfg.Now(), 0
	switch {
	case p.stopRequested:
		p.state, p.exitCode = koewire.ProjectProcessStateStopped, nil
	case code == 0:
		p.state, p.exitCode = koewire.ProjectProcessStateExited, &code
	default:
		p.state, p.exitCode = koewire.ProjectProcessStateFailed, &code
	}
	s.log.Info("project process ended", "project", p.key.project, "process", p.key.id, "state", p.state, "code", code)
	if def, ok := s.store.Get(p.key.project, p.key.id); ok {
		s.publishLocked(def, p)
	}
}

// publishLocked gives p a new revision and publishes it as process.upsert.
// p.mu is held.
func (s *Service) publishLocked(def Definition, p *proc) koewire.ProjectProcess {
	p.rev = s.rev.Add(1)
	pp := s.wireLocked(def, p)
	s.publish(p.key.project, &koewire.ProcessUpsert{Process: pp})
	return pp
}

// publish sends an event of projectID's topic.
func (s *Service) publish(projectID string, msg koewire.Message) {
	s.cfg.Publisher.Publish(session.Event{
		Topic: session.ProjectTopic(projectID),
		Frame: msg,
		Time:  s.cfg.Now(),
	})
}

// wireLocked is the process in KoeWire. p.mu is held.
func (s *Service) wireLocked(def Definition, p *proc) koewire.ProjectProcess {
	pp := koewire.ProjectProcess{
		ID:        def.ID,
		ProjectID: p.key.project,
		Rev:       p.rev,
		Name:      def.Name,
		Command:   def.Command,
		Folder:    koewire.OptString(def.Folder),
		URL:       koewire.OptString(def.URL),
		CreatedAt: def.CreatedAt.UnixMilli(),
		State:     p.state,
		StartedAt: optTime(p.startedAt),
		EndedAt:   optTime(p.endedAt),
	}
	if p.exitCode != nil {
		c := *p.exitCode
		pp.ExitCode = &c
	}
	if p.alive() && p.pid > 0 {
		pid := int64(p.pid)
		pp.PID = &pid
	}
	if p.workDir != "" {
		pp.WorkingDirectory = koewire.OptString(p.workDir)
	}
	return pp
}

// env is a process's environment: the base one with KOECODE_PROCESS and
// KOECODE_PROJECT.
func (s *Service) env(name, project string) []string {
	base := s.cfg.Env
	if base == nil {
		base = os.Environ()
	}
	out := make([]string, 0, len(base)+2)
	for _, kv := range base {
		if strings.HasPrefix(kv, "KOECODE_PROCESS=") || strings.HasPrefix(kv, "KOECODE_PROJECT=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "KOECODE_PROCESS="+name, "KOECODE_PROJECT="+project)
}

// separator is the line the app writes into the screen between two runs:
// dim, with the time. Every client shares the screen, so the
// text is English.
func (s *Service) separator() []byte {
	return []byte("\r\n\x1b[2m── Restarted · " + s.cfg.Now().Local().Format("15:04:05") + " ──\x1b[0m\r\n\r\n")
}

func optTime(t time.Time) *int64 {
	if t.IsZero() {
		return nil
	}
	ms := t.UnixMilli()
	return &ms
}
