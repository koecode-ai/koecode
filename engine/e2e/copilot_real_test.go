// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && copilot && darwin

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// No prompts on an already signed-in Mac. Both serve processes use
// the same temporary data, Copilot home and private socket.
func TestE2ECopilotRestart(t *testing.T) {
	exe, err := exec.LookPath("copilot")
	if err != nil {
		t.Skip("Copilot CLI unavailable")
	}
	e := newEngine(t, script.Script{})
	dir := filepath.Join(e.home, ".copilot")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	work, err := filepath.EvalSymlinks(e.cwd)
	if err != nil {
		t.Fatal(err)
	}
	e.extraEnv = append(e.extraEnv, "COPILOT_HOME="+dir, "COPILOT_AUTO_UPDATE=false")
	// Only Copilot needs the existing sign-in. Its settings and sessions
	// stay under the temporary COPILOT_HOME.
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := "#!/bin/sh\nexport HOME=" + shellQuote(home) + " COPILOT_HOME=" + shellQuote(dir) + "\nexec " + shellQuote(exe) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(e.home, "copilot"), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	profile := "export PATH=" + shellQuote(e.home) + ":" + shellQuote(binDir) + ":$PATH\n"
	if err := os.WriteFile(filepath.Join(e.home, ".profile"), []byte(profile), 0600); err != nil {
		t.Fatal(err)
	}
	conversation := recordedCopilotSession(t, dir)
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
	proj := call(t, c, koewire.RPCProjectCreate, &koewire.ProjectCreateParams{Name: "Copilot restart", RootDirectory: work}).Project
	call(t, c, koewire.RPCFolderTrustSet, &koewire.FolderTrustSetParams{Path: work, Trusted: true})
	mode := koewire.PermissionModePlan
	s := call(t, c, koewire.RPCSessionCreate, &koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptr("restart"), Agent: ptr("copilot"), PermissionMode: &mode, ResumeAgentSessionID: &conversation}).Session
	checkConversation := func() {
		e.waitState(t, s.ID, "ready")
		var got koewire.Session
		for _, session := range call(t, c, koewire.RPCSessionList, nil).Sessions {
			if session.ID == s.ID {
				got = session
			}
		}
		if client.Deref(got.Agent) != "copilot" || got.PermissionMode == nil || *got.PermissionMode != mode || got.PermissionModeSaved == nil || !*got.PermissionModeSaved {
			t.Fatalf("agent %q mode %v saved %v", client.Deref(got.Agent), got.PermissionMode != nil, got.PermissionModeSaved != nil)
		}
		if client.Deref(got.AgentSessionID) != conversation {
			t.Fatal("Copilot did not load the recorded session")
		}
		h := historyText(clientJSON[koewire.ChatHistoryResult](t, e, "history", s.ID))
		if !strings.Contains(h, "user:first") || !strings.Contains(h, "assistant:Done.") {
			t.Fatalf("missing recorded exchange (%d bytes)", len(h))
		}
	}
	checkConversation()
	if code := e.stop(t); code != 0 {
		t.Fatal("serve exit", code)
	}

	e.start(t)
	c = dial()
	checkConversation()
}

// Restore the identifiers and timestamps stripped by the terminal
// recorder. The real CLI reads its own transcript in both processes.
func recordedCopilotSession(t *testing.T, home string) string {
	t.Helper()
	b, err := os.ReadFile("../internal/testutil/fakecopilot/recordings/resume.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Logs map[string][]struct {
			Type string
			Data map[string]any
		}
	}
	if err := json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}
	for session, events := range fixture.Logs {
		dir := filepath.Join(home, "session-state", session)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, "events.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var parent any
		for i, ev := range events {
			if ev.Type == "session.start" {
				ev.Data["sessionId"] = session
				ev.Data["version"] = 1
				ev.Data["producer"] = "copilot-agent"
				ev.Data["startTime"] = time.Now().UTC().Add(-time.Minute)
			}
			if ev.Type == "assistant.message" {
				ev.Data["messageId"] = ids.UUID()
			}
			if ev.Type == "assistant.turn_start" || ev.Type == "assistant.turn_end" {
				ev.Data["turnId"] = "0"
			}
			id := ids.UUID()
			if err := json.NewEncoder(f).Encode(map[string]any{"id": id, "parentId": parent, "timestamp": time.Now().UTC().Add(time.Duration(i-len(events)) * time.Second), "type": ev.Type, "data": ev.Data}); err != nil {
				t.Fatal(err)
			}
			parent = id
		}
		return session
	}
	t.Fatal("missing recorded session")
	return ""
}
