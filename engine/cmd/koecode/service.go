// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// koecode service install|uninstall|status|run: the engine
// as a service of the current user, a systemd user unit on Linux, a
// LaunchAgent on a Mac without the app and a scheduled task at logon on
// Windows, whose `service run` supervises the engine (internal/service).
// With --embedded, on Linux and Windows, the service is a desktop app's
// engine.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/service"
)

// serviceHooks is what `koecode service` takes from the machine; tests
// replace it.
type serviceHooks struct {
	// goos is the system the command behaves as (runtime.GOOS): on macOS
	// there is no service for the app's engine.
	goos    string
	system  func() service.System
	manager func(service.System) (service.Manager, error)
	// binary is the absolute path of this binary, the one the service runs.
	binary func() (string, error)
	// elevated: root on Unix (platform.Elevated). On Windows it is an
	// elevated process, which runs as the same user and installs the
	// same: the engine admits it.
	elevated func() bool
	// answerTimeout bounds the wait for the service's engine.
	answerTimeout time.Duration
	poll          time.Duration
}

// machineServiceHooks are this machine's own.
func machineServiceHooks() serviceHooks {
	return serviceHooks{
		goos:          runtime.GOOS,
		system:        service.CurrentSystem,
		manager:       service.ForSystem,
		binary:        executablePath,
		elevated:      platform.Elevated,
		answerTimeout: 30 * time.Second,
		poll:          500 * time.Millisecond,
	}
}

// serviceXDGVars are passed on to the service only when absolute, as DefaultDirs reads them.
var serviceXDGVars = []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME"}

func executablePath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return filepath.Abs(p)
}

const serviceUsage = "Usage: koecode service install [--embedded --exe path] [--listen host:port] [--data-dir dir] | koecode service uninstall | koecode service status | koecode service run [--embedded] [--listen host:port] [--data-dir dir] (what the Windows task runs)"

func serviceCommand(env *cliEnv, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(env.stderr, serviceUsage)
		return 2
	}
	switch args[0] {
	case "install":
		return serviceInstall(env, args[1:])
	case "uninstall":
		return serviceUninstall(env, args[1:])
	case "status":
		return serviceStatus(env, args[1:])
	case "run":
		return serviceRun(env, args[1:])
	case "help", "-h", "--help":
		fmt.Fprintln(env.stdout, serviceUsage)
		return 0
	}
	fmt.Fprintf(env.stderr, "unknown command: service %s\n", args[0])
	fmt.Fprintln(env.stderr, serviceUsage)
	return 2
}

// serviceManager refuses root on Unix, which is another user than the
// one the service is for, and returns this system's manager
// (thisServiceManager). On Windows an elevated process is the same user:
// its task runs the engine without elevation, which admits it.
func serviceManager(env *cliEnv, h serviceHooks, o localFlags, install bool) (service.System, service.Manager, int) {
	if h.goos != "windows" && h.elevated() {
		fmt.Fprintln(env.stderr, "error: the engine is installed as a service of a normal user, not root: run the command without sudo")
		return service.System{}, nil, 1
	}
	return thisServiceManager(env, h, o)
}

// thisServiceManager is this system's service manager, for the engine
// whose folders o names.
func thisServiceManager(env *cliEnv, h serviceHooks, o localFlags) (service.System, service.Manager, int) {
	sys := h.system()
	if dirs, err := dataDirs(o.dataDir, false); err == nil {
		sys.StateDir = dirs.State
	}
	m, err := h.manager(sys)
	if err != nil {
		fmt.Fprintln(env.stderr, "error: this system has no service manager the engine knows; start the engine by hand with «koecode serve»")
		return sys, nil, 1
	}
	return sys, m, 0
}

func serviceInstall(env *cliEnv, args []string) int {
	var o localFlags
	var listen, exe string
	var embedded bool
	fs := newLocalFlagSet(env, "service install", &o)
	fs.StringVar(&listen, "listen", "", "TCP address (host:port) for devices, or «none» not to listen")
	fs.BoolVar(&embedded, "embedded", false, "the engine of a KoeCode desktop app on Linux or Windows: «serve --embedded», restarted only on a failure, without linger; a reinstall with the same unit or task while its engine runs does not restart it")
	fs.StringVar(&exe, "exe", "", "absolute path of the koecode binary the service runs (by default, this one)")
	if fs.Parse(args) != nil || !noArgs(env, fs) {
		return 2
	}
	h := env.serviceHooks()
	// Nothing is written until these checks pass.
	if embedded && h.goos == "darwin" {
		return failWith(env, errors.New("on the Mac the KoeCode app starts its own engine: «koecode service install --embedded» is only for the desktop app on Linux and Windows"))
	}
	if exe != "" {
		if err := checkServiceExe(exe); err != nil {
			return failWith(env, err)
		}
	}
	sys, m, code := serviceManager(env, h, o, true)
	if m == nil {
		return code
	}
	sigCtx, stop := signalContext()
	defer stop()
	ctx := sigCtx

	bin := filepath.Clean(exe)
	if exe == "" {
		var err error
		if bin, err = h.binary(); err != nil {
			return failWith(env, err)
		}
	}
	dirs, sock, err := localPaths(o)
	if err != nil {
		return failWith(env, err)
	}
	spec := service.Spec{
		Binary: bin,
		Env:    serviceEnv(sys),
		LogDir: filepath.Join(dirs.State, LogsDir),
	}
	if embedded {
		// Without --listen the app's engine listens on the default address
		// (off macOS, where --embedded is refused, there is no hand-over to
		// wait for), and only while the user's setting of connections from
		// the local network is on: the app passes no address of its own.
		spec.Mode = service.ModeApp
	}
	spec.Args = serveArgs(o, listen, dirs, sock)

	if err := m.Available(ctx); err != nil {
		return failWith(env, serviceError(err))
	}
	// An engine started by hand on the same data would make the service's
	// fail and restart forever: it is stopped first.
	if pid, ok := engineOnSocket(sock); ok {
		st := m.Status(ctx)
		if !st.Active || (pid > 0 && st.PID > 0 && pid != st.PID) {
			return failWith(env, fmt.Errorf("an engine is already running outside the service on %s (pid %s): stop it first (Ctrl-C in its terminal) and run «koecode service install» again", sock, pidText(pid)))
		}
	}
	// The app's unit or task replaces the headless engine's; the headless
	// engine does not replace the app's.
	mode, ok, err := m.Installed()
	if err != nil {
		return failWith(env, serviceError(err))
	}
	if ok {
		switch {
		case mode == service.ModeApp && !embedded:
			return failWith(env, fmt.Errorf("the engine of this service belongs to the KoeCode desktop app (%s): remove it first with «koecode service uninstall» and run «koecode service install» again", m.Path()))
		case mode == service.ModeHeadless && embedded:
			fmt.Fprintf(env.stdout, "Replacing the headless engine's service (%s) with the KoeCode desktop app's engine.\n", m.Path())
		}
	}

	res, err := m.Install(ctx, spec)
	if res.AppInstalled && !embedded {
		fmt.Fprintln(env.stderr, "Warning: the KoeCode app is installed and brings its own engine; both may want the same port. If you use the app you do not need this service (or use --listen with another port).")
	}
	if err != nil {
		return failWith(env, serviceError(err))
	}
	if res.Unchanged {
		fmt.Fprintf(env.stdout, "Service already installed and running, unchanged: %s\n", m.Path())
	} else {
		fmt.Fprintf(env.stdout, "Service installed: %s\n", m.Path())
	}
	switch res.Linger {
	case service.LingerEnabled:
		fmt.Fprintln(env.stdout, "Linger enabled: the engine keeps running after you log out.")
	case service.LingerFailed:
		fmt.Fprintf(env.stderr, "Warning: linger could not be enabled, so the engine stops when your last session closes. Enable it with:\n  %s\n", res.LingerCommand)
	}

	if err := waitForEngine(ctx, o, h); err != nil {
		logPath := filepath.Join(dirs.State, LogsDir, EngineLogName)
		hint := fmt.Sprintf("See «systemctl --user status koecode», «journalctl --user -u koecode» and the engine's log (%s)", logPath)
		switch m.Kind() {
		case "launchd":
			hint = fmt.Sprintf("See the engine's log (%s), the service's output (%s) and «launchctl print %s»", logPath, filepath.Join(spec.LogDir, service.LogName), "gui/"+strconv.Itoa(sys.UID)+"/"+service.Label)
		case "schtasks":
			hint = fmt.Sprintf("See the engine's log (%s), the service's output (%s) and «schtasks /Query /TN \"%s\" /V /FO LIST»", logPath, filepath.Join(spec.LogDir, service.LogName), m.Path())
		}
		return failWith(env, fmt.Errorf("the service's engine does not answer on its socket after %d s. %s", int(h.answerTimeout.Seconds()), hint))
	}
	fmt.Fprintf(env.stdout, "The engine is running as a service (socket %s).\n", sock)
	return 0
}

// checkServiceExe checks --exe: the unit runs it as it is, so it must be an
// absolute path to an executable file.
func checkServiceExe(exe string) error {
	if !filepath.IsAbs(exe) {
		return fmt.Errorf("--exe must be an absolute path to the koecode binary, not %q", exe)
	}
	info, err := os.Stat(exe)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("--exe %s does not exist", exe)
	case err != nil:
		return fmt.Errorf("--exe %s cannot be read: %v", exe, err)
	case !info.Mode().IsRegular():
		return fmt.Errorf("--exe %s is not a file", exe)
	case !platform.IsExecutable(exe):
		return fmt.Errorf("--exe %s is not executable", exe)
	}
	return nil
}

func serviceUninstall(env *cliEnv, args []string) int {
	var o localFlags
	fs := newLocalFlagSet(env, "service uninstall", &o)
	if fs.Parse(args) != nil || !noArgs(env, fs) {
		return 2
	}
	_, m, code := serviceManager(env, env.serviceHooks(), o, false)
	if m == nil {
		return code
	}
	ctx, stop := signalContext()
	defer stop()
	removed, err := m.Uninstall(ctx)
	if err != nil {
		return failWith(env, serviceError(err))
	}
	if !removed {
		fmt.Fprintln(env.stdout, "No service was installed: nothing to remove.")
		return 0
	}
	fmt.Fprintf(env.stdout, "Service removed: %s. The engine's data is where it was.\n", m.Path())
	return 0
}

// `service status`'s codes, as systemctl and the LSB init scripts say
// them: 3, «program is not running», when the service is not running,
// installed or not; 4, «program or service status is unknown», when the
// manager could not tell whether it is installed.
const (
	exitServiceStopped = 3
	exitServiceUnknown = 4
)

// serviceStatus prints whether the service is installed and running, as
// doctor's line says it, and exits 0 only when it runs.
func serviceStatus(env *cliEnv, args []string) int {
	var o localFlags
	fs := newLocalFlagSet(env, "service status", &o)
	if fs.Parse(args) != nil || !noArgs(env, fs) {
		return 2
	}
	_, m, code := thisServiceManager(env, env.serviceHooks(), o)
	if m == nil {
		return code
	}
	ctx, stop := signalContext()
	defer stop()
	st := m.Status(ctx)
	fmt.Fprintln(env.stdout, serviceStateText(m, st))
	switch {
	case st.Active:
		return 0
	case st.Err != nil:
		return exitServiceUnknown
	}
	return exitServiceStopped
}

// serviceStateText says whether the service is installed and running.
func serviceStateText(m service.Manager, st service.Status) string {
	switch {
	case st.Active:
		return fmt.Sprintf("installed and running (%s)", m.Path())
	case st.Installed:
		return fmt.Sprintf("installed but stopped (%s)", m.Path())
	case st.Err != nil:
		return fmt.Sprintf("unknown: whether it is installed could not be read (%s): %v", m.Path(), st.Err)
	}
	return "not installed; install it with «koecode service install»"
}

// serveArgs are the flags of `serve` a service passes on: --listen when
// given, and the data folder and socket when they are not the default ones.
func serveArgs(o localFlags, listen string, dirs platform.Dirs, sock string) []string {
	var args []string
	if listen != "" {
		args = append(args, "--listen", listen)
	}
	if o.dataDir != "" {
		args = append(args, "--data-dir", dirs.Config)
	}
	if o.socket != "" {
		args = append(args, "--socket", sock)
	}
	return args
}

// serviceRun is `koecode service run`, what the Windows scheduled task
// runs: it supervises `koecode serve` with the same flags (service.
// Supervise), writing the engine's output and its starts and exits into
// the service's log, until it is ended, or, with --embedded, until the
// app's engine exits with 0. Started by the task, it first lets go of the
// console Windows made for it, so no window stays open.
func serviceRun(env *cliEnv, args []string) int {
	var o localFlags
	var listen string
	var embedded bool
	fs := newLocalFlagSet(env, "service run", &o)
	fs.StringVar(&listen, "listen", "", "TCP address (host:port) for devices, or «none» not to listen")
	fs.BoolVar(&embedded, "embedded", false, "supervise a KoeCode desktop app's engine: «serve --embedded», started again only after a failure; an exit with status 0 ends «service run»")
	if fs.Parse(args) != nil || !noArgs(env, fs) {
		return 2
	}
	dirs, sock, err := localPaths(o)
	if err != nil {
		return failWith(env, err)
	}
	bin, err := env.serviceHooks().binary()
	if err != nil {
		return failWith(env, err)
	}
	logDir := filepath.Join(dirs.State, LogsDir)
	if err := platform.EnsureDir(logDir); err != nil {
		return failWith(env, err)
	}
	logFile, err := os.OpenFile(filepath.Join(logDir, service.LogName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, platform.FileMode)
	if err != nil {
		return failWith(env, err)
	}
	defer logFile.Close()
	platform.DetachOwnConsole()
	ctx, stop := signalContext()
	defer stop()
	spec := service.RunSpec{Exe: bin, Args: serveArgs(o, listen, dirs, sock), StateDir: dirs.State, Log: logFile}
	if embedded {
		spec.Mode = service.ModeApp
	}
	err = service.Supervise(ctx, spec)
	if embedded && err == nil {
		platform.FinishConsoleRemoval(filepath.Dir(bin))
	}
	if err != nil {
		fmt.Fprintf(logFile, "%s service run: %v\n", time.Now().Format(time.RFC3339), err)
		return failWith(env, err)
	}
	return 0
}

// serviceEnv is the environment of the service: this command's shell, PATH
// and language (service.LaunchEnvVars), and what it needs to see its data.
func serviceEnv(sys service.System) map[string]string {
	env := map[string]string{"HOME": sys.Home}
	for _, k := range service.LaunchEnvVars {
		if v := sys.Getenv(k); v != "" {
			env[k] = v
		}
	}
	for _, k := range serviceXDGVars {
		if v := sys.Getenv(k); v != "" && filepath.IsAbs(v) {
			env[k] = v
		}
	}
	return env
}

// serviceError is the text of a manager's error.
func serviceError(err error) error {
	if ue, ok := errors.AsType[*service.UnavailableError](err); ok {
		switch ue.Reason {
		case service.NoGUISession:
			return fmt.Errorf("launchd has no session of this user (%s): the Mac needs the user logged in; on a Mac without a screen, turn on automatic login", ue.Detail)
		case service.NoSystemd:
			return fmt.Errorf("there is no systemd user manager (%s). This happens in containers without systemd, with OpenRC or in a shell entered with «su» (no user bus): log in over SSH or with «machinectl shell», or start the engine by hand with «koecode serve»", ue.Detail)
		}
		return errors.New("this system has no service manager the engine knows; start the engine by hand with «koecode serve»")
	}
	return fmt.Errorf("could not install or remove the service: %v", err)
}

// engineOnSocket reports whether an engine answers on sock, and its pid
// when the socket says it (0 otherwise).
func engineOnSocket(sock string) (int, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	c, err := platform.DialLocal(ctx, sock)
	if err != nil {
		return 0, false
	}
	defer c.Close()
	cred, err := platform.PeerCredentials(c)
	if err != nil {
		return 0, true
	}
	return cred.PID, true
}

func pidText(pid int) string {
	if pid <= 0 {
		return "?"
	}
	return strconv.Itoa(pid)
}

// waitForEngine waits until the engine answers on its socket as a KoeWire
// client, up to h.answerTimeout.
func waitForEngine(ctx context.Context, o localFlags, h serviceHooks) error {
	ctx, cancel := context.WithTimeout(ctx, h.answerTimeout)
	defer cancel()
	r := adminRun(nil)
	r.o.localFlags = o
	for {
		dctx, dcancel := context.WithTimeout(ctx, 2*time.Second)
		a, err := r.connect(dctx)
		dcancel()
		if err == nil {
			a.Close()
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(h.poll):
		}
	}
}
