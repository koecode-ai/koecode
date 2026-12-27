// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
)

// PrintSettings is the inline --settings of a plan agent: no hooks (the
// engine's hook server routes by cwd, and a background agent sharing a folder
// with a session would show up in its chat), the allow rules (Skill too with
// plugin folders) and the job's whole time for a Bash command.
func PrintSettings(job provider.PrintJob) (string, error) {
	allow := slices.Clone(job.AllowedTools)
	if allow == nil {
		allow = []string{}
	}
	if len(job.PluginDirs) > 0 {
		allow = append(allow, "Skill")
	}
	settings := map[string]any{
		"disableAllHooks": true,
		"permissions":     map[string]any{"allow": allow},
		"env":             map[string]any{"BASH_MAX_TIMEOUT_MS": strconv.FormatInt(job.Timeout.Milliseconds(), 10)},
	}
	b, err := marshalNoEscape(settings)
	return string(b), err
}

// PrintArgs are the CLI's arguments for job.
func PrintArgs(job provider.PrintJob) ([]string, error) {
	if job.MCP == nil || job.MCP.Command == "" {
		// Without the KoeCode MCP server the agent could never report.
		return nil, errors.New("plan agent without the koecode MCP server")
	}
	mcp, err := tuihooks.MCPConfigJSON(job.MCP)
	if err != nil {
		return nil, err
	}
	settings, err := PrintSettings(job)
	if err != nil {
		return nil, err
	}
	args := []string{
		"-p", "--input-format", "stream-json",
		"--append-system-prompt", job.SystemPrompt,
		"--output-format", "stream-json",
		"--verbose",
		"--permission-mode", "dontAsk",
		"--settings", settings,
		"--mcp-config", mcp,
		"--strict-mcp-config",
		// Agents' transcripts would otherwise fill the project's /resume list.
		"--no-session-persistence",
	}
	for _, d := range job.AddDirs {
		args = append(args, "--add-dir", d)
	}
	for _, d := range job.PluginDirs {
		args = append(args, "--plugin-dir", d)
	}
	if job.Model != "" {
		args = append(args, "--model", job.Model)
	}
	if job.Name != "" {
		args = append(args, "--name", job.Name)
	}
	return args, nil
}

// PrintCommand is the command of job: the CLI through the login shell
// (cliCommand) in job.Dir, with job.Env and job.PathPrepend set after the
// user's profile ran, so neither the profile nor macOS's path_helper
// undoes them.
func (r *PrintRunner) PrintCommand(job provider.PrintJob) (term.Spec, error) {
	return r.printCommand(job, r.opts.Executable)
}

// printCommand is PrintCommand running the CLI executable.
func (r *PrintRunner) printCommand(job provider.PrintJob, executable string) (term.Spec, error) {
	job.Name = provider.NativeAddress(job.Name, r.opts.EngineTag)
	args, err := PrintArgs(job)
	if err != nil {
		return term.Spec{}, err
	}
	after := term.AfterProfile{Env: job.Env, PathPrepend: job.PathPrepend}
	spec := cliCommand(r.opts.Shell, cliArgv(r.opts.Shell, executable, args), after, job.Dir, r.opts.Env)
	spec.Stdin = true
	spec.Grace = r.opts.KillGrace
	return spec, nil
}

func marshalNoEscape(v any) ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(strings.TrimRight(b.String(), "\n")), nil
}
