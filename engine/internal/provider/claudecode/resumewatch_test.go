// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/hooktest"
)

// A resumed conversation's transcript is watched from the moment the session
// opens, before the agent runs: a prompt typed as soon as the CLI takes
// input, and its reply, can be written before the engine handles the
// SessionStart hook, and a watch started there would never read them.
func TestResumedTranscriptLinesBeforeSessionStartAreRead(t *testing.T) {
	home, state, cwd := t.TempDir(), t.TempDir(), t.TempDir()
	p := New(Options{Home: home, Shell: "/bin/sh", Executable: runnableCLI(t)})
	defer p.Close()
	tp := TranscriptPath(home, cwd, "abc")
	if err := os.MkdirAll(filepath.Dir(tp), 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := fmt.Sprintf(`{"type":"user","uuid":"u1","timestamp":%q,"message":{"role":"user","content":"hola"}}`+"\n"+
		`{"type":"assistant","uuid":"a1","parentUuid":"u1","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"vale"}]}}`+"\n",
		now.Add(-time.Hour).Format(time.RFC3339Nano), now.Add(-time.Hour).Format(time.RFC3339Nano))
	if err := os.WriteFile(tp, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := p.Open(context.Background(), provider.SessionConfig{SessionID: "S1", Cwd: cwd, AgentSessionID: "abc", StateDir: state}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if argv := launchArgv(t, s.Launch()); !hasArgs(argv, "--resume", "abc") {
		t.Fatalf("not resumed: %q", argv)
	}

	// The CLI writes the new turn before the engine handles its SessionStart.
	f, err := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Format(time.RFC3339Nano)
	fmt.Fprintf(f, `{"type":"user","uuid":"u2","timestamp":%q,"message":{"role":"user","content":"otra"}}`+"\n", at)
	fmt.Fprintf(f, `{"type":"assistant","uuid":"a2","parentUuid":"u2","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"otra vez"}]}}`+"\n", at)
	f.Close()

	data, err := os.ReadFile(SettingsPath(state, "S1"))
	if err != nil {
		t.Fatal(err)
	}
	url := string(data[strings.Index(string(data), "http://"):])
	url = url[:strings.IndexByte(url, '"')]
	hooktest.Post(t, url, hooktest.Hook("SessionStart", "abc", "source", "resume", "transcript_path", tp))
	hooktest.Post(t, url, hooktest.Hook("Stop", "abc"))

	// The Stop reads the transcript up to date before the end of the turn.
	ctx := testutil.Context(t, 10*time.Second)
	var replies []string
	for {
		select {
		case ev := <-s.Events():
			switch ev.Kind {
			case provider.EvResponse:
				replies = append(replies, ev.Text)
			case provider.EvProcessingFinished:
				if len(replies) != 1 || replies[0] != "otra vez" {
					t.Fatalf("replies before the end of the turn %q, want [otra vez]", replies)
				}
				return
			}
		case <-ctx.Done():
			t.Fatalf("no end of turn; replies %q", replies)
		}
	}
}
