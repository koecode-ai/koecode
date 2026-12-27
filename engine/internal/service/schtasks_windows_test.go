// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/platform"
)

// TestTaskRoundTrip registers the app's task and the headless one, as
// TaskXML writes them, with the Task Scheduler, and reads them back
// through its API: the command is the one written, word for word (what an
// unchanged install compares), and the kind is read from it. The task, in
// the engine's folder under a user's name no one has, is never started:
// its trigger is the user's logon, and its program does not exist.
func TestTaskRoundTrip(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	sys := System{User: fmt.Sprintf("koecode-test-%d", os.Getpid()), SID: u.Uid, ReadTask: platform.ReadScheduledTask}
	m := &schtasks{sys: sys}
	path := m.Path()
	t.Cleanup(func() { _ = exec.Command("schtasks", "/Delete", "/TN", path, "/F").Run() })
	for _, spec := range []Spec{
		{Mode: ModeApp, Binary: `C:\Users\Ana María\AppData\Local\KoeCode\koecode.exe`, Args: []string{"--listen", ":8765", "--data-dir", `C:\Datos con espacio\`, "--socket", `C:\a "b"\engine.sock`}},
		{Mode: ModeHeadless, Binary: `C:\k\koecode.exe`, Args: []string{"--listen", ":18765"}},
	} {
		data, err := TaskXML(spec, sys.SID)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "task.xml")
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("schtasks", "/Create", "/TN", path, "/XML", file, "/F").CombinedOutput(); err != nil {
			t.Fatalf("schtasks /Create: %v: %s", err, out)
		}
		words, ok, err := m.command()
		if !ok || err != nil || !slices.Equal(words, taskCommand(spec)) {
			t.Errorf("%v: command %q, %v, %v; want %q", spec.Mode, words, ok, err, taskCommand(spec))
		}
		if mode, ok, err := m.Installed(); mode != spec.Mode || !ok || err != nil {
			t.Errorf("Installed = %v, %v, %v; want %v", mode, ok, err, spec.Mode)
		}
	}
}
