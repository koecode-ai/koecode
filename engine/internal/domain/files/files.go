// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package files is the files area of the engine: the folder
// listing, the viewer's read and the editor's write of the remote file
// explorer, confined to the folder of the call's scope (a session's
// full_path, a project's root_directory).
//
// Every path comes absolute, as the iPhone sends it. It is checked by its
// text first (it must be the scope's folder or inside it), and then every
// access goes through an *os.Root of that folder, so a symbolic link that
// leads outside is refused by the open itself, with no window between a
// check and the open.
//
// The one exception is a file outside that folder which the session's agent
// opened for the user (Opened): that exact file is read, written and watched,
// never listed, through an *os.Root of its own folder, following no link.
//
// Its methods are registered with Register. It does not import the wire,
// the server, the transport, nor another area.
package files

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/textsave"
	"koecode.ai/engine/internal/watch"
	"koecode.ai/engine/internal/wire/koewire"
)

// The errors of the area, for errors.Is. Each answers with its rpc code (registered in init); the scope's
// own errors are workspace's.
var (
	// ErrPath: a path that is not absolute, or that is (or leads, through a
	// symbolic link) outside the scope's folder (invalid_params).
	ErrPath = errors.New("the path is outside the scope's folder")
	// ErrNotFound: files.write into a folder that does not exist
	// (not_found).
	ErrNotFound = errors.New("the file's folder does not exist")
	// ErrWrite: files.write could not write the file (no permission, no
	// space, a folder in its place) (conflict: the disk refuses it).
	ErrWrite = errors.New("the file could not be written")
)

func init() {
	rpc.RegisterCode(ErrPath, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrNotFound, koewire.RPCErrorCodeNotFound)
	rpc.RegisterCode(ErrWrite, koewire.RPCErrorCodeConflict)
}

// Deps is what the area needs from the engine.
type Deps struct {
	// Resolver finds the sessions and projects a scope names
	// (session.Manager).
	Resolver workspace.Resolver
	// Opened are the files outside a session's folder its agent opened for
	// the user. Nil: there are none.
	Opened *Opened
	// Saves writes the edited files, shared with the other areas that do. Nil:
	// the area has its own.
	Saves *textsave.Saves
	// Events is where the removals of sessions and projects come from
	// (session.Manager), to drop their watches. Nil: nothing is followed.
	Events watch.Bus
	// Log gets what fails inside the area (discarded when nil).
	Log *slog.Logger
}

// service is the area: its deps, its watches and its saves.
type service struct {
	deps    Deps
	log     *slog.Logger
	watches *watch.Watches
	saves   *textsave.Saves
}

func newService(deps Deps, watches watch.Options) *service {
	log := deps.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	saves := deps.Saves
	if saves == nil {
		saves = new(textsave.Saves)
	}
	watches.Log, watches.Bus, watches.Resolver = log, deps.Events, deps.Resolver
	watches.Changed, watches.Limit = tellChanged, maxWatches
	return &service{deps: deps, log: log, watches: watch.New(watches), saves: saves}
}

// Area is the registered area: FollowRemovals starts it, Close stops its
// watchers when the engine stops.
type Area struct {
	s *service
}

// Register registers the area's methods in reg. It starts nothing: no
// goroutine, no subscription to deps.Events (FollowRemovals).
func Register(reg *rpc.Registry, deps Deps) *Area {
	s := newService(deps, watch.Options{})
	s.register(reg)
	return &Area{s: s}
}

// FollowRemovals follows deps.Events, when set, until Close: the watches of
// a session or project that is removed are dropped.
func (a *Area) FollowRemovals() { a.s.watches.FollowRemovals() }

// Close stops every watch, its system observer and the follow of the
// removals.
func (a *Area) Close() { a.s.watches.Close() }

// Observers is how many files are being watched: tests check that watches
// are released.
func (a *Area) Observers() int { return a.s.watches.Observers() }

// register registers s's methods in reg.
func (s *service) register(reg *rpc.Registry) {
	rpc.Handle(reg, koewire.RPCFilesList, s.list)
	rpc.Handle(reg, koewire.RPCFilesRead, s.read)
	rpc.Handle(reg, koewire.RPCFilesReadRange, s.readRange)
	rpc.Handle(reg, koewire.RPCFilesWrite, s.write)
	rpc.Handle(reg, koewire.RPCFilesWatch, s.watch)
	rpc.Handle(reg, koewire.RPCFilesUnwatch, s.unwatch)
}

// target is a path of a call, resolved: the scope's folder and the path
// relative to it ("." for the folder itself).
type target struct {
	root string
	rel  string
	// opened is set for a file outside the scope's folder that the session's
	// agent opened (Opened): root is then the file's own folder, opened its
	// identity, and rel the file's name, where no link is followed.
	opened fs.FileInfo
}

// resolve is the scope of a call and its path relative to the scope's
// folder, checked by its text only: nothing on disk is touched for a path
// that is outside (ErrPath), unless the session's agent opened that very
// file (Opened).
func (s *service) resolve(sessionID, projectID *string, path string) (target, error) {
	sc, err := workspace.Resolve(s.deps.Resolver, sessionID, projectID)
	if err != nil {
		return target{}, err
	}
	rel, err := within(sc.Root, path)
	if err != nil {
		if t, ok := s.deps.Opened.target(sc.SessionID, path); ok {
			return t, nil
		}
		return target{}, err
	}
	return target{root: sc.Root, rel: rel}, nil
}

// open opens an *os.Root of t's folder. ok is false when the folder cannot
// be opened (it no longer exists), or is no longer the one an opened file
// was in: each method answers that as it answers a missing path.
func (t target) open() (*os.Root, bool) {
	r, err := os.OpenRoot(t.root)
	if err != nil {
		return nil, false
	}
	if t.opened != nil {
		if fi, err := r.Stat("."); err != nil || !os.SameFile(fi, t.opened) {
			r.Close()
			return nil, false
		}
	}
	return r, true
}

// resolved is rel with its symbolic links resolved, relative to t's
// folder, when it still lies inside it (ok false otherwise, or when it
// does not exist). An *os.Root refuses every absolute link, also one that
// points inside the folder (a project may hold such links); this finds
// where it leads, and the access is then retried with that path through
// the same Root, so the confinement stays the Root's: a link that changes
// in between is refused again.
func (t target) resolved(rel string) (string, bool) {
	real, err := filepath.EvalSymlinks(filepath.Join(t.root, rel))
	if err != nil {
		return "", false
	}
	canon, err := filepath.EvalSymlinks(t.root)
	if err != nil {
		return "", false
	}
	return under(canon, real)
}

// The barrier of a read, one for every method that reads a file of the
// scope's folder (files.read, files.read_range): stat finds what t's path
// is, following a link only while it stays inside, and openRegular opens
// it as a regular file only. Both go through the same *os.Root, and a path
// that leads outside is ErrPath (invalid_params), never a result.

// stat is what t's path is, through r (an *os.Root of t's folder), and the
// path relative to the folder that names it: t.rel, or where an absolute
// link that stays inside leads (resolved). A link that leads outside is
// ErrPath, and so is any link in the place of an opened file; any other
// error is the Stat's (the path does not exist, cannot be read).
func (t target) stat(r *os.Root) (string, fs.FileInfo, error) {
	rel := t.rel
	if t.opened != nil {
		fi, err := r.Lstat(rel)
		if err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			return "", nil, outside(r, rel)
		}
		return rel, fi, err
	}
	fi, err := r.Stat(rel)
	if platform.IsRootEscape(err) {
		if alt, ok := t.resolved(rel); ok { // an absolute link that stays inside
			rel = alt
			fi, err = r.Stat(rel)
		}
	}
	if platform.IsRootEscape(err) {
		return "", nil, outside(r, t.rel)
	}
	return rel, fi, err
}

// openRegular opens name (a path stat gave) through r for reading, a
// regular file only (platform.OpenRegularIn: a named pipe does not block
// the open, and anything else fails with platform.ErrNotRegular). A name
// that became a link leading outside since the stat is ErrPath; for an
// opened file, which may lead nowhere else, so is one that is no longer the
// file stat saw (fi).
func (t target) openRegular(r *os.Root, name string, fi fs.FileInfo) (*os.File, error) {
	f, err := platform.OpenRegularIn(r, name)
	if platform.IsRootEscape(err) {
		return nil, outside(r, name)
	}
	if err != nil || t.opened == nil {
		return f, err
	}
	if now, err := f.Stat(); err != nil || !os.SameFile(now, fi) {
		f.Close()
		return nil, outside(r, name)
	}
	return f, nil
}

// outside is the ErrPath of name, relative to r's folder, that leads
// outside it.
func outside(r *os.Root, name string) error {
	return fmt.Errorf("%w: %q leads outside the folder", ErrPath, filepath.Join(r.Name(), name))
}

// resolvedParent is resolved for the folder of rel, with rel's last
// component kept as it is (the file to write may not exist yet, and a link
// in its place is not followed).
func (t target) resolvedParent(rel string) (string, bool) {
	dir, base := filepath.Split(rel)
	if dir == "" {
		return "", false
	}
	d, ok := t.resolved(dir)
	if !ok {
		return "", false
	}
	return filepath.Join(d, base), true
}

// within is path (absolute, as the client sends it) relative to root, by
// its text: cleaned, it must be root or start with root and a separator.
// It is compared with root as the core holds it and, when that fails, with
// root's canonical form (on macOS /var is /private/var, and a client may
// send either).
func within(root, path string) (string, error) {
	if path == "" || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: %q is not an absolute path", ErrPath, path)
	}
	p := filepath.Clean(path)
	if rel, ok := under(root, p); ok {
		return rel, nil
	}
	if canon, err := filepath.EvalSymlinks(root); err == nil && canon != root {
		if rel, ok := under(canon, p); ok {
			return rel, nil
		}
	}
	return "", fmt.Errorf("%w: %q", ErrPath, path)
}

// under is p relative to root when p is root or inside it (both clean and
// absolute).
func under(root, p string) (string, bool) {
	if p == root {
		return ".", true
	}
	prefix := root
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	if rest, ok := strings.CutPrefix(p, prefix); ok && rest != "" {
		return rest, true
	}
	return "", false
}
