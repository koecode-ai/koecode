// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/realtests"
)

// TestRealClaudeReportsFolderTrust starts the real CLI in a new folder, in
// a terminal of the engine's that speaks the Program Status Protocol, and
// fails when the CLI stops asking for the protocol, stops reporting the
// folder-trust dialog (blocked, kind permission, «trust this folder»), or
// changes the dialog's phrases that a CLI which does not report is read by
// (dialogs.go). The dialog is left unanswered and the CLI stopped: no
// model request, nothing trusted. It is a real test
// (realtests.Tests). Raising the CLI's version
// records testdata/programstatus and testdata/interrupt again
// (session.TestRecordClaudeCancels).
func TestRealClaudeReportsFolderTrust(t *testing.T) {
	realtests.Start(t)
	exe, err := exec.LookPath(DefaultExecutable)
	if err != nil {
		t.Fatal(err)
	}
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// The root of a git repository the CLI has not seen.
	if err := exec.Command("git", "init", "-q", project).Run(); err != nil {
		t.Skip("git init: ", err)
	}
	var (
		mu      sync.Mutex
		reports []term.ProgramStatus
	)
	spec := cliCommand("", []string{exe}, term.AfterProfile{}, project, nil)
	spec.Label, spec.Cols, spec.Rows, spec.Grace = "real-claude", 120, 40, 2*time.Second
	spec.ProgramStatus = func(r term.ProgramStatus) {
		mu.Lock()
		reports = append(reports, r)
		mu.Unlock()
	}
	agent, err := term.StartTerminal(term.SlotAgent, spec, term.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })

	trust := term.ProgramStatus{State: term.StatusBlocked, Kind: "permission", App: claudeApp, Msg: "trust this folder"}
	testutil.Eventually(t, "the folder-trust dialog's report", 30*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range reports {
			if r == trust {
				return true
			}
		}
		return false
	})
	mu.Lock()
	probed := len(reports) > 0 && reports[0].Probe
	mu.Unlock()
	if !probed {
		t.Fatalf("the CLI reported before asking for the protocol: %+v", reports)
	}
	testutil.Eventually(t, "the folder-trust dialog's phrases", 10*time.Second, func() bool {
		text := terminalPlainText(agent.Scrollback())
		return strings.Contains(text, dialogFooter) && strings.Contains(text, folderTrustMarkers[0]) && strings.Contains(text, folderTrustMarkers[1])
	})
	if d := detectDialog(agent.Scrollback(), true); d != provider.DialogFolderTrust {
		t.Fatalf("the screen reads as dialog %v", d)
	}
}
