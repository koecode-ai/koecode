// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"koecode.ai/engine/internal/domain/workspace"
)

// Opened are the files outside a session's folder that its agent opened for
// the user (open_file): files.read, files.read_range and files.write reach
// each of them, for that session only, as they reach a file of its folder.
// Nothing else outside the folder is reached: not the file's folder, nor its
// neighbours, nor another file that takes its place through a link.
//
// Only the agent's tool adds to them (Open); no client call does. They live
// in memory, until the session is deleted (Forget) or the engine stops.
type Opened struct {
	resolver workspace.Resolver

	mu sync.Mutex
	// files are, by session id (lower case), the opened paths with the
	// identity of the folder each one is in.
	files map[string]map[string]fs.FileInfo
}

// NewOpened is an empty Opened for the sessions r finds.
func NewOpened(r workspace.Resolver) *Opened {
	return &Opened{resolver: r, files: map[string]map[string]fs.FileInfo{}}
}

// Open checks that the file at path (absolute) can be read and returns the
// path the session's clients open it by: path itself inside the session's
// folder; outside it, the file's real path, with every link resolved, which
// is from now on within the session's reach.
func (o *Opened) Open(sessionID, path string) (string, error) {
	sc, err := workspace.Resolve(o.resolver, &sessionID, nil)
	if err != nil {
		return "", err
	}
	if rel, err := within(sc.Root, path); err == nil {
		t := target{root: sc.Root, rel: rel}
		inside, err := t.readable()
		if inside {
			return path, err
		}
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	dir, name := filepath.Split(real)
	t := target{root: filepath.Clean(dir), rel: name}
	if t.opened, err = folderIdentity(t.root); err != nil {
		return "", err
	}
	if _, err := t.readable(); err != nil {
		return "", err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.files[sc.SessionID] == nil {
		o.files[sc.SessionID] = map[string]fs.FileInfo{}
	}
	o.files[sc.SessionID][real] = t.opened
	return real, nil
}

// Forget drops the files opened for a session: it was deleted.
func (o *Opened) Forget(sessionID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.files, strings.ToLower(sessionID))
}

// target is the opened file at path for the session; ok is false when its
// agent did not open exactly that one (or the call named no session).
func (o *Opened) target(sessionID, path string) (target, bool) {
	if o == nil || sessionID == "" {
		return target{}, false
	}
	path = filepath.Clean(path)
	o.mu.Lock()
	defer o.mu.Unlock()
	folder, ok := o.files[sessionID][path]
	if !ok {
		return target{}, false
	}
	return target{root: filepath.Dir(path), rel: filepath.Base(path), opened: folder}, true
}

// folderIdentity is what tells the folder at dir from another one put in its
// place, by the system's file identity (os.SameFile).
func folderIdentity(dir string) (fs.FileInfo, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return r.Stat(".")
}

// readable opens t's file as a read does and closes it. inside is false when
// t leads outside its folder.
func (t target) readable() (inside bool, err error) {
	r, ok := t.open()
	if !ok {
		return true, fmt.Errorf("cannot open the folder %s", t.root)
	}
	defer r.Close()
	rel, fi, err := t.stat(r)
	if err == nil {
		var f *os.File
		if f, err = t.openRegular(r, rel, fi); err == nil {
			f.Close()
		}
	}
	return !errors.Is(err, ErrPath), err
}
