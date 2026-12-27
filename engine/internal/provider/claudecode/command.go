// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"os"
	"strings"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// DefaultExecutable is the CLI run when no path is configured: the one on
// the user's PATH, else the one in its installer's folder (startedCLI).
const DefaultExecutable = "claude"

// CommandConfig is what goes into the CLI's command line.
type CommandConfig struct {
	// Cwd is the session's working directory.
	Cwd string
	// ResumeSessionID resumes a conversation (--resume); it wins over
	// NewSessionID.
	ResumeSessionID string
	// NewSessionID fixes the id of a new conversation (--session-id), so the
	// first hooks arrive with a known id.
	NewSessionID string
	// Name is the session's name (--name), its address for cross-session
	// messaging.
	Name string
	// MCPConfig is the inline JSON of --mcp-config (tuihooks.MCPConfigJSON): the
	// `koecode` server. Empty passes nothing.
	MCPConfig string
	// MCPConfigFile is the session's file of the project's own MCP servers
	// (writeMCPConfig), a second value of --mcp-config: its path, never a
	// value of it. Empty passes nothing.
	MCPConfigFile string
	// SystemPrompt is appended to Claude Code's (--append-system-prompt).
	SystemPrompt string
	// PluginDirs are the knowledge base's plugin folders, one --plugin-dir
	// each.
	PluginDirs []string
	// PermissionMode is KoeWire's mode name; "" passes nothing, "autoMode"
	// becomes "auto".
	PermissionMode koewire.PermissionMode
	// Model is the session's model (--model): its own, else its agent's
	// default in the settings. "" and "default" pass nothing (the CLI's
	// own choice).
	Model string
	// Effort is the session's effort level (--effort), its agent's default
	// in the settings; "" passes nothing (the CLI's own).
	Effort string
	// SettingsPath is the per-session hooks file (--settings: hookInstall).
	SettingsPath string
	// EnginePath, when set, is put first on the CLI's PATH: a folder that
	// holds the engine's binary alone, which the settings' command lines
	// name by its name on Windows (selfcmd.EnginePathDir).
	EnginePath string
	// InitialPrompt is passed as the CLI's prompt argument when not empty.
	InitialPrompt string
	// Executable is the CLI's path; empty is DefaultExecutable.
	Executable string
	// Shell is the login shell; empty is the user's (platform.UserShell).
	Shell string
	// Env is added to the inherited environment.
	Env []string
}

// Command is a built command: a login shell running the CLI.
type Command struct {
	Shell string
	Args  []string
	Dir   string
	Env   []string
	// Argv is the CLI with its arguments, which the shell execs.
	Argv []string
	// spec is the command as term.UserCommand made it, with what the
	// start does on the platform (on Windows, the user's PATH and the
	// engine's folder first in it), which the fields above do not carry.
	spec term.Spec
}

// Spec is the command as a PTY spec for internal/term.
func (c Command) Spec(label string) term.Spec {
	spec := c.spec
	spec.Label = label
	return spec
}

// BuildCommand builds the command: the CLI through the login shell
// (cliCommand) in the session's cwd.
func BuildCommand(cfg CommandConfig) Command {
	argv := commandArgv(cfg)
	var after term.AfterProfile
	if cfg.EnginePath != "" {
		after.PathPrepend = []string{cfg.EnginePath}
	}
	sh := cliCommand(cfg.Shell, argv, after, cfg.Cwd, cfg.Env)
	return Command{
		Shell: sh.Path,
		Args:  sh.Args,
		Dir:   sh.Dir,
		Env:   sh.Env,
		Argv:  argv,
		spec:  sh,
	}
}

// cliCommand is the login shell that runs argv (term.UserCommand; shell
// empty is the user's), which gives the CLI the user's PATH, in dir, with
// the engine's environment without a parent session's markers and env
// added (inheritedEnv). The session's terminal, the print runner and the
// model query all start the CLI through it.
//
// dir is spelled as the engine names the folder (folderkey.Resolved): the
// CLI keys a folder (its trust, its MCP servers, its transcripts) by the
// path it runs in, which macOS and Linux resolve for every process and
// Windows keeps as it was given, drive letter and case included (measured
// on CLI 2.1.346: started in c:\WORK\web it does not read the trust of
// C:/work/web).
func cliCommand(shell string, argv []string, after term.AfterProfile, dir string, env []string) term.Spec {
	spec := term.UserCommand(shell, argv, after)
	spec.Dir, spec.Env = folderkey.Resolved(dir), inheritedEnv(env)
	return spec
}

// cliArgv is the CLI's argv: executable as startedCLI gives it, and args.
func cliArgv(shell, executable string, args []string) []string {
	return append([]string{startedCLI(shell, executable)}, args...)
}

// startedCLI is what the login shell is told to run for executable
// (DefaultExecutable when empty): its name, which the shell looks up as the
// user's terminal does in that folder at that moment (nvm's version now, the
// one mise or direnv set there). Only a CLI that is on no PATH, found in its
// installer's folder, goes by its path: the shell would not find it.
func startedCLI(shell, executable string) string {
	name := cliExecutable(executable)
	if platform.HasDir(name) {
		return name
	}
	if found := lookCLI(shell, name); found.Installer {
		return found.Exe
	}
	return name
}

// cliExecutable is executable, DefaultExecutable when empty.
func cliExecutable(executable string) string {
	if executable == "" {
		return DefaultExecutable
	}
	return executable
}

// parentSessionMarkers are the variables a running Claude Code puts in the
// environment of what it runs. An engine started from inside a Claude Code
// session (`koecode run` in its terminal) would pass them on, and the CLI
// would then take itself for a child session: among other things it stops
// saving the transcript the engine watches. The app, started by launchd,
// never has them.
var parentSessionMarkers = map[string]bool{
	"CLAUDECODE":                   true,
	"CLAUDE_CODE_ENTRYPOINT":       true,
	"CLAUDE_CODE_SESSION_ID":       true,
	"CLAUDE_CODE_CHILD_SESSION":    true,
	"CLAUDE_CODE_SESSION_ATTENDED": true,
	"CLAUDE_CODE_MESSAGING_SOCKET": true,
	"CLAUDE_CODE_MESSAGING_TOKEN":  true,
	"CLAUDE_CODE_EXECPATH":         true,
	"CLAUDE_PID":                   true,
}

// disableStatusVar is the variable that stops the CLI reporting its state
// to its terminal (and asking whether the terminal can take it): the
// session's dialogs, held messages and ends without a Stop come from those
// reports (programstatus.go). The engine never passes it to the CLI,
// whether its own environment or the configured one has it.
const disableStatusVar = "CLAUDE_CODE_DISABLE_TERMINAL_TITLE"

// inheritedEnv is the process environment without a parent Claude Code
// session's markers, with env added (a later value wins for a repeated
// key), and never with disableStatusVar.
func inheritedEnv(env []string) []string {
	return withoutParentMarkers(os.Environ(), env)
}

func withoutParentMarkers(base, extra []string) []string {
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")
		if !parentSessionMarkers[name] && name != disableStatusVar {
			out = append(out, kv)
		}
	}
	for _, kv := range extra {
		if name, _, _ := strings.Cut(kv, "="); name != disableStatusVar {
			out = append(out, kv)
		}
	}
	return out
}

// commandArgv are the CLI's arguments, with --settings and the initial
// prompt.
func commandArgv(cfg CommandConfig) []string {
	args := []string{cliExecutable(cfg.Executable)}
	switch {
	case cfg.ResumeSessionID != "":
		args = append(args, "--resume", cfg.ResumeSessionID)
	case cfg.NewSessionID != "":
		args = append(args, "--session-id", cfg.NewSessionID)
	}
	if name := strings.TrimSpace(cfg.Name); name != "" {
		args = append(args, "--name", name)
	}
	if cfg.SettingsPath != "" {
		args = append(args, hookInstall.Option, cfg.SettingsPath)
	}
	// koecode inline and the project's own servers in the session's file,
	// never a file in the project, and without --strict-mcp-config: the servers
	// Claude Code reads itself stay.
	var mcp []string
	for _, v := range []string{cfg.MCPConfig, cfg.MCPConfigFile} {
		if v != "" {
			mcp = append(mcp, v)
		}
	}
	if len(mcp) > 0 {
		args = append(append(args, "--mcp-config"), mcp...)
	}
	if cfg.SystemPrompt != "" {
		args = append(args, "--append-system-prompt", cfg.SystemPrompt)
	}
	for _, dir := range cfg.PluginDirs {
		args = append(args, "--plugin-dir", dir)
	}
	if mode := cliPermissionMode(cfg.PermissionMode); mode != "" {
		args = append(args, "--permission-mode", mode)
	}
	if m := strings.TrimSpace(cfg.Model); m != "" && m != "default" {
		args = append(args, "--model", m)
	}
	if e := strings.TrimSpace(cfg.Effort); e != "" {
		args = append(args, "--effort", e)
	}
	if cfg.InitialPrompt != "" {
		// "--" ends the options, so a prompt starting with "-" stays a prompt.
		args = append(args, "--", cfg.InitialPrompt)
	}
	return args
}

// cliPermissionMode maps KoeWire's mode to the CLI flag value; "" means no
// flag (the CLI's own choice). The mode that asks is named too: without the
// flag the CLI takes the user's defaultMode, else its built-in mode, which is
// auto, so a session shown as asking would run commands without asking.
// Anything else is a CLI value already (acceptEdits, plan, bypassPermissions,
// auto…).
func cliPermissionMode(mode koewire.PermissionMode) string {
	switch mode {
	case "autoMode":
		return "auto"
	}
	return string(mode)
}
