// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package service installs the engine as a service of the current user: a
// systemd user unit with linger on Linux, a LaunchAgent on
// a Mac without the app, a scheduled task at logon on Windows (with
// Supervise, which starts the engine again when it exits). On Linux and
// Windows a desktop app's engine is such a service too (ModeApp). `koecode
// service install|uninstall` uses it, and `koecode doctor` asks it whether
// the service is there and running.
//
// The managers are plain Go and run their tools (systemctl, loginctl,
// launchctl, schtasks) through a Runner, so the tests drive them with a double on any
// system. Which one this system uses is chosen at build time (ForSystem).
package service

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"time"

	"koecode.ai/engine/internal/platform"
)

// SupervisedEnv is the variable the unit and the LaunchAgent written by
// `koecode service install` set, to Label: the engine they start knows a
// service manager will start it again when it exits. Nothing else sets it,
// and the engine removes it from its own environment as it starts
// (Supervised's caller), so the processes it starts do not inherit it.
// Unlike INVOCATION_ID or XPC_SERVICE_NAME, which every process of any
// systemd service or launchd job inherits, a `koecode serve` run by hand
// from such a process does not take it as its own.
const SupervisedEnv = "KOECODE_SUPERVISED"

// Supervised reports whether the engine runs under the service manager of
// `koecode service install`, which starts it again when it exits: only then
// does the engine apply an update on its own.
func Supervised(getenv func(string) string) bool {
	return getenv(SupervisedEnv) == Label
}

// unitEnv is spec's environment plus SupervisedEnv.
func unitEnv(spec Spec) map[string]string {
	env := make(map[string]string, len(spec.Env)+1)
	for k, v := range spec.Env {
		env[k] = v
	}
	env[SupervisedEnv] = Label
	return env
}

// LaunchEnvVars are the variables of Spec.Env that only say where the command
// that installs the service was run from: the engine's programs and language,
// not which engine it is nor its data.
var LaunchEnvVars = []string{"SHELL", "PATH", "LANG", "LC_ALL", "LC_MESSAGES"}

// Runner runs a command and returns what it printed (stdout and stderr
// together) and its error. Tests replace it with a double.
type Runner func(ctx context.Context, name string, args ...string) (string, error)

// Exec is the Runner of the real system.
func Exec(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

// commandTimeout bounds each run of a service tool.
const commandTimeout = 20 * time.Second

// Mode is which engine a unit runs: the headless engine of `koecode service
// install`, or the engine of a KoeCode desktop app (`service install
// --embedded`).
type Mode int

const (
	// ModeHeadless: `serve` restarted always, with linger (the engine keeps
	// running without a login session).
	ModeHeadless Mode = iota
	// ModeApp: `serve --embedded`, restarted only on a failure, so that an
	// engine.shutdown leaves it stopped, and without linger: the desktop
	// app's engine lives with the user's sessions. A reinstall with the same
	// unit (on Windows, the same task's command) and its engine running
	// does not restart it.
	ModeApp
)

// EmbeddedFlag is the flag of `serve` that makes it the engine of an app,
// and of `service run` that supervises such an engine: in a unit's
// ExecStart or in the Windows task's command it marks the service as the
// app's.
const EmbeddedFlag = "--embedded"

// args is what follows the subcommand (`serve`, or RunCommand) in a
// service's command line of this mode: EmbeddedFlag first for the app's,
// then args.
func (m Mode) args(args []string) []string {
	if m == ModeApp {
		return append([]string{EmbeddedFlag}, args...)
	}
	return append([]string{}, args...)
}

// restarts reports whether the engine of this mode is started again after
// it exited with err (cmd.Wait's): the headless engine always, as
// systemd's Restart=always; the app's only after a failure (a status other
// than 0), as Restart=on-failure.
func (m Mode) restarts(err error) bool {
	return m == ModeHeadless || err != nil
}

// Spec is the engine the service runs.
type Spec struct {
	// Mode is the unit's kind; ModeApp puts EmbeddedFlag right after "serve"
	// (on Windows, after RunCommand).
	Mode Mode
	// Binary is the absolute path of the koecode binary.
	Binary string
	// Args follow "serve" (and EmbeddedFlag) on the service's command line
	// (--listen, --data-dir).
	Args []string
	// Env is the environment the engine needs to see the same data as the
	// command that installs it (HOME, XDG_*, the language).
	Env map[string]string
	// LogDir is where launchd writes the engine's stdout and stderr.
	LogDir string
}

// Status is what a manager knows of the service.
type Status struct {
	// Installed: the unit or the plist is there.
	Installed bool
	// Active: the service runs (systemd's ActiveState=active; launchd's
	// state = running).
	Active bool
	// PID is the service's process, 0 when it has none or it is unknown.
	PID int
	// Err, when set, is why the manager could not tell whether the service
	// is installed (Windows: the Task Scheduler refused the question).
	Err error
}

// InstallResult is what an install did besides installing.
type InstallResult struct {
	// Linger, on systemd, is what happened with the user's linger.
	Linger LingerResult
	// LingerCommand is the command that enables linger with privileges, set
	// when Linger is LingerFailed.
	LingerCommand string
	// AppInstalled, on macOS, is set when the KoeCode app is installed: it
	// brings its own engine, which may want the same port.
	AppInstalled bool
	// Unchanged: the app's unit was already installed with the same content
	// (or one that differs only in LaunchEnvVars, written for the next start)
	// and running, so its engine was left alone.
	Unchanged bool
}

// LingerResult is what an install did with systemd's linger.
type LingerResult int

const (
	// LingerNotApplicable: the manager has no linger (launchd).
	LingerNotApplicable LingerResult = iota
	// LingerAlready: it was already on; it was not touched.
	LingerAlready
	// LingerEnabled: the install turned it on.
	LingerEnabled
	// LingerFailed: turning it on failed (polkit refused it).
	LingerFailed
)

// Manager installs, removes and inspects the engine's service.
type Manager interface {
	// Kind is "systemd", "launchd" or "schtasks".
	Kind() string
	// Path is the unit or plist file, or the scheduled task's name.
	Path() string
	// Available fails with an *UnavailableError when the user has no
	// service manager to install into.
	Available(ctx context.Context) error
	// Install writes the service and (re)starts it. It is idempotent.
	Install(ctx context.Context, spec Spec) (InstallResult, error)
	// Installed reports whether a service is installed and, if so, its mode,
	// read from the installed unit or task (it is the app's when its command
	// line has EmbeddedFlag after "serve" or RunCommand, IsAppCommand). A
	// service that is not there is false; the error is any other failure to
	// tell.
	Installed() (Mode, bool, error)
	// Uninstall stops and removes the service, and reports whether there
	// was one. It never touches the engine's data, the binary or linger.
	Uninstall(ctx context.Context) (bool, error)
	// Status says whether the service is installed and running.
	Status(ctx context.Context) Status
}

// Reason is why a manager is not available.
type Reason int

const (
	// NoSystemd: no systemctl, or no systemd user manager to talk to.
	NoSystemd Reason = iota
	// NoGUISession: launchd has no session of the user (only SSH, no
	// automatic login).
	NoGUISession
	// Unsupported: this system has no manager the engine knows.
	Unsupported
)

// UnavailableError is why there is no service manager to install into.
type UnavailableError struct {
	Reason Reason
	// Detail is what the tool said, trimmed.
	Detail string
}

func (e *UnavailableError) Error() string {
	return fmt.Sprintf("service manager unavailable (%d): %s", e.Reason, e.Detail)
}

// CommandError is a service tool that failed.
type CommandError struct {
	Command string
	Output  string
	Err     error
}

func (e *CommandError) Error() string {
	if e.Output != "" {
		return fmt.Sprintf("%s: %v: %s", e.Command, e.Err, e.Output)
	}
	return fmt.Sprintf("%s: %v", e.Command, e.Err)
}

func (e *CommandError) Unwrap() error { return e.Err }

// ErrUnsupported is ForSystem's error on a system with no service manager.
var ErrUnsupported = errors.New("service: no service manager on this system")

// ErrAppMode is a manager's error for ModeApp where it has no app unit:
// launchd, since on macOS the Mac app starts its own engine.
var ErrAppMode = errors.New("service: this service manager has no unit for a desktop app's engine")

// IsAppCommand reports whether a service's command line (the binary and its
// arguments) runs the engine of an app: EmbeddedFlag, or --embedded=true,
// after its subcommand, "serve" (a systemd unit) or RunCommand (the
// Windows task, whose supervisor passes it on to "serve").
func IsAppCommand(words []string) bool {
	for i := 1; i < len(words); i++ {
		var rest []string
		switch {
		case words[i] == "serve":
			rest = words[i+1:]
		case slices.Equal(words[i:min(i+len(RunCommand), len(words))], RunCommand):
			rest = words[i+len(RunCommand):]
		default:
			continue
		}
		for _, a := range rest {
			if a == "--" {
				return false
			}
			if a == EmbeddedFlag || a == "-embedded" || a == EmbeddedFlag+"=true" || a == "-embedded=true" {
				return true
			}
		}
		return false
	}
	return false
}

// System is what a manager takes from the machine; tests fill it with
// temporary folders and doubles.
type System struct {
	// Home is the user's home folder ($HOME).
	Home string
	// Getenv reads the environment (XDG_CONFIG_HOME).
	Getenv func(string) string
	// User is the user's login name (for loginctl).
	User string
	// UID is the user's id (launchd's gui/<uid> domain).
	UID int
	// SID is the user's security identifier (Windows: the scheduled
	// task's principal).
	SID string
	// StateDir is the engine's state folder (Windows: where the supervisor
	// of the scheduled task keeps its lock, RunLockName).
	StateDir string
	// ReadTask reads a task of the Task Scheduler, by its full name, and
	// reports whether it is there (platform.ReadScheduledTask).
	ReadTask func(path string) (platform.ScheduledTask, bool, error)
	// Run runs the service tools.
	Run Runner
	// LookPath finds a tool on the PATH (exec.LookPath).
	LookPath func(string) (string, error)
	// Exists reports whether a path exists (the app's bundle).
	Exists func(string) bool
	// Wait sleeps between checks; tests make it instant.
	Wait func(time.Duration)
}

func (s System) run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	out, err := s.Run(ctx, name, args...)
	out = strings.TrimSpace(out)
	if err != nil {
		return out, &CommandError{Command: name + " " + strings.Join(args, " "), Output: out, Err: err}
	}
	return out, nil
}

// envKeys returns the keys of env in order, so the generated files are
// stable.
func envKeys(env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
