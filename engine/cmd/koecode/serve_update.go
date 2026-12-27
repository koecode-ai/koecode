// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"crypto/ed25519"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/service"
	"koecode.ai/engine/internal/updater"
)

// processStart is when this process started: the watchdog's deadline counts
// from it.
var processStart = time.Now()

// updateHooks replaces what the update's trial takes from the process, in
// tests: the binary, its version, when it started, the watchdog's deadline
// and how the process exits.
type updateHooks struct {
	exe      string
	version  string
	started  time.Time
	deadline time.Duration
	exit     func(code int)
	// key is the key the engine's checks trust (a key made by the test);
	// with it the engine's updater is on even without a release key.
	key ed25519.PublicKey
	// getenv replaces os.Getenv for the update's settings
	// (KOECODE_UPDATE_BASE) and the service manager's detection.
	getenv func(string) string
	// http is the client of the checks.
	http *http.Client
	// checkDelay and checkInterval time the periodic checks (shortened
	// only in tests).
	checkDelay, checkInterval time.Duration
	// drained, when set, is called by the applier with the turn gate
	// draining, before its final idle check (tests hold it there).
	drained func()
	// checked, when set, is called by an engine.update_apply without
	// force between its check of the channel and taking the request, with
	// the engine's applier (tests run the applier there).
	checked func(*applier)
	// now, when set, is the applier's clock (a test's that never moves:
	// the applier waits on change signals, never on a clock).
	now func() time.Time
}

// rolledBackError ends a start that restored the previous binary: the
// engine exits so the service manager starts it.
type rolledBackError struct {
	r *updater.Rollback
}

func (e *rolledBackError) Error() string {
	return fmt.Sprintf("update to %s rolled back to %s (%s)", e.r.Version, e.r.RestoredTo, e.r.Reason)
}

// rolledBackMessage says which version was rolled back, why and to which.
func rolledBackMessage(r *updater.Rollback) string {
	return fmt.Sprintf("Version %s %s: back to %s, which the service manager will start again", r.Version, rollbackReason(r.Reason), r.RestoredTo)
}

// rollbackReason words a rollback's saved reason code (crash_loop or
// deadline) as the rest of an English sentence about the version.
func rollbackReason(reason updater.Reason) string {
	if reason == updater.ReasonCrashLoop {
		return "failed to start several times in a row"
	}
	return "was not running in time"
}

// updateBoot is the update's part of a start: serveCommand does it before
// anything else (bootUpdates), even before it parses its flags, and
// startEngine carries it on (armUpdate).
type updateBoot struct {
	// exe is the binary's real path, "" when unknown (the marker is then
	// not read); version its version.
	exe, version string
	started      time.Time
	deadline     time.Duration
	exit         func(code int)
	// off is why the updater is off (updater.Disabled), nil when it is on.
	off error
	// supervised: started by the unit or LaunchAgent of `koecode service
	// install` (service.Supervised).
	supervised bool
	// stateDir is where the marker was read.
	stateDir string
	// res is what updater.Boot did; nil when the marker was not read.
	res *updater.BootResult
	// warn is why the marker was not read, for the log.
	warn error
}

// bootUpdates reads the update marker as the very first thing serve does:
// before its flags are parsed, its folders made or its log opened, so a
// new version that fails at any of those steps has counted its start and
// goes back to the previous one after MaxAttempts. The data directory
// comes from args, scanned as the flag package would read it. It also
// takes the service manager's mark out of the environment, so no process
// the engine starts inherits it. A desktop app's engine (embedded, or a
// binary inside the Mac app's .app) is the app's to update: it reads no
// marker.
func bootUpdates(args []string, h *updateHooks) *updateBoot {
	b := &updateBoot{version: version, started: processStart, deadline: updater.Deadline(), exit: os.Exit}
	getenv := os.Getenv
	exe := ""
	var key ed25519.PublicKey
	if h != nil {
		exe, key = h.exe, h.key
		if !h.started.IsZero() {
			b.started = h.started
		}
		if h.version != "" {
			b.version = h.version
		}
		if h.deadline > 0 {
			b.deadline = h.deadline
		}
		if h.exit != nil {
			b.exit = h.exit
		}
		if h.getenv != nil {
			getenv = h.getenv
		}
	}
	b.supervised = service.Supervised(getenv)
	_ = os.Unsetenv(service.SupervisedEnv)
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			b.warn = fmt.Errorf("no executable path: %w", err)
			b.off = err
			return b
		}
	}
	path, err := updater.ResolveExe(exe)
	if err != nil {
		b.warn = fmt.Errorf("executable path %s not resolved: %w", exe, err)
		b.off = err
		return b
	}
	b.exe = path
	b.off = updater.Disabled(path, scanBoolFlag(args, "embedded"), b.version)
	if key != nil && updater.KindOf(b.off) == updater.ErrNotConfigured {
		// A test's engine trusts the test's key.
		b.off = nil
	}
	if updater.KindOf(b.off) == updater.ErrManagedByApp {
		return b
	}
	dirs, err := platform.DefaultDirs(scanFlag(args, "data-dir"))
	if err != nil {
		b.warn = fmt.Errorf("data directory not resolved: %w", err)
		return b
	}
	b.stateDir = dirs.State
	res := updater.Boot(dirs.State, b.version, path, time.Now())
	b.res = &res
	return b
}

// rolledBack is the rollback a start did, nil when it did none: the
// engine exits so the service manager starts the previous version.
func (b *updateBoot) rolledBack() *updater.Rollback {
	if b.res == nil || b.res.Action != updater.BootRollback {
		return nil
	}
	return b.res.Rollback
}

// attrs are the log attributes of the start's decision.
func (b *updateBoot) attrs() []any {
	res := b.res
	attrs := []any{"action", res.Action.String(), "detail", res.Detail, "version", b.version}
	if res.Marker != nil {
		attrs = append(attrs, "from", res.Marker.From, "to", res.Marker.To, "attempts", res.Marker.Attempts)
	}
	if res.Err != nil {
		attrs = append(attrs, "err", res.Err)
	}
	return attrs
}

// logRollback writes a start's rollback into the engine's log, which is
// not open yet when it happens.
func (b *updateBoot) logRollback() {
	if b.stateDir == "" {
		return
	}
	f, _, err := openEngineLog(b.stateDir)
	if err != nil {
		return
	}
	defer f.Close()
	slog.New(slog.NewJSONHandler(f, nil)).Warn("update: rolled back at start", b.attrs()...)
}

// scanFlag is the value of the string flag name in args, read as the flag
// package reads it (-name v, --name v, -name=v, --name=v; nothing after
// "--" or the first argument that is not a flag), or "".
func scanFlag(args []string, name string) string {
	v, _ := scan(args, name, false)
	return v
}

// scanBoolFlag is whether the bool flag name is set in args (-name,
// --name, -name=true…).
func scanBoolFlag(args []string, name string) bool {
	v, ok := scan(args, name, true)
	if !ok {
		return false
	}
	b, err := strconv.ParseBool(v)
	return err == nil && b
}

// scan reads serve's flags as the flag package would: the value of another
// of serve's flags that takes one (--data-dir X) is skipped, not taken for
// the first argument that is not a flag, so that serve --data-dir X
// --embedded is embedded.
func scan(args []string, name string, isBool bool) (string, bool) {
	fs := serveFlagSet(&serveOptions{})
	val, found := "", false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" || len(a) < 2 || a[0] != '-' {
			break
		}
		a = strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		k, v, hasValue := strings.Cut(a, "=")
		if k != name {
			if f := fs.Lookup(k); f != nil && !hasValue && !isBoolFlag(f) && i+1 < len(args) {
				i++
			}
			continue
		}
		found = true
		switch {
		case hasValue:
			val = v
		case isBool:
			val = "true"
		case i+1 < len(args):
			i++
			val = args[i]
		}
	}
	return val, found
}

// isBoolFlag is whether f takes no value (-name alone), as for the flag
// package.
func isBoolFlag(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

// armUpdate carries on the start's update decision once the engine's log
// is open: it logs it and, for a version on trial, arms the watchdog,
// which restores the previous binary and exits when the start makes no
// progress for the deadline before confirmUpdate (updateProgress).
func (e *engine) armUpdate(b *updateBoot, stderr io.Writer) error {
	e.updateOff, e.updateExe, e.updateVersion, e.updateStarted, e.supervised = b.off, b.exe, b.version, b.started, b.supervised
	switch {
	case b.warn != nil:
		e.log.Warn("update: the marker was not read", "err", b.warn)
		return nil
	case updater.KindOf(b.off) == updater.ErrManagedByApp:
		e.log.Info("update: disabled, "+updater.DesktopAppUpdates, "exe", b.exe)
		return nil
	case b.res == nil:
		return nil
	case b.stateDir != e.dirs.State:
		// The scan of the flags read another data directory than the
		// flags did: nothing the start decided applies to this one.
		e.log.Error("update: the marker was read in another data directory; the watchdog is not armed", "read", b.stateDir, "state", e.dirs.State)
		return nil
	}
	if b.off != nil {
		e.log.Info("update: disabled", "reason", updater.KindOf(b.off).String(), "version", b.version)
	}
	res, attrs := b.res, b.attrs()
	switch res.Action {
	case updater.BootClean, updater.BootBusy:
		if res.Err != nil {
			e.log.Warn("update: start", attrs...)
		}
	case updater.BootRollback:
		if res.Rollback == nil {
			e.log.Error("update: crash loop, but the previous binary could not be restored; starting as is", attrs...)
			return nil
		}
		// serveCommand ends a start that rolled back before startEngine.
		return &rolledBackError{r: res.Rollback}
	case updater.BootArm:
		e.log.Info("update: on trial", append(attrs, "deadline", b.deadline.String())...)
		fmt.Fprintf(stderr, "Trying version %s (start %d of %d); back to %s unless it is running within %s\n", res.Marker.To, res.Marker.Attempts, updater.MaxAttempts, res.Marker.From, b.deadline)
		e.watchdog = updater.Arm(updater.WatchdogConfig{
			StateDir: b.stateDir,
			Marker:   res.Marker,
			Started:  b.started,
			Deadline: b.deadline,
			Expired: func(r *updater.Rollback, err error) {
				if r == nil {
					e.log.Error("update: deadline passed without confirming, but the previous binary could not be restored", "to", res.Marker.To, "err", err)
					return
				}
				if err != nil {
					e.log.Warn("update: rolled back, but not all of it was saved", "err", err)
				}
				e.log.Warn("update: deadline passed without confirming; rolled back, exiting", "version", r.Version, "restored_to", r.RestoredTo, "reason", string(r.Reason))
				fmt.Fprintln(stderr, rolledBackMessage(r))
				b.exit(1)
			},
		})
		// Unconfirmed when the engine stops (a start that failed): the
		// next start counts it.
		e.onStop("watchdog", func(stopping) { e.watchdog.Stop() })
	default:
		e.log.Info("update: start", attrs...)
	}
	return nil
}

// updateProgress tells the watchdog of a version on trial that the start
// moved on a step: a slow machine is not taken for a hung version.
func (e *engine) updateProgress() {
	if e.watchdog != nil {
		e.watchdog.Progress()
	}
}

// confirmUpdate confirms the version on trial once the engine listens on
// its socket and has recovered its sessions: the marker and the copy of
// the previous binary go.
func (e *engine) confirmUpdate(stderr io.Writer) {
	if e.watchdog == nil {
		return
	}
	m := e.watchdog.Marker()
	ok, err := e.watchdog.Confirm()
	switch {
	case !ok:
		// The deadline came first: the previous binary is back and the
		// process is exiting.
	case err != nil:
		e.log.Warn("update: confirmed, but its files were not all removed", "to", m.To, "err", err)
	default:
		e.log.Info("update: confirmed", "from", m.From, "to", m.To, "attempts", m.Attempts)
		fmt.Fprintf(stderr, "Update to version %s confirmed\n", m.To)
	}
}

// startUpdates makes the engine's update service: the status of
// engine.update_status and, unless the updater is off, the periodic checks
// of the channel, which tell the clients when a newer version is out. Run
// with runUpdates once the engine listens.
func (e *engine) startUpdates(h *updateHooks) {
	getenv := os.Getenv
	var keys []ed25519.PublicKey
	var client *http.Client
	var delay, interval time.Duration
	if h != nil {
		if h.getenv != nil {
			getenv = h.getenv
		}
		client, delay, interval = h.http, h.checkDelay, h.checkInterval
		if h.key != nil {
			keys = []ed25519.PublicKey{h.key}
		}
	}
	off := e.updateOff
	if off == nil && keys == nil {
		var err error
		if keys, err = updater.EmbeddedKeys(); err != nil {
			off = err
		}
	}
	if off == nil && e.updateExe == "" {
		// The marker was not read (no executable path): nothing to update.
		off = &updater.Error{Kind: updater.ErrNotConfigured, Err: fmt.Errorf("no executable path")}
	}
	e.updates = updater.NewService(updater.ServiceConfig{
		Updater: updater.Config{
			Keys:     keys,
			Version:  e.updateVersion,
			Exe:      e.updateExe,
			StateDir: e.dirs.State,
			HTTP:     client,
		},
		ConfigDir:  e.dirs.Config,
		Getenv:     getenv,
		Disabled:   off,
		Supervised: e.supervised,
		Delay:      delay,
		Interval:   interval,
		OnAvailable: func(c *updater.Check) {
			e.log.Info("update: newer version available; telling the clients", "installed", c.Installed, "available", c.Available)
			if err := e.srv.NoticeUpdateAvailable(c.Available); err != nil {
				e.log.Warn("update: notice not sent", "err", err)
			}
		},
		// Under a service manager, a newer version is applied once the
		// engine is idle; one that failed is tried again after the next
		// check. e.apply is set below; the checks run from runUpdates.
		OnChecked: func(*updater.Check) { e.apply.poke() },
		Log:       e.log,
	})
	e.srv.SetUpdates(e.updates)
	e.apply = newApplier(e)
	if h != nil {
		e.apply.drained, e.apply.checked = h.drained, h.checked
		if h.now != nil {
			e.apply.now = h.now
		}
	}
	e.apply.register(e.srv.Registry())
}

// runUpdates starts the periodic checks and the watch for pending updates
// and restarts; its closer, "updates", ends them.
func (e *engine) runUpdates() {
	ctx, cancel := context.WithCancel(context.Background())
	e.onStop("updates", func(stopping) {
		cancel()
		// A staged download is never installed by a later process.
		e.apply.stop()
	})
	e.apply.watch()
	go e.apply.run(ctx)
	if !e.updates.Enabled() {
		return
	}
	go e.updates.Run(ctx)
}
