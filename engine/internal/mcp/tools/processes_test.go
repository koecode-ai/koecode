// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/processes"
	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
)

func newProcessTools(t *testing.T) (*Tools, *recorder, string) {
	t.Helper()
	h, err := host.OpenDir(t.TempDir(), host.Config{Grace: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	shop := projShop
	fs := &fakeSessions{
		sessions: []koewire.Session{{ID: sesWeb, Name: "web", ProjectID: &shop}, {ID: sesLoose, Name: "loose"}},
		projects: []koewire.Project{{ID: projShop, Name: "Shop", RootDirectory: &root}, {ID: projDocs, Name: "Shop docs"}},
	}
	rec := &recorder{}
	svc, err := processes.New(processes.Deps{
		Dir: filepath.Join(t.TempDir(), processes.DirName), Host: h, Projects: fs, Publisher: rec,
		Env: testshell.Env(t.TempDir()), Shell: testshell.Path(), StopTimeout: time.Second,
		// As wide as a terminal gets: ConPTY renders the output at the
		// terminal's width, and a line wider than it comes as several.
		Cols: term.MaxCols, Rows: processes.DefaultRows,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
		_ = h.CloseOwner(ctx, host.ProjectOwner(projShop))
	})
	return New(Deps{Sessions: fs, Processes: svc}), rec, root
}

// processJSON splits a process result into its JSON and the output after it.
func processJSON(t *testing.T, text string) (map[string]any, string) {
	t.Helper()
	head, output, _ := strings.Cut(text, "\n\nOutput:\n")
	var out map[string]any
	if err := json.Unmarshal([]byte(head), &out); err != nil {
		t.Fatalf("process result %q: %v", text, err)
	}
	return out, output
}

// TestProcessTools are the 7 process tools: defined and started in the
// session's project (published to the project), the output after the JSON, and
// the errors.
func TestProcessTools(t *testing.T) {
	tl, rec, root := newProcessTools(t)
	run := func(session, tool string, args Args) (map[string]any, string, string, bool) {
		t.Helper()
		text, isErr := resultText(t, tl.Run(Call{Session: session}, tool, args))
		if isErr {
			return nil, "", text, true
		}
		res, out := processJSON(t, text)
		return res, out, text, false
	}

	res, _, text, isErr := run(sesWeb, "define_process", Args{"name": " web ", "command": webLine("hola-web"), "url": "http://localhost:4200"})
	if isErr || res["success"] != true || res["created"] != true || res["warning"] != nil {
		t.Fatalf("define: %q", text)
	}
	proc := res["process"].(map[string]any)
	if proc["name"] != "web" || proc["state"] != "idle" || proc["working_directory"] != root || proc["url"] != "http://localhost:4200" {
		t.Fatalf("defined: %v", proc)
	}
	id := proc["id"].(string)
	if _, ok := rec.projectFrames(projShop)[0].(*koewire.ProcessUpsert); !ok {
		t.Fatalf("no process.upsert: %v", rec.projectFrames(projShop))
	}
	// Same name, other case: the same process; a folder that does not
	// exist is a warning.
	res, _, text, _ = run(sesWeb, "define_process", Args{"name": "WEB", "folder": "missing"})
	if res["created"] != false || res["warning"] != "folder does not exist: "+filepath.Join(root, "missing") ||
		res["process"].(map[string]any)["id"] != id || res["process"].(map[string]any)["command"] != webLine("hola-web") {
		t.Fatalf("redefine: %q", text)
	}
	run(sesWeb, "define_process", Args{"process": id, "folder": ""})

	start := time.Now()
	res, out, text, isErr := run(sesWeb, "start_process", Args{"process": "Web"})
	if isErr || res["state"] != "running" || res["pid"] == nil || res["started_at"] == nil || !strings.Contains(out, "hola-web") {
		t.Fatalf("start: %q", text)
	}
	if time.Since(start) < StartupObservation-100*time.Millisecond {
		t.Errorf("start returned after %v, before the observation", time.Since(start))
	}
	var running bool
	for _, f := range rec.projectFrames(projShop) {
		if u, ok := f.(*koewire.ProcessUpsert); ok && u.Process.State == koewire.ProjectProcessStateRunning {
			running = true
		}
	}
	if !running {
		t.Fatal("no process.upsert running for the project")
	}
	res, _, text, _ = run(sesWeb, "start_process", Args{"process": id})
	if res["note"] != "already running; use restart_process to restart it" {
		t.Fatalf("start again: %q", text)
	}
	// Redefining the command of a running process asks for a restart.
	res, _, text, _ = run(sesWeb, "define_process", Args{"process": "web", "command": webLine("hola-2")})
	if res["note"] != "the process is running with the previous definition; call restart_process to apply it" {
		t.Fatalf("redefine running: %q", text)
	}
	res, out, text, _ = run(sesWeb, "get_process_output", Args{"process": "web", "lines": float64(1)})
	if res["state"] != "running" || out != "hola-web" {
		t.Fatalf("output: %q", text)
	}
	res, out, text, isErr = run(sesWeb, "restart_process", Args{"process": "web"})
	if isErr || res["state"] != "running" || !strings.Contains(out, "hola-2") {
		t.Fatalf("restart: %q", text)
	}
	res, _, text, _ = run(sesWeb, "stop_process", Args{"process": "web"})
	if res["state"] != "stopped" || res["pid"] != nil || res["ended_at"] == nil {
		t.Fatalf("stop: %q", text)
	}
	res, _, text, _ = run(sesWeb, "list_processes", Args{})
	if res["project"] != "Shop" || len(res["processes"].([]any)) != 1 {
		t.Fatalf("list: %q", text)
	}

	// A command that fails at once is reported by start_process.
	run(sesWeb, "define_process", Args{"name": "bad", "command": "echo broken; exit 3"})
	res, out, text, _ = run(sesWeb, "start_process", Args{"process": "bad"})
	if res["state"] != "failed" || res["exit_code"] != float64(3) || !strings.Contains(out, "broken") {
		t.Fatalf("start bad: %q", text)
	}
	res, _, text, _ = run(sesWeb, "get_process_output", Args{"process": "bad", "lines": "0"})
	if res["exit_code"] != float64(3) {
		t.Fatalf("output bad: %q", text)
	}

	res, _, text, _ = run(sesWeb, "remove_process", Args{"process": "bad"})
	if res["success"] != true || res["removed"] != "bad" {
		t.Fatalf("remove: %q", text)
	}
	frames := rec.projectFrames(projShop)
	if rm, ok := frames[len(frames)-1].(*koewire.ProcessRemoved); !ok || rm.ProjectID != projShop {
		t.Fatalf("no process.removed: %+v", frames[len(frames)-1])
	}

	for _, c := range []struct {
		session, tool string
		args          Args
		want          string
	}{
		{sesWeb, "start_process", Args{"process": " "}, "start_process failed: missing `process` (UUID or name, see list_processes)"},
		{sesWeb, "stop_process", Args{"process": "bad"}, "stop_process failed: process 'bad' not found in project 'Shop' (see list_processes)"},
		{sesWeb, "define_process", Args{"process": "nope", "command": "x"}, "define_process failed: process 'nope' not found; omit `process` to create a new one"},
		{sesWeb, "define_process", Args{"name": "x"}, "define_process failed: missing `command`"},
		{sesWeb, "define_process", Args{"command": "x"}, "define_process failed: missing `name`"},
		{sesLoose, "list_processes", Args{}, "list_processes failed: this session has no project; pass `project` (UUID or exact name)"},
		{sesWeb, "list_processes", Args{"project": "nope"}, "list_processes failed: project 'nope' not found (use UUID or exact name)"},
	} {
		if _, _, text, isErr := run(c.session, c.tool, c.args); !isErr || text != c.want {
			t.Errorf("%s %v: %q %v, want %q", c.tool, c.args, text, isErr, c.want)
		}
	}
	// Another project, by name: no root folder, so it does not start.
	run(sesLoose, "define_process", Args{"project": "shop docs", "name": "docs", "command": "true"})
	if _, _, text, isErr := run(sesLoose, "start_process", Args{"project": "Shop docs", "process": "docs"}); !isErr ||
		text != "start_process failed: the project has no root folder; pass an absolute `folder`" {
		t.Errorf("start without root: %q", text)
	}
}

// webLine is a server's command line: it prints mark and stays.
func webLine(mark string) string {
	return testshell.Line("echo "+mark+"; exec sleep 300", "echo "+mark+"; Start-Sleep 300")
}

// get_process_output keeps to the mcp.call's result budget: 1000 lines of
// 400 bytes that JSON escapes six times over do not fit in a KoeWire
// frame, so the newest that fit are given.
func TestGetProcessOutputFitsTheBudget(t *testing.T) {
	tl, _, _ := newProcessTools(t)
	svc := tl.deps.Processes
	d, err := svc.Define(projShop, processes.Input{Name: "wide",
		Command: testshell.Line(`s=$(printf '%0400d' 0 | tr 0 '<'); i=1; while [ $i -le 1000 ]; do echo "$i $s"; i=$((i+1)); done`,
			`$s = '<' * 400; 1..1000 | ForEach-Object { "$_ $s" }`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Start(projShop, d.Process.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.WaitEnded(context.Background(), projShop, d.Process.ID, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	const budget = 1<<20 - 4<<10
	res := tl.Run(Call{Session: sesWeb, Budget: budget}, "get_process_output", Args{"process": "wide", "lines": float64(1000)})
	enc, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if len(enc) > budget || len(enc) < budget*3/4 {
		t.Errorf("a result of %d bytes in JSON for a budget of %d", len(enc), budget)
	}
	text, isErr := resultText(t, res)
	_, out := processJSON(t, text)
	lines := strings.Split(out, "\n")
	if isErr || len(lines) >= 1000 || !strings.HasPrefix(lines[len(lines)-1], "1000 ") {
		t.Errorf("%d lines, the last %.10q: want the newest that fit", len(lines), lines[len(lines)-1])
	}
}
