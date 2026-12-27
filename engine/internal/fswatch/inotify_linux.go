// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package fswatch

import (
	"errors"

	"github.com/fsnotify/fsnotify"
)

// newSystemBackend is the tree backend over one inotify instance, opened
// with the first Watch: one instance per repo would exhaust
// max_user_instances (128 by default, shared with editors).
func newSystemBackend(w *Watcher) backend {
	return newTree(w, openInotify)
}

// inotifyBuffer is the Events buffer: a burst (a checkout, a build) waits
// there instead of overflowing the kernel queue.
const inotifyBuffer = 1024

// inotifyKernel adapts fsnotify to the kernel interface.
type inotifyKernel struct {
	fw     *fsnotify.Watcher
	events chan kevent
	errs   chan error
}

func openInotify() (kernel, error) {
	fw, err := fsnotify.NewBufferedWatcher(inotifyBuffer)
	if err != nil {
		return nil, err
	}
	k := &inotifyKernel{fw: fw, events: make(chan kevent, inotifyBuffer), errs: make(chan error, 16)}
	go k.pump()
	return k, nil
}

// pump translates fsnotify's events and errors until it is closed.
func (k *inotifyKernel) pump() {
	defer close(k.events)
	defer close(k.errs)
	events, errs := k.fw.Events, k.fw.Errors
	for events != nil || errs != nil {
		select {
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			k.events <- kevent{Path: ev.Name, Op: opOf(ev.Op)}
		case err, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				err = errOverflow
			}
			k.errs <- err
		}
	}
}

func opOf(op fsnotify.Op) kop {
	switch {
	case op.Has(fsnotify.Create):
		return kCreate
	case op.Has(fsnotify.Remove):
		return kRemove
	case op.Has(fsnotify.Rename):
		return kRename
	}
	return kChange
}

// Add returns the raw errno from inotify_add_watch, so ENOSPC matches
// syscall.ENOSPC.
func (k *inotifyKernel) Add(path string) error    { return k.fw.Add(path) }
func (k *inotifyKernel) Remove(path string) error { return k.fw.Remove(path) }
func (k *inotifyKernel) Events() <-chan kevent    { return k.events }
func (k *inotifyKernel) Errors() <-chan error     { return k.errs }
func (k *inotifyKernel) Close() error             { return k.fw.Close() }
