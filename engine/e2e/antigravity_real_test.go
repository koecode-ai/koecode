// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && acp_real && darwin

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/realtests"
	"koecode.ai/engine/internal/wire/koewire"
)

// Three prompts on an already signed-in Mac. Both serve processes use
// the same temporary data, engine home and private socket.
func TestE2EAntigravityRestart(t *testing.T) {
	budget := realtests.Start(t)
	e := newEngine(t, script.Script{})
	work := prepareAntigravity(t, e, "")
	e.start(t)
	dial := func() *client.Conn {
		c, err := client.Dial(koewirectx(t), client.Options{Socket: e.sock, DeviceName: "e2e", AppVersion: "e2e"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	c := dial()
	proj := call(t, c, koewire.RPCProjectCreate, &koewire.ProjectCreateParams{Name: "Antigravity restart", RootDirectory: work}).Project
	call(t, c, koewire.RPCFolderTrustSet, &koewire.FolderTrustSetParams{Path: work, Trusted: true})

	// Register the ACP command directly so the test cannot open a terminal.
	agent := call(t, c, koewire.RPCAgentsAdd, &koewire.AgentsAddParams{Name: "Antigravity ACP", Command: filepath.Join(e.home, "agy"), Args: []string{"acp"}}).Agent
	mode := koewire.PermissionModeDefault
	s := call(t, c, koewire.RPCSessionCreate, &koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptr("agy"), Agent: &agent.ID, PermissionMode: &mode, Model: ptr("gemini-4-hydrogen")}).Session
	show := func() koewire.Session {
		for _, item := range call(t, c, koewire.RPCSessionList, nil).Sessions {
			if item.ID == s.ID {
				return item
			}
		}
		t.Fatal("session missing")
		return koewire.Session{}
	}
	e.waitState(t, s.ID, "ready")
	var x koewire.Session
	turn := func(prompt string, cancel bool) {
		budget.Prompt(t)
		if code, _, _ := e.client(t, "send", s.ID, prompt); code != 0 {
			t.Fatal("send")
		}
		deadline := time.Now().Add(75 * time.Second)
		active := false
		for time.Now().Before(deadline) {
			time.Sleep(250 * time.Millisecond)
			x = show()
			if pp := x.PendingPermission; pp != nil {
				t.Log("permission or question received")
				active = true
				if pp.Question != nil {
					if code, _, _ := e.client(t, "answer", s.ID, "1"); code != 0 {
						t.Fatal("answer")
					}
				} else if pp.Tool == "MCP Tool list_tasks" {
					if code, _, _ := e.client(t, "permission", s.ID, "allow"); code != 0 {
						t.Fatal("allow")
					}
				} else {
					if code, _, _ := e.client(t, "permission", s.ID, "deny"); code != 0 {
						t.Fatal("deny")
					}
				}
			} else if sessionState(x) == "working" {
				active = true
				if cancel {
					time.Sleep(time.Second)
					if code, _, _ := e.client(t, "cancel", s.ID); code != 0 {
						t.Fatal("cancel")
					}
					cancel = false
				}
			} else if active && sessionState(x) == "ready" {
				if cancel {
					t.Fatal("turn ended before cancellation")
				}
				return
			}
		}
		t.Fatal("timeout", sessionState(x))
	}
	turn("Ask red or blue using your question tool. After my answer reply OK.", false)
	if x.Usage == nil || client.Deref(x.Model) != "gemini-4-hydrogen" {
		t.Error("missing usage or selected model")
	}
	id := client.Deref(x.AgentSessionID)
	if id == "" {
		t.Fatal("missing conversation")
	}
	if e.stop(t) != 0 {
		t.Fatal("stop")
	}
	e.start(t)
	c = dial()
	e.waitState(t, s.ID, "ready")
	x = show()
	if client.Deref(x.AgentSessionID) != id || x.PermissionMode == nil || *x.PermissionMode != mode {
		t.Errorf("resume id equal %v mode %v", client.Deref(x.AgentSessionID) == id, x.PermissionMode != nil && *x.PermissionMode == mode)
	}
	turn("Call koecode list_tasks once and reply only OK.", false)
	turn("Count to 100 slowly.", true)
	h := clientJSON[koewire.ChatHistoryResult](t, e, "history", s.ID)
	read, reply := false, false
	for _, it := range h.Items {
		if it.Assistant != nil && strings.Contains(it.Assistant.Text, "OK") {
			reply = true
		}
		if it.Tool != nil && it.Tool.Name == "MCP Tool list_tasks" && it.Tool.State == koewire.ChatToolStateSucceeded {
			read = true
		}
	}
	if !read {
		t.Error("missing successful list_tasks call")
	}
	if !reply {
		t.Error("missing reply")
	}
}

func prepareAntigravity(t *testing.T, e *engine, guard string) string {
	t.Helper()
	exe, err := exec.LookPath("agy")
	if err != nil {
		t.Skip("Antigravity CLI unavailable")
	}

	work, err := filepath.EvalSymlinks(e.cwd)
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := "#!/bin/sh\n" + guard + "export HOME=" + shellQuote(home) + "\nexec " + shellQuote(exe) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(e.home, "agy"), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}

	return work
}

// A scripted project session defines one step. The only real worker
// must close it over MCP, including the handoff the engine validates.
func TestE2EAntigravityPlan(t *testing.T) {
	budget := realtests.Start(t)
	const model = "gemini-4-hydrogen"
	var lock string
	runWorkerPlan(t, "user-antigravity-acp", model, func(e *engine) {
		// Bound real spending to one launch, including a possible delivery reminder.
		lock = filepath.Join(e.home, "worker")
		guard := "if test -f " + shellQuote(lock) + "; then mkdir " + shellQuote(lock+".started") + " || exit 1; fi\n"
		prepareAntigravity(t, e, guard)
	}, func(e *engine, c *client.Conn, project string) {
		agent := call(t, c, koewire.RPCAgentsAdd, &koewire.AgentsAddParams{Name: "Antigravity ACP", Command: filepath.Join(e.home, "agy"), Args: []string{"acp"}}).Agent
		if agent.ID != "user-antigravity-acp" {
			t.Fatal("unexpected id", agent.ID)
		}
		discovery := call(t, c, koewire.RPCSessionCreate, &koewire.SessionCreateParams{ProjectID: project, Name: ptr("discover"), Agent: &agent.ID, Model: ptr(model)}).Session
		e.waitState(t, discovery.ID, "ready")
		if err := os.WriteFile(lock, nil, 0600); err != nil {
			t.Fatal(err)
		}
		// The engine owns the job and can request one delivery reminder.
		// Reserve both turns before the scripted owner starts it.
		budget.Prompt(t)
		budget.Prompt(t)
	})
}
