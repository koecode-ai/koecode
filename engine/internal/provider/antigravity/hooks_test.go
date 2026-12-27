// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package antigravity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/provider/tuihooks"
)

const id = "10000000-0000-4000-8000-000000000001"

func TestAgyTranscript(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	dir := filepath.Join(root, id)
	logs := filepath.Join(dir, ".system_generated", "logs")
	if err := os.MkdirAll(logs, 0700); err != nil {
		t.Fatal(err)
	}
	h := hook{ConversationID: id, ArtifactDirectoryPath: dir, TranscriptPath: filepath.Join(logs, "transcript_full.jsonl")}
	path := filepath.Join(logs, "transcript.jsonl")
	if err := os.WriteFile(path, []byte("{\"step_index\":3}\n{\"step_index\":4}"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := newBrain(root).transcript(h)
	if err != nil || got != path {
		t.Fatal(got, err)
	}
	var indices []int
	w := tuihooks.ReplayLog(path, parse, func(s step) { indices = append(indices, s.Index) })
	w.Finish()
	if len(indices) != 1 || indices[0] != 3 {
		t.Fatal(indices)
	}
	h.TranscriptPath = path
	if _, err = newBrain(root).transcript(h); err == nil {
		t.Fatal("accepted wrong hook path")
	}
}
func TestAgyInvocation(t *testing.T) {
	h := hook{ConversationID: id, RootConversationID: id, HookEventName: "PreInvocation", InitialNumSteps: 3, LastUserInput: "hello"}
	for i, name := range []string{"UserPromptSubmit", "PreInvocation"} {
		h.InvocationNum = i
		b, _ := json.Marshal(h)
		ev, err := decode(b)
		if err != nil || ev.HookEventName != name {
			t.Fatal(ev, err)
		}
	}
}

func TestAgyLinkedGemini(t *testing.T) {
	home := t.TempDir()
	target, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(target, filepath.Join(home, ".gemini")); err != nil {
		t.Fatal(err)
	}

	root := filepath.Join(home, ".gemini", "antigravity-cli", "brain")
	dir := filepath.Join(root, id)
	logs := filepath.Join(dir, ".system_generated", "logs")
	if err = os.MkdirAll(logs, 0700); err != nil {
		t.Fatal(err)
	}
	h := hook{ConversationID: id, ArtifactDirectoryPath: dir, TranscriptPath: filepath.Join(logs, "transcript_full.jsonl")}
	path := filepath.Join(logs, "transcript.jsonl")
	if err = os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(path)
	got, err := newBrain(root).transcript(h)
	if err != nil || got != real {
		t.Fatal(got, err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(home, "elsewhere")
	if err = os.WriteFile(other, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if _, err = newBrain(root).transcript(h); err == nil {
		t.Fatal("accepted redirected log")
	}
}
