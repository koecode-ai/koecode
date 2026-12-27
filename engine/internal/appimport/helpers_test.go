// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/testutil/busrec"
	"koecode.ai/engine/internal/wire/koewire"
)

// clock moves one second each time it is read.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Second)
	return c.t
}

// taskFixture is an engine task store and the import into it.
type taskFixture struct {
	dir   string
	pub   *busrec.Recorder
	clock *clock
	s     *tasks.Store
}

func newTaskFixture(t *testing.T) *taskFixture {
	t.Helper()
	f := &taskFixture{dir: filepath.Join(t.TempDir(), tasks.DirName), pub: &busrec.Recorder{}, clock: &clock{t: time.UnixMilli(1_700_000_000_000)}}
	f.reopen(t)
	return f
}

// reopen opens the store again on the same folder (an engine restart).
func (f *taskFixture) reopen(t *testing.T) {
	t.Helper()
	s, err := tasks.Open(tasks.Config{Dir: f.dir, Publisher: f.pub, Now: f.clock.now})
	if err != nil {
		t.Fatal(err)
	}
	f.s = s
}

func (f *taskFixture) imp() appimport.Tasks {
	return appimport.Tasks{Store: f.s, Now: f.clock.now}
}

func (f *taskFixture) list(t *testing.T, sc tasks.Scope) []koewire.Task {
	t.Helper()
	list, _, err := f.s.List(sc, tasks.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
