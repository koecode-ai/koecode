// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build claude_record

package recordings

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
)

// stallPTY stops the CLI's process (SIGSTOP) for hold once the engine typed
// from bytes: a CLI whose event loop does not read for a moment.
type stallPTY struct {
	typedPTY
	pid, from int
	hold      time.Duration
	mu        sync.Mutex
	typed     int
	stalled   bool
}

func (p *stallPTY) WriteWait(ctx context.Context, b []byte) error {
	p.mu.Lock()
	if p.hold > 0 && !p.stalled && p.typed >= p.from {
		p.stalled = true
		_ = syscall.Kill(p.pid, syscall.SIGSTOP)
		time.AfterFunc(p.hold, func() { _ = syscall.Kill(p.pid, syscall.SIGCONT) })
	}
	p.typed += len(b)
	p.mu.Unlock()
	return p.typedPTY.WriteWait(ctx, b)
}

// longPrompt is a prompt of about n bytes: several lines, a numbered list
// and «».
func longPrompt(n int) string {
	s := "[text] Revisa la app «Demo» y corrige lo que se pide:\n\n"
	for i := 1; len(s) < n; i++ {
		s += fmt.Sprintf("%d. El botón «Guardar» de la pantalla %d no responde: explica la causa y añade una prueba.\n", i, i)
	}
	return s + "Al acabar, di qué hiciste (apple/…)."
}

// newlineAt is a prompt with a line break as its byte 1023, where the CLI
// cuts the paste it makes of what it finds unread.
func newlineAt() string {
	s := "[text] Revisa la app «Demo»:\n"
	for i := 1; len(s) < 930; i++ {
		s += fmt.Sprintf("%d. Explica la causa del caso «%d».\n", i, i)
	}
	s += strings.Repeat("x", 1022-len(s)) + "\n"
	return s + "\n- Describe el resultado.\n" + strings.Repeat("- Añade la prueba «que falla».\n", 30) + "Fin."
}

var pastedTags = regexp.MustCompile(`</?pasted_content id="[0-9a-f]{4}">`)

// TestStalledPrompt types a prompt into the real CLI as the engine does
// when it says it started, while the CLI does not read for a moment: the
// CLI takes it whole, once, and the engine knows it by its message id.
func TestStalledPrompt(t *testing.T) {
	bin, err := testutil.ClaudeBinary()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("claude %s", cliVersion(t, bin))
	long := longPrompt(2200)
	const hold = 400 * time.Millisecond
	for _, c := range []struct {
		name, prompt string
		from         int
		hold         time.Duration
	}{
		{"reads", long, 0, 0},
		{"stalled at the start", long, 0, hold},
		{"stalled before the last 900 bytes and the Enter", long, len(long) - 900, hold},
		{"stalled before the last 200 bytes and the Enter", long, len(long) - 200, hold},
		{"short, stalled whole", "[text] Arregla «Demo»:\n1. Prueba el caso.\n2. Di qué hiciste (apple/…).", 0, hold},
		{"a line break where the CLI cuts the paste", newlineAt(), 0, hold},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRecorder(t, bin, Meta{Name: "stalled", Mode: ModeTUI})
			p := claudecode.New(claudecode.Options{Executable: bin, Shell: "/bin/sh", Home: r.home, Env: r.env})
			t.Cleanup(func() { _ = p.Close() })
			rig := providertest.NewRig(t)
			h := &provenance.Host{Registry: provenance.New(0)}
			s, err := rig.Open(p, h, "s1", provider.SessionConfig{Cwd: r.dir, PermissionMode: acceptEdits, KoeCodeMCP: mcpServer(t)})
			if err != nil {
				t.Fatal(err)
			}
			r.session = s
			settings := claudecode.SettingsPath(rig.State, "s1")
			r.tap(settings)
			r.agent = rig.StartAgent(s, "s1", r.dir)
			pty := &stallPTY{typedPTY: typedPTY{r.agent, r}, from: c.from, hold: c.hold}
			s.Attach(pty)
			r.drv = providertest.NewDriver(t, s, r.dir, waitTimeout)
			r.drv.Next(provider.EvStarted)
			if c.hold > 0 {
				out, _ := exec.Command("pgrep", "-f", settings).Output()
				pids := strings.Fields(string(out))
				if len(pids) == 0 {
					t.Fatal("no process of the CLI")
				}
				// The shell that started it, if it stays, comes first.
				pty.pid, _ = strconv.Atoi(pids[len(pids)-1])
				t.Cleanup(func() { _ = syscall.Kill(pty.pid, syscall.SIGCONT) })
			}
			e := h.Registry.Record("s1", c.prompt, provenance.Entry{Origin: provenance.Koe("log"), MessageID: "m1"})
			if err := s.SendPrompt(testutil.Context(t, waitTimeout), provider.Prompt{Text: c.prompt, MessageID: "m1", ID: e.ID, NewTurn: true}); err != nil {
				t.Fatal(err)
			}
			taken := func() (prompts []string) {
				r.mu.Lock()
				defer r.mu.Unlock()
				for _, l := range r.lines {
					if l.Kind == KindHook && l.Hook == "UserPromptSubmit" {
						var b struct{ Prompt string }
						_ = json.Unmarshal(l.Body, &b)
						prompts = append(prompts, b.Prompt)
					}
				}
				return prompts
			}
			for end := time.Now().Add(8 * time.Second); len(taken()) == 0 && time.Now().Before(end); {
				time.Sleep(50 * time.Millisecond)
			}
			r.settle()
			got := taken()
			if len(got) != 1 {
				r.screen("end")
				t.Fatalf("the CLI took %d prompts, want 1; its screen:\n%s", len(got), strings.Join(r.lines[len(r.lines)-1].Rows, "\n"))
			}
			if dump := os.Getenv("STALLED_DUMP"); dump != "" {
				b, _ := json.Marshal(map[string]string{"typed": c.prompt, "prompt": got[0]})
				_ = os.WriteFile(dump, b, 0o600)
			}
			words := func(s string) string { return strings.Join(strings.Fields(pastedTags.ReplaceAllString(s, "\n")), "") }
			if words(got[0]) != words(c.prompt) {
				t.Errorf("the CLI took another text: %q", got[0])
			}
			var ids []string
			for _, ev := range r.drv.All() {
				if ev.Kind == provider.EvPromptSubmitted || ev.Kind == provider.EvPeerMessage {
					ids = append(ids, ev.MessageID)
				}
			}
			if len(ids) != 1 || ids[0] != "m1" {
				t.Errorf("the engine knows the prompt as %q, want m1 (%d pasted blocks)", ids, strings.Count(got[0], "<pasted_content"))
			}
		})
	}
}
