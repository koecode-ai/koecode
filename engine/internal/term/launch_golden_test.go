// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/launchrec"
)

// A session's terminal is the user's login shell with no line: it keeps
// getting the same call and environment in its PTY (launchrec).
func TestLaunchGoldenSessionShell(t *testing.T) {
	needsSh(t)
	r := launchrec.New(t)
	launchrec.FixedEnv(t, "SHELL="+r.Shell, "TERM=dumb")
	dir := t.TempDir()
	spec := LoginShell("", "")
	spec.Dir, spec.Env = dir, []string{"SESSION_ENV=1"}
	p, err := Start(spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	select {
	case <-p.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the recording shell did not end")
	}
	r.Check(t, "session-shell", r.Result(t, false), map[string]string{dir: "$DIR"})
}
