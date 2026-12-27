// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"strings"
	"time"

	"koecode.ai/engine/internal/domain/processes"
	"koecode.ai/engine/internal/wire/koewire"
)

// The process tools on the engine's project processes.

// StartupObservation is how long start_process and restart_process wait so
// that an immediate failure is reported.
var StartupObservation = 3 * time.Second

// startOutputLines is how much output start_process and restart_process
// return.
const startOutputLines = 40

func (t *Tools) addProcessTools() {
	unavailable := unless("project processes are not available", func() bool { return t.deps.Processes != nil && t.deps.Sessions != nil })
	for _, name := range []string{
		"list_processes", "define_process", "remove_process",
		"start_process", "stop_process", "restart_process", "get_process_output",
	} {
		t.funcs[name] = tool(name, toolSpec{unavailable: unavailable}, func(c Call, args Args) (*koewire.McpCallResult, error) {
			res, err := t.processAction(c, name, args)
			if err != nil {
				return nil, err
			}
			// The output reads better as text than as an escaped JSON string.
			output, hasOutput := res["output"].(string)
			delete(res, "output")
			text := jsonText(res)
			if hasOutput {
				if output == "" {
					output = "(no output yet)"
				}
				text += "\n\nOutput:\n" + output
			}
			return Text(text), nil
		})
	}
}

// outputOverhead is what an mcp.call result with a process's output takes
// besides the detail and the lines: its keys, the content's type, the
// "Output:" heading.
const outputOverhead = 512

// fitOutput is the newest of a process's output lines that fit in c's
// result next to detail, which goes before them in the same text: 1000
// lines of up to 4000 bytes do not fit in a KoeWire frame. The text is a JSON
// string, so the detail's own JSON counts twice (its quotes are escaped).
func fitOutput(c Call, lines []string, detail map[string]any) []string {
	if c.Budget <= 0 {
		return lines
	}
	return processes.FitLines(lines, c.Budget-outputOverhead-2*len(jsonText(detail)))
}

// processAction runs one process tool: its response, or its error text.
func (t *Tools) processAction(c Call, action string, args Args) (map[string]any, error) {
	svc := t.deps.Processes
	project, failure := t.resolveProject(c.Session, args.str("project"))
	if failure != "" {
		return nil, toolFailure(failure)
	}
	switch action {
	case "list_processes":
		list, err := svc.List(project.ID)
		if err != nil {
			return nil, err
		}
		details := []map[string]any{}
		for _, pp := range list {
			details = append(details, processDetail(pp, project))
		}
		return map[string]any{"project": project.Name, "processes": details}, nil
	case "define_process":
		return t.defineProcess(project, args)
	}

	query := strings.TrimSpace(args.str("process"))
	if query == "" {
		return nil, toolFailure("missing `process` (UUID or name, see list_processes)")
	}
	def, ok := findProcess(svc, project.ID, query)
	if !ok {
		return nil, toolFailure("process '" + query + "' not found in project '" + project.Name + "' (see list_processes)")
	}

	switch action {
	case "remove_process":
		if err := svc.Remove(project.ID, def.ID); err != nil {
			return nil, err
		}
		return map[string]any{"success": true, "removed": def.Name}, nil

	case "start_process", "restart_process":
		var (
			pp      koewire.ProjectProcess
			already bool
			err     error
		)
		if action == "start_process" {
			pp, already, err = svc.Start(project.ID, def.ID)
		} else {
			pp, err = svc.Restart(project.ID, def.ID)
		}
		if err != nil {
			return nil, err
		}
		if already {
			detail := processDetail(pp, project)
			detail["note"] = "already running; use restart_process to restart it"
			return detail, nil
		}
		if pp, err = svc.WaitEnded(c.Ctx, project.ID, def.ID, StartupObservation); err != nil {
			return nil, err
		}
		lines := int64(startOutputLines)
		out, _, err := svc.Output(project.ID, def.ID, &lines, 0)
		if err != nil {
			return nil, err
		}
		detail := processDetail(pp, project)
		detail["output"] = strings.Join(fitOutput(c, out, detail), "\n")
		return detail, nil

	case "stop_process":
		pp, err := svc.Stop(project.ID, def.ID)
		if err != nil {
			return nil, err
		}
		return processDetail(pp, project), nil

	case "get_process_output":
		lines := int64(100)
		if n, ok := args.integer("lines"); ok {
			lines = n
		}
		out, pp, err := svc.Output(project.ID, def.ID, &lines, 0)
		if err != nil {
			return nil, err
		}
		detail := processDetail(pp, project)
		detail["output"] = strings.Join(fitOutput(c, out, detail), "\n")
		return detail, nil
	}
	return nil, toolFailure("unknown action: " + action)
}

// defineProcess runs define_process: `process` names the one to change;
// without it, a process called `name` is changed, or a new one made.
func (t *Tools) defineProcess(project koewire.Project, args Args) (map[string]any, error) {
	svc := t.deps.Processes
	name := strings.TrimSpace(args.str("name"))
	var existing *koewire.ProjectProcess
	if query := strings.TrimSpace(args.str("process")); query != "" {
		found, ok := findProcess(svc, project.ID, query)
		if !ok {
			return nil, toolFailure("process '" + query + "' not found; omit `process` to create a new one")
		}
		existing = &found
	} else if name != "" {
		if found, ok := findProcess(svc, project.ID, name); ok {
			existing = &found
		}
	}

	var in processes.Input
	if existing != nil {
		in = processes.Input{ID: existing.ID, Name: existing.Name, Command: existing.Command,
			Folder: deref(existing.Folder), URL: deref(existing.URL)}
	}
	if name != "" {
		in.Name = name
	}
	if command, ok := args.strOK("command"); ok {
		in.Command = command
	}
	if folder, ok := args.strOK("folder"); ok {
		in.Folder = folder
	}
	if url, ok := args.strOK("url"); ok {
		in.URL = url
	}
	d, err := svc.Define(project.ID, in)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"success": true, "created": d.Created, "process": processDetail(d.Process, project)}
	for _, w := range d.Warnings {
		switch w.Code {
		case koewire.ProcessWarningCodeFolderUnresolved:
			res["warning"] = w.Message
		case koewire.ProcessWarningCodeRestartRequired:
			res["note"] = "the process is running with the previous definition; call restart_process to apply it"
		}
	}
	return res, nil
}

// processDetail is what the tools tell of a process.
func processDetail(pp koewire.ProjectProcess, project koewire.Project) map[string]any {
	d := map[string]any{
		"id":      pp.ID,
		"name":    pp.Name,
		"command": pp.Command,
		"state":   string(pp.State),
	}
	if pp.Folder != nil {
		d["folder"] = *pp.Folder
	}
	if dir, err := processes.ResolveFolder(deref(pp.Folder), project); err == nil {
		d["working_directory"] = dir
	}
	if pp.URL != nil {
		d["url"] = *pp.URL
	}
	if pp.ExitCode != nil && (pp.State == koewire.ProjectProcessStateExited || pp.State == koewire.ProjectProcessStateFailed) {
		d["exit_code"] = *pp.ExitCode
	}
	if pp.PID != nil && (pp.State == koewire.ProjectProcessStateRunning || pp.State == koewire.ProjectProcessStateStopping) {
		d["pid"] = *pp.PID
	}
	if pp.StartedAt != nil {
		d["started_at"] = isoTime(*pp.StartedAt)
	}
	if pp.EndedAt != nil {
		d["ended_at"] = isoTime(*pp.EndedAt)
	}
	return d
}

// findProcess finds a process by UUID, else by name regardless of case.
func findProcess(svc *processes.Service, projectID, query string) (koewire.ProjectProcess, bool) {
	list, err := svc.List(projectID)
	if err != nil {
		return koewire.ProjectProcess{}, false
	}
	return findByRef(list, query, func(pp koewire.ProjectProcess) string { return pp.ID }, func(pp koewire.ProjectProcess) string { return pp.Name })
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
