// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build acp_tck

package tck

// acp-tck against each of Agents, pointed at the scripted model as the
// recorder points it (fakeacp/scriptedmodel), with a home of its own and
// behind the proxy that refuses every connection off the machine: no
// account, no quota. It needs uv (uvx) and the agents' CLIs:
//
//	go test -tags acp_tck -run TestTCK -v ./internal/testutil/fakeacp/tck/
//
// It is informative: an agent that does not conform is logged (and its
// summary appended to $KOECODE_TCK_SUMMARY), not a failure; the test
// fails only when the kit could not run and wrote no report.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/acp"
	asm "koecode.ai/engine/internal/testutil/fakeacp/scriptedmodel"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
)

func TestTCK(t *testing.T) {
	asm.Isolate(t)
	uvx, err := exec.LookPath("uvx")
	if err != nil {
		t.Fatal("acp-tck runs with uv: install it (uvx)")
	}
	cat, err := acp.NewCatalog(acp.CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range Agents {
		t.Run(id, func(t *testing.T) {
			a, ok := asm.Find(id)
			if !ok {
				t.Fatalf("%s has no scripted model", id)
			}
			bin := a.Binary(t)
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
			defer cancel()
			// The catalogue's arguments, as the engine starts the agent.
			agent, err := cat.Agent(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			home, work, tmp := filepath.Join(root, "home"), filepath.Join(root, "work"), filepath.Join(root, "tmp")
			for _, d := range []string{home, work, tmp} {
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			model, env := a.New(t, home)
			off := sm.NewOffline(t)
			env = append(append(env, "HOME="+home, "TMPDIR="+tmp), off.Env()...)
			report := filepath.Join(root, "report.json")
			out, runErr := exec.CommandContext(ctx, uvx, Args(env, work, report, append([]string{bin}, agent.Args...))...).CombinedOutput()
			r, err := ReadReport(report)
			if err != nil {
				t.Fatalf("acp-tck could not run (%v): %v\n%s", runErr, err, tail(out))
			}
			md := r.Markdown(id)
			t.Logf("%s(the scripted model answered %d requests; refused off the machine: %q)", md, model.Calls(), off.Refused())
			if path := os.Getenv(EnvSummary); path != "" {
				f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // the job's summary
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.WriteString(md + "\n")
				if err := errors.Join(err, f.Close()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// tail is the end of the kit's output.
func tail(b []byte) string {
	const n = 6000
	if len(b) > n {
		return "…" + string(b[len(b)-n:])
	}
	return string(b)
}
