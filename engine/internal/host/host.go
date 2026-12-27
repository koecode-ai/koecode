// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package host runs the engine's processes and terminals for their owners
// (a session, a project, a run), in slots with free names ("agent",
// "shell", "proc:<name>"…). It records every process group in the tracker
// file and, on Linux with delegated cgroups, starts each owner's processes
// in a cgroup of its own; OwnerOf tells whose process any pid is, by its
// ancestry.
package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
)

// OwnerKind is what owns processes.
type OwnerKind string

const (
	// OwnerSession is a session: its agent and its shell.
	OwnerSession OwnerKind = "session"
	// OwnerProject is a project: its long-running processes.
	OwnerProject OwnerKind = "project"
	// OwnerRun is a one-off run (a plan or batch run).
	OwnerRun OwnerKind = "run"
)

// Owner is who a process belongs to.
type Owner struct {
	Kind OwnerKind `json:"kind"`
	// ID is the session's or the project's id.
	ID string `json:"id"`
}

// SessionOwner is the owner of session id's processes.
func SessionOwner(id string) Owner { return Owner{Kind: OwnerSession, ID: id} }

// ProjectOwner is the owner of project id's processes.
func ProjectOwner(id string) Owner { return Owner{Kind: OwnerProject, ID: id} }

// String is "<kind>/<id>".
func (o Owner) String() string { return string(o.Kind) + "/" + o.ID }

// ErrBadOwner is returned for an owner of an unknown kind or with an id
// that cannot name its cgroup.
var ErrBadOwner = errors.New("host: invalid owner")

func (o Owner) valid() bool {
	switch o.Kind {
	case OwnerSession, OwnerProject, OwnerRun:
	default:
		return false
	}
	return o.ID != "" && o.ID != "." && o.ID != ".." && !strings.ContainsAny(o.ID, "/\\")
}

// cgroup is the name of the owner's cgroup: "<kind>-<id>".
func (o Owner) cgroup() string { return string(o.Kind) + "-" + o.ID }

// ownerOfCgroup is the owner whose cgroup is name, if any.
func ownerOfCgroup(name string) (Owner, bool) {
	kind, id, ok := strings.Cut(name, "-")
	o := Owner{Kind: OwnerKind(kind), ID: id}
	return o, ok && o.valid()
}

// Config configures a Host.
type Config struct {
	// Tracker records the process groups (nil: none).
	Tracker *Tracker
	// Cgroups, on Linux with a delegated cgroup v2, puts each owner's
	// processes in its own cgroup (nil: none).
	Cgroups *platform.Cgroups
	// Scrollback per terminal in history rows (term.DefaultScrollback when
	// zero).
	Scrollback int
	// Grace between SIGHUP/SIGTERM and SIGKILL when closing a terminal
	// (term.DefaultGrace when zero), unless its spec sets one.
	Grace time.Duration
	// Procs is the process table OwnerOf reads (platform.SystemProcs when
	// nil).
	Procs platform.ProcTable
	// OnError reports what does not stop a process but should be logged:
	// a cgroup that could not be made or removed (nil: dropped).
	OnError func(Owner, error)
}

// Host runs the processes and terminals of its owners. It is safe for
// concurrent use.
type Host struct {
	cfg Config

	mu     sync.Mutex
	owners map[Owner]*group

	// rootsMu guards roots apart from the slots: a terminal records its process
	// group from inside Start, with the group locked, before its program runs
	// (term.Recorder).
	rootsMu sync.Mutex
	roots   map[int]Group
}

// group is an open owner: its terminals by slot and its cgroup.
type group struct {
	mu     sync.Mutex
	closed bool
	terms  map[string]*term.Terminal
	// pipes are the programs run without a terminal (StartPiped).
	pipes  map[string]*term.Piped
	cgroup string
	// ending counts the slots released (Release) whose processes are
	// still ending.
	ending sync.WaitGroup
}

// Starting a child can wait for access to its working directory.
// Serialize slot changes only within the owner, never across sessions.
func (h *Host) lockGroup(owner Owner) *group {
	h.mu.Lock()
	g := h.owners[owner]
	h.mu.Unlock()
	if g != nil {
		g.mu.Lock()
		if g.closed {
			g.mu.Unlock()
			return nil
		}
	}
	return g
}

// New returns a host with no open owner.
func New(cfg Config) *Host {
	if cfg.Procs == nil {
		cfg.Procs = platform.SystemProcs
	}
	return &Host{cfg: cfg, owners: map[Owner]*group{}, roots: map[int]Group{}}
}

// OpenDir opens the tracker file in stateDir, ends the process groups an
// earlier run of the engine left there (with cfg.Grace) and returns a host
// that records in it. Tracker write failures go to cfg.OnError with a zero
// Owner.
func OpenDir(stateDir string, cfg Config) (*Host, error) {
	tracker, err := OpenTracker(stateDir)
	if err != nil {
		return nil, err
	}
	if onError := cfg.OnError; onError != nil {
		tracker.OnError(func(err error) { onError(Owner{}, fmt.Errorf("process tracker: %w", err)) })
	}
	if _, err := tracker.CleanupStale(cfg.Grace); err != nil && cfg.OnError != nil {
		cfg.OnError(Owner{}, fmt.Errorf("process tracker: %w", err))
	}
	cfg.Tracker = tracker
	return New(cfg), nil
}

// Open makes owner able to start terminals, creating its cgroup when the
// host has cgroups. Opening an open owner does nothing. CloseOwner closes
// it again: a terminal asked for afterwards, by a request that raced with
// the close, fails with term.ErrClosed instead of outliving its owner.
func (h *Host) Open(owner Owner) error {
	if !owner.valid() {
		return ErrBadOwner
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.owners[owner] != nil {
		return nil
	}
	g := &group{terms: map[string]*term.Terminal{}, pipes: map[string]*term.Piped{}}
	if cg := h.cfg.Cgroups; cg != nil {
		dir, err := cg.ChildDir(owner.cgroup())
		if err != nil {
			// The processes run anyway, told by their ancestry only.
			h.report(owner, fmt.Errorf("cgroup: %w", err))
		}
		g.cgroup = dir
	}
	h.owners[owner] = g
	return nil
}

// Start runs spec in a PTY as owner's terminal in slot. The owner must be
// open (term.ErrClosed otherwise) and the slot free of a live terminal
// (term.ErrRunning). spec's Grace, Label ("<kind>/<id>/<slot>") and Cgroup
// default to the host's.
func (h *Host) Start(owner Owner, slot string, spec term.Spec) (*term.Terminal, error) {
	return h.start(owner, slot, spec, false)
}

// Ensure returns owner's live terminal in slot, or starts spec there when
// there is none (first use, or the previous one ended).
func (h *Host) Ensure(owner Owner, slot string, spec term.Spec) (*term.Terminal, error) {
	return h.start(owner, slot, spec, true)
}

func (h *Host) start(owner Owner, slot string, spec term.Spec, reuse bool) (*term.Terminal, error) {
	if slot == "" {
		return nil, errors.New("host: empty slot name")
	}
	g := h.lockGroup(owner)
	if g == nil {
		return nil, term.ErrClosed
	}
	defer g.mu.Unlock()
	if t := g.terms[slot]; t != nil && !t.Ended() {
		if reuse {
			return t, nil
		}
		return nil, term.ErrRunning
	}
	spec = h.defaults(owner, slot, g, spec)
	t, err := term.StartTerminal(term.Slot(slot), spec, h.termOptions(owner, slot))
	if err != nil {
		return nil, err
	}
	g.terms[slot] = t
	return t, nil
}

// defaults fills spec's Grace, Label ("<kind>/<id>/<slot>") and Cgroup with
// the host's when it does not set them.
func (h *Host) defaults(owner Owner, slot string, g *group, spec term.Spec) term.Spec {
	if spec.Grace == 0 {
		spec.Grace = h.cfg.Grace
	}
	if spec.Label == "" {
		spec.Label = owner.String() + "/" + slot
	}
	if spec.Cgroup == "" {
		spec.Cgroup = g.cgroup
	}
	return spec
}

// termOptions are the options of owner's terminals in slot.
func (h *Host) termOptions(owner Owner, slot string) term.Options {
	return term.Options{
		Recorder:   recorder{h: h, owner: owner, slot: slot},
		Scrollback: h.cfg.Scrollback,
	}
}

// Place puts a terminal with no process (term.NewWaiting) in owner's slot,
// under Start's rules: the owner must be open (term.ErrClosed otherwise)
// and the slot free of a live terminal (term.ErrRunning). Get, Slots,
// Ensure, Close, Release and CloseOwner treat it as any terminal;
// StartWaiting gives it its process.
func (h *Host) Place(owner Owner, slot string, w term.Waiting) (*term.Terminal, error) {
	if slot == "" {
		return nil, errors.New("host: empty slot name")
	}
	g := h.lockGroup(owner)
	if g == nil {
		return nil, term.ErrClosed
	}
	defer g.mu.Unlock()
	if t := g.terms[slot]; t != nil && !t.Ended() {
		return nil, term.ErrRunning
	}
	t := term.NewWaiting(term.Slot(slot), w, h.termOptions(owner, slot))
	g.terms[slot] = t
	return t, nil
}

// StartWaiting runs spec as the process of the waiting terminal in owner's
// slot (Place), at the terminal's size, with Start's defaults (Grace,
// Label, Cgroup) and recorded as Start records, and returns the terminal.
// It fails with term.ErrClosed when the slot has no live terminal (it was
// closed or released, or the owner is closed) and with term.ErrStarted
// when its terminal already has a process.
func (h *Host) StartWaiting(owner Owner, slot string, spec term.Spec) (*term.Terminal, error) {
	g := h.lockGroup(owner)
	if g == nil {
		return nil, term.ErrClosed
	}
	defer g.mu.Unlock()
	t := g.terms[slot]
	if t == nil || t.Ended() {
		return nil, term.ErrClosed
	}
	spec = h.defaults(owner, slot, g, spec)
	err := t.StartProcess(spec)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// StartPiped runs spec without a terminal (term.StartPiped: pipes for its
// output, a session of its own) as owner's program in slot: a headless
// plan agent. It is recorded like a terminal, so OwnerOf finds its
// descendants and a later engine run ends it if this one dies; it ends with
// the owner (CloseOwner). The owner must be open and the slot free of a
// running program.
func (h *Host) StartPiped(owner Owner, slot string, spec term.Spec) (*term.Piped, error) {
	if slot == "" {
		return nil, errors.New("host: empty slot name")
	}
	g := h.lockGroup(owner)
	if g == nil {
		return nil, term.ErrClosed
	}
	defer g.mu.Unlock()
	if p := g.pipes[slot]; p != nil {
		select {
		case <-p.Done():
		default:
			return nil, term.ErrRunning
		}
	}
	spec = h.defaults(owner, slot, g, spec)
	p, err := term.StartPiped(spec, recorder{h: h, owner: owner, slot: slot})
	if err != nil {
		return nil, err
	}
	g.pipes[slot] = p
	return p, nil
}

// Get returns owner's live terminal in slot (also one waiting for its
// process, Place), or nil.
func (h *Host) Get(owner Owner, slot string) *term.Terminal {

	if g := h.lockGroup(owner); g != nil {
		defer g.mu.Unlock()
		if t := g.terms[slot]; t != nil && !t.Ended() {
			return t
		}
	}
	return nil
}

// Slots lists, sorted, the slots of owner that have a live terminal (also
// one waiting for its process).
func (h *Host) Slots(owner Owner) []string {

	var out []string
	if g := h.lockGroup(owner); g != nil {
		defer g.mu.Unlock()
		for slot, t := range g.terms {
			if !t.Ended() {
				out = append(out, slot)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Close ends owner's terminal and program without a terminal (StartPiped)
// in slot, if any, and waits for their process groups to go.
func (h *Host) Close(owner Owner, slot string) error {
	g := h.lockGroup(owner)
	if g == nil {
		return nil
	}
	end := g.detach(slot)
	g.mu.Unlock()
	return end()
}

// Release frees owner's slot at once, so that a terminal started there
// afterwards is a new one, and ends what ran in it in the background:
// ending a process group may take the whole grace period, and the caller
// need not wait for it. CloseOwner waits for it; what the ending reports
// (a tree still there after SIGKILL) goes to Config.OnError.
func (h *Host) Release(owner Owner, slot string) {
	g := h.lockGroup(owner)
	if g == nil {
		return
	}
	defer g.mu.Unlock()
	end := g.detach(slot)
	g.ending.Add(1)
	go func() {
		defer g.ending.Done()
		if err := end(); err != nil {
			h.report(owner, fmt.Errorf("slot %s: %w", slot, err))
		}
	}()
}

// detach takes owner's terminal and program without a terminal in slot out
// of its group and returns what ends them, which returns their errors
// joined. The group must be locked.
func (g *group) detach(slot string) func() error {
	t, p := g.terms[slot], g.pipes[slot]
	delete(g.terms, slot)
	delete(g.pipes, slot)
	return func() error {
		var errs []error
		if p != nil {
			errs = append(errs, p.Close())
		}
		if t != nil {
			errs = append(errs, t.Close())
		}
		return errors.Join(errs...)
	}
}

// CloseOwner closes owner (see Open), ends every terminal of it in
// parallel and then removes its cgroup with whatever escaped into it. It
// returns what the endings reported (a tree still there after SIGKILL),
// joined; those of slots Release freed went to Config.OnError. When ctx
// ends first it returns ctx's error; the close goes on in the background.
func (h *Host) CloseOwner(ctx context.Context, owner Owner) error {
	h.mu.Lock()
	g := h.owners[owner]
	delete(h.owners, owner)
	h.mu.Unlock()
	if g == nil {
		return nil
	}
	errc := make(chan error, 1)
	go func() { errc <- h.closeGroup(owner, g) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Host) closeGroup(owner Owner, g *group) error {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var errs []error
	closeOne := func(c io.Closer) {
		wg.Go(func() {
			if err := c.Close(); err != nil {
				errMu.Lock()
				errs = append(errs, err)
				errMu.Unlock()
			}
		})
	}
	for _, p := range g.pipes {
		closeOne(p)
	}
	for _, t := range g.terms {
		closeOne(t)
	}
	wg.Wait()
	g.ending.Wait()
	if cg := h.cfg.Cgroups; cg != nil && g.cgroup != "" {
		if err := cg.RemoveChild(owner.cgroup()); err != nil {
			h.report(owner, fmt.Errorf("cgroup: %w", err))
		}
	}
	return errors.Join(errs...)
}

// OwnerOf tells whose process pid is: with cgroups, the owner whose cgroup
// it is in (even after it detached with setsid or nohup); otherwise the
// owner of the terminal whose process tree it descends from
// (platform.RootOf). It answers at once: a program's group is recorded
// before the program runs (term.Recorder), so a program of an owner that
// asks about itself as its first action is already its owner's.
func (h *Host) OwnerOf(pid int) (Owner, bool) {
	if cg := h.cfg.Cgroups; cg != nil {
		if o, ok := ownerOfCgroup(platform.CgroupChild(h.cfg.Procs.Cgroup(pid), cg.Path)); ok {
			return o, true
		}
	}
	h.rootsMu.Lock()
	roots := make([]platform.ProcRoot, 0, len(h.roots))
	for _, g := range h.roots {
		roots = append(roots, platform.ProcRoot{PID: g.PGID, Start: g.Start})
	}
	h.rootsMu.Unlock()
	root, ok := platform.RootOf(h.cfg.Procs, pid, roots)
	if !ok {
		return Owner{}, false
	}
	h.rootsMu.Lock()
	defer h.rootsMu.Unlock()
	g, ok := h.roots[root.PID]
	if !ok || g.Owner == nil || g.Start != root.Start {
		return Owner{}, false
	}
	return *g.Owner, true
}

// Processes lists the process groups of this run that are still running,
// by pgid: the roots OwnerOf walks to.
func (h *Host) Processes() []Group {
	h.rootsMu.Lock()
	defer h.rootsMu.Unlock()
	return sortedGroups(h.roots)
}

func (h *Host) report(owner Owner, err error) {
	if h.cfg.OnError != nil {
		h.cfg.OnError(owner, err)
	}
}

// recorder is the term.Recorder of one terminal: it records the group in
// the tracker and among the roots with its owner and slot, before the
// group's program runs.
type recorder struct {
	h     *Host
	owner Owner
	slot  string
}

func (r recorder) Add(pid int, label string) {
	owner := r.owner
	g := r.h.cfg.Tracker.Add(Group{PGID: pid, Label: label, Owner: &owner, Slot: r.slot})
	r.h.rootsMu.Lock()
	r.h.roots[pid] = g
	r.h.rootsMu.Unlock()
}

func (r recorder) Remove(pid int) {
	r.h.cfg.Tracker.Remove(pid)
	r.h.rootsMu.Lock()
	delete(r.h.roots, pid)
	r.h.rootsMu.Unlock()
}
