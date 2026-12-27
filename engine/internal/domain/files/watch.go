// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

// files.watch and files.unwatch, and files.changed when a watched file
// changes. The counts, the observers and the grouping are internal/watch's.
//
// A watch reaches what files.read reaches: the path goes through the same
// barrier (resolve, stat) before anything is observed, and again after each
// change, before it is told. What is observed is the file's name in its
// folder, so one replaced by a rename is still seen, and every link on the
// way to it, which may be pointed elsewhere.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/fswatch"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/watch"
	"koecode.ai/engine/internal/wire/koewire"
)

// maxWatches is how many files a connection may watch at a time: more than
// the open tabs of a person, and few for the system.
const maxWatches = 64

// errUnwatchable: there is no file to watch at the path (not_found).
var errUnwatchable = fmt.Errorf("%w, or it is not a file", ErrNotFound)

// watch is files.watch: one more count of (connection, scope, path). It
// answers once the file is being watched, so that a read made after the
// answer misses no change.
func (s *service) watch(c rpc.Call, p *koewire.FilesWatchParams) (*koewire.FilesWatchResult, error) {
	sc, err := workspace.Resolve(s.deps.Resolver, p.SessionID, p.ProjectID)
	if err != nil {
		return nil, err
	}
	paths, err := s.watchedPaths(sc, p.Path)
	if err != nil {
		return nil, err
	}
	o, err := s.watches.Watch(c, sc, p.Path, watchKey(sc, p.Path), func() (watch.Target, error) {
		return watch.Target{Spec: fswatch.Spec{Files: paths}, Renew: func() (fswatch.Spec, bool, error) {
			now, err := s.watchedPaths(sc, p.Path)
			if errors.Is(err, errUnwatchable) {
				if now == nil {
					return fswatch.Spec{}, false, nil // it may come back
				}
				err = nil // a folder now: the way to it may change again
			}
			if err != nil || slices.Equal(now, paths) {
				return fswatch.Spec{}, false, err
			}
			paths = now
			return fswatch.Spec{Files: paths}, true, nil
		}}, nil
	})
	if err != nil {
		return nil, err
	}
	select {
	case <-o.Ready():
	case <-c.Ctx.Done():
	}
	return &koewire.FilesWatchResult{}, nil
}

// unwatch is files.unwatch: one count less. Without a watch it does nothing;
// a file that is no longer reached is still released.
func (s *service) unwatch(c rpc.Call, p *koewire.FilesUnwatchParams) (*koewire.FilesUnwatchResult, error) {
	sc, err := workspace.Resolve(s.deps.Resolver, p.SessionID, p.ProjectID)
	if err != nil {
		return nil, err
	}
	s.watches.Unwatch(c, sc, p.Path, watchKey(sc, p.Path))
	return &koewire.FilesUnwatchResult{}, nil
}

// watchKey names the observer of a file. Each scope has its own: what one
// reaches through a link another may not.
func watchKey(sc workspace.Scope, path string) string {
	id := sc.SessionID
	if id == "" {
		id = sc.ProjectID
	}
	return id + "\x00" + filepath.Clean(path)
}

// tellChanged sends files.changed to the connections that watch the file,
// and to no other. Each send waits for room on its own: a slow connection
// (which the transport ends) holds up neither the others nor the watch.
func tellChanged(ch watch.Change) {
	ev := &koewire.FilesChanged{Path: ch.Name}
	if ch.Ended {
		ev.Ended = &ch.Ended
	}
	if ch.Scope.SessionID != "" {
		ev.SessionID = &ch.Scope.SessionID
	} else {
		ev.ProjectID = &ch.Scope.ProjectID
	}
	for _, conn := range ch.Conns {
		go func() { _ = conn.Send(conn.Context(), ev) }()
	}
}

// watchedPaths is what to observe for the file at path in sc, all of it
// inside the folder: every link on the way to it and the file itself, whose
// folder must exist (else errUnwatchable, and so is a folder). A path files.read
// refuses is ErrPath.
func (s *service) watchedPaths(sc workspace.Scope, path string) ([]string, error) {
	var sessionID, projectID *string
	if sc.SessionID != "" {
		sessionID = &sc.SessionID
	} else {
		projectID = &sc.ProjectID
	}
	t, err := s.resolve(sessionID, projectID, path)
	if err != nil {
		return nil, err
	}
	r, ok := t.open()
	if !ok {
		if t.opened != nil { // its folder is another one: the file is out of reach
			return nil, fmt.Errorf("%w: %q", ErrPath, path)
		}
		return nil, fmt.Errorf("%w: %q", errUnwatchable, path)
	}
	defer r.Close()
	if t.opened == nil {
		return t.wayTo(path)
	}
	_, fi, err := t.stat(r) // its folder is resolved, and it is no link
	if errors.Is(err, ErrPath) {
		return nil, err
	}
	if err == nil && fi.IsDir() {
		return nil, fmt.Errorf("%w: %q", errUnwatchable, path)
	}
	return []string{filepath.Join(t.root, t.rel)}, nil
}

// maxLinks is how many links wayTo follows, as the systems do (Linux 40,
// macOS 32): one that leads to itself has no end.
const maxLinks = 40

// wayTo is the links on the way to t's file, one by one, and then the file,
// each by its real folder. Where a link leads need not exist: it is watched
// too, until it does. A way that ends outside t's folder is ErrPath, there or
// not; one that only passes outside is not, and nothing outside is watched. A
// folder is errUnwatchable, with the way to it.
func (t target) wayTo(path string) ([]string, error) {
	canon, err := filepath.EvalSymlinks(t.root)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", errUnwatchable, path)
	}
	sep := string(filepath.Separator)
	var way []string
	at, names, links, folder := canon, strings.Split(t.rel, sep), 0, true
	for len(names) > 0 {
		name := names[0]
		names = names[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			at, folder = filepath.Dir(at), true
			continue
		}
		next := filepath.Join(at, name)
		fi, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) && (links > 0 || len(names) == 0) {
			// The names left lead nowhere either, the first ".." at the latest.
			if up := slices.Index(names, ".."); up >= 0 {
				names = names[:up]
			}
			at, folder = filepath.Join(append([]string{next}, names...)...), false
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %q", errUnwatchable, path)
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			at, folder = next, fi.IsDir()
			continue
		}
		if links++; links > maxLinks {
			return nil, fmt.Errorf("%w: %q", errUnwatchable, path)
		}
		to, err := os.Readlink(next)
		if err != nil {
			return nil, fmt.Errorf("%w: %q", errUnwatchable, path)
		}
		if _, ok := under(canon, next); ok {
			way = append(way, next)
		}
		if vol := filepath.VolumeName(to); vol != "" || strings.HasPrefix(to, sep) {
			if vol == "" {
				vol = filepath.VolumeName(at)
			}
			at, folder = vol+sep, true
			to = strings.TrimPrefix(to, vol)
		}
		names = append(strings.Split(filepath.FromSlash(to), sep), names...)
	}
	// No link is left in it, but Windows may spell it another way.
	if real, err := filepath.EvalSymlinks(at); err == nil {
		at = real
	}
	if _, ok := under(canon, at); !ok {
		return nil, fmt.Errorf("%w: %q", ErrPath, path)
	}
	if way = append(way, at); folder {
		return way, fmt.Errorf("%w: %q", errUnwatchable, path)
	}
	return way, nil
}
