// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fswatch

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// stamp is what polling compares of one path.
type stamp struct {
	exists bool
	mtime  int64
	size   int64
	ino    uint64
}

func stampOf(p string) stamp {
	fi, err := os.Lstat(p)
	if err != nil {
		return stamp{}
	}
	return stamp{exists: true, mtime: fi.ModTime().UnixNano(), size: fi.Size(), ino: inode(p, fi)}
}

// poller is the polling backend: one goroutine for the whole Watcher that
// compares, every interval, the Spec.Poll of each polling Watch. It runs
// no process and opens no descriptor that outlives a stat.
type poller struct {
	interval time.Duration

	mu      sync.Mutex
	watches map[*Watch]map[string]stamp
	stop    chan struct{}
	done    chan struct{}
}

func newPoller(interval time.Duration) *poller {
	return &poller{interval: interval, watches: map[*Watch]map[string]stamp{}}
}

// add takes wt's baseline and polls it from now on. A closed wt is not
// added, so a Close that raced with the switch to polling leaves nothing.
func (p *poller) add(wt *Watch) {
	base := snapshot(wt)
	p.mu.Lock()
	defer p.mu.Unlock()
	if wt.isClosed() {
		return
	}
	p.watches[wt] = base
	if p.stop == nil {
		p.stop = make(chan struct{})
		p.done = make(chan struct{})
		go p.loop(p.stop, p.done)
	}
}

func (p *poller) remove(wt *Watch) {
	p.mu.Lock()
	delete(p.watches, wt)
	p.mu.Unlock()
}

// close stops the goroutine and waits for it.
func (p *poller) close() {
	p.mu.Lock()
	stop, done := p.stop, p.done
	p.stop, p.done = nil, nil
	p.watches = map[*Watch]map[string]stamp{}
	p.mu.Unlock()
	if stop != nil {
		close(stop)
		<-done
	}
}

func (p *poller) loop(stop, done chan struct{}) {
	defer close(done)
	t := time.NewTicker(p.interval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		p.mu.Lock()
		watches := make([]*Watch, 0, len(p.watches))
		for wt := range p.watches {
			watches = append(watches, wt)
		}
		p.mu.Unlock()
		for _, wt := range watches {
			p.check(wt)
		}
	}
}

// check compares wt with its previous snapshot and emits each path that
// appeared, disappeared or changed.
func (p *poller) check(wt *Watch) {
	cur := snapshot(wt)
	p.mu.Lock()
	prev, ok := p.watches[wt]
	if ok {
		p.watches[wt] = cur
	}
	p.mu.Unlock()
	if !ok {
		return
	}
	for path, s := range cur {
		if prev[path] != s {
			wt.emit(Event{Path: path})
		}
	}
	for path := range prev {
		if _, ok := cur[path]; !ok {
			wt.emit(Event{Path: path})
		}
	}
}

// snapshot stats Spec.Poll; a folder adds its sub-folders, minus the
// skipped ones. Spec.Files count only as themselves.
func snapshot(wt *Watch) map[string]stamp {
	out := make(map[string]stamp, len(wt.spec.Poll)+len(wt.spec.Files))
	for _, f := range wt.spec.Files {
		f = filepath.Clean(f)
		out[f] = stampOf(f)
	}
	for _, p := range wt.spec.Poll {
		p = filepath.Clean(p)
		s := stampOf(p)
		out[p] = s
		if !s.exists || !isDir(p) {
			continue
		}
		_ = filepath.WalkDir(p, func(sub string, d fs.DirEntry, err error) error {
			if err != nil || sub == p || !d.IsDir() {
				return nil
			}
			if wt.skip(sub) {
				return filepath.SkipDir
			}
			out[sub] = stampOf(sub)
			return nil
		})
	}
	return out
}
