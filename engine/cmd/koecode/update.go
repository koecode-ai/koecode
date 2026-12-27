// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// koecode update: with the
// engine stopped the command updates the binary itself, in this process;
// the next start of the engine is the new version's
// trial.

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/release"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
)

// updateCommandTimeout bounds a whole update: manifest, download of the
// binary and its trial run.
const updateCommandTimeout = 10 * time.Minute

// updateCmdHooks replaces, in tests of the command run in the test
// process, what it takes from the process: the binary, its version and
// start, the key it trusts and the environment. Nil outside tests: a
// release binary only ever trusts its embedded keys.
type updateCmdHooks struct {
	exe     string
	version string
	started time.Time
	key     ed25519.PublicKey
	getenv  func(string) string
	http    *http.Client
}

type updateOptions struct {
	local localFlags
	check bool
	// now: with the engine running, it applies at once.
	now bool
}

// updateCommand is `koecode update [--check] [--now]`.
func updateCommand(env *cliEnv, args []string) int {
	var o updateOptions
	fs := newLocalFlagSet(env, "update", &o.local)
	fs.BoolVar(&o.check, "check", false, "only report: download and change nothing")
	fs.BoolVar(&o.now, "now", false, "with the engine running, apply at once even with turns, permissions or plans under way")
	if fs.Parse(args) != nil || !noArgs(env, fs) {
		return 2
	}
	return runUpdate(env, o)
}

func runUpdate(env *cliEnv, o updateOptions) int {
	h := updateCmdHooks{version: version, started: processStart, getenv: os.Getenv}
	if env.hooks.update != nil {
		t := *env.hooks.update
		h.exe, h.key, h.http = t.exe, t.key, t.http
		if t.version != "" {
			h.version = t.version
		}
		if !t.started.IsZero() {
			h.started = t.started
		}
		if t.getenv != nil {
			h.getenv = t.getenv
		}
	}
	dirs, err := dataDirs(o.local.dataDir, false)
	if err != nil {
		return failWith(env, err)
	}
	exe := h.exe
	if exe == "" {
		if exe, err = os.Executable(); err != nil {
			return failWith(env, err)
		}
	}
	if real, err := updater.ResolveExe(exe); err == nil {
		exe = real
	}

	// The app's engine is the app's.
	if updater.InsideApp(exe) {
		return updateDisabled(env, o, h.version, updater.Disabled(exe, false, h.version))
	}
	settings, err := updater.ReadSettings(dirs.Config)
	if err != nil {
		return failWith(env, fmt.Errorf("cannot read the update settings %s: %v", filepath.Join(dirs.Config, updater.SettingsFile), err))
	}

	// With the engine running, the engine applies it: once it is idle, or
	// at once with --now. Whether its updater is on is the
	// engine's to say.
	if !o.check {
		sock, err := socketPath(o.local.socket, dirs)
		if err != nil {
			return failWith(env, err)
		}
		if platform.LocalAnswers(sock, time.Second) {
			return updateViaEngine(env, o, sock)
		}
	}

	var keys []ed25519.PublicKey
	if h.key == nil {
		if derr := updater.Disabled(exe, false, h.version); derr != nil {
			return updateDisabled(env, o, h.version, derr)
		}
		if keys, err = updater.EmbeddedKeys(); err != nil {
			return updateDisabled(env, o, h.version, err)
		}
	} else if _, verr := release.ParseVersion(h.version); verr != nil {
		return updateDisabled(env, o, h.version, &updater.Error{Kind: updater.ErrDevBuild, Err: verr})
	} else {
		keys = []ed25519.PublicKey{h.key}
	}

	u, err := updater.New(updater.Config{
		Base:     settings.BaseFor(h.getenv),
		Keys:     keys,
		Version:  h.version,
		Exe:      exe,
		StateDir: dirs.State,
		HTTP:     h.http,
	})
	if err != nil {
		return updateFailed(env, err, "")
	}
	ctx, stop := signalContext()
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, updateCommandTimeout)
	defer cancel()

	fmt.Fprintf(env.stdout, "Installed version: %s\n", h.version)
	if o.check {
		return updateCheck(ctx, env, u, dirs.State)
	}
	return updateApply(ctx, env, u, dirs.State, h)
}

// updateViaEngine asks the running engine to apply the newer
// version (engine.update_apply): once it is idle, or at once with --now,
// when it exits for its service manager to start the new version.
func updateViaEngine(env *cliEnv, o updateOptions, sock string) int {
	fmt.Fprintf(env.stdout, "The engine is running at %s: asking it to apply the update\n", sock)
	r := adminRun(env)
	r.o.localFlags = o.local
	// A forced update downloads the binary before it answers.
	return r.withEngine(updateCommandTimeout, func(ctx context.Context, a *client.Conn) int {
		st, err := client.Call(ctx, a, koewire.RPCEngineUpdateStatus, &koewire.EngineUpdateStatusParams{})
		if err != nil {
			return r.fail(err)
		}
		fmt.Fprintf(env.stdout, "Installed version: %s\n", st.Installed)
		if st.Disabled != nil {
			return updateFailed(env, &updater.Error{Kind: disabledKind(*st.Disabled)}, "")
		}
		params := &koewire.EngineUpdateApplyParams{}
		if o.now {
			params.Force = &o.now
		}
		res, err := client.Call(ctx, a, koewire.RPCEngineUpdateApply, params)
		if re, ok := errors.AsType[*koewire.RPCError](err); ok && re.Code != koewire.RPCErrorCodeUnauthorized {
			fmt.Fprintf(env.stderr, "error: the engine did not apply the update: %s\n", re.Message)
			return 1
		}
		if err != nil {
			return r.fail(err)
		}
		switch res.Outcome {
		case koewire.EngineUpdateOutcomeUpToDate:
			fmt.Fprintln(env.stdout, "The engine is up to date")
		case koewire.EngineUpdateOutcomeNow:
			fmt.Fprintf(env.stdout, "The engine installed version %s and restarts now; the sessions come back when it starts\n", orEmpty(res.Available))
		default:
			fmt.Fprintf(env.stdout, "The engine will apply version %s as soon as it is idle (no turns, permissions or plans under way)\n", orEmpty(res.Available))
		}
		return 0
	})
}

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// disabledKind is the updater's kind of why it is off, from the wire.
func disabledKind(d koewire.EngineUpdateDisabled) updater.Kind {
	switch d {
	case koewire.EngineUpdateDisabledManagedByApp:
		return updater.ErrManagedByApp
	case koewire.EngineUpdateDisabledDevBuild:
		return updater.ErrDevBuild
	}
	return updater.ErrNotConfigured
}

// updateCheck is --check: the versions and whether there is an update; it
// downloads no binary and changes nothing.
func updateCheck(ctx context.Context, env *cliEnv, u *updater.Updater, stateDir string) int {
	c, err := u.Check(ctx)
	if err != nil {
		return updateFailed(env, err, u.Platform())
	}
	fmt.Fprintf(env.stdout, "Latest version: %s\n", c.Available)
	switch {
	case !c.Newer:
		fmt.Fprintln(env.stdout, "The engine is up to date")
	case c.Artifact == nil:
		fmt.Fprintf(env.stdout, "There is no binary for this system (%s): nothing was changed\n", c.Platform)
	default:
		fmt.Fprintf(env.stdout, "An update from %s to %s is available: apply it with «koecode update»\n", c.Installed, c.Available)
	}
	printLastRollback(env.stdout, stateDir)
	return 0
}

// updateApply checks, downloads, verifies and swaps in the newer
// version under the update lock.
func updateApply(ctx context.Context, env *cliEnv, u *updater.Updater, stateDir string, h updateCmdHooks) int {
	// Another update that swapped the binary while this process ran makes
	// it the old binary: Apply refuses to update over the new one.
	res, err := u.Apply(ctx, updater.ApplyOptions{Running: h.version, Started: h.started})
	if err != nil {
		if updater.KindOf(err) == updater.ErrPending {
			if m := updater.PendingFor(stateDir, u.Exe(), h.version, h.started); m != nil {
				return updateFailed(env, err, m.To)
			}
		}
		return updateFailed(env, err, u.Platform())
	}
	fmt.Fprintf(env.stdout, "Latest version: %s\n", res.Check.Available)
	if res.UpToDate {
		fmt.Fprintln(env.stdout, "The engine is up to date")
		return 0
	}
	fmt.Fprintf(env.stdout, "Engine updated from version %s to %s\n", res.Marker.From, res.Marker.To)
	fmt.Fprintf(env.stdout, "The new version is tried on the engine's next start: unless it is running within %s, it goes back to %s by itself\n", updater.Deadline(), res.Marker.From)
	return 0
}

// printLastRollback says the last rollback, if any.
func printLastRollback(w io.Writer, stateDir string) {
	r, err := updater.ReadRollback(stateDir)
	if err != nil || r == nil {
		return
	}
	fmt.Fprintf(w, "Last rollback: version %s %s; back to %s (%s)\n", r.Version, rollbackReason(r.Reason), r.RestoredTo, r.At.Local().Format("2006-01-02 15:04"))
}

// updateDisabled answers for a binary the updater does nothing for:
// --check reports it and succeeds; an update is refused.
func updateDisabled(env *cliEnv, o updateOptions, installed string, err error) int {
	if o.check {
		fmt.Fprintf(env.stdout, "Installed version: %s\n", installed)
		fmt.Fprintln(env.stdout, updateErrorText(err, ""))
		return 0
	}
	return updateFailed(env, err, "")
}

// updateFailed says why nothing was updated, with
// the detail for the curious, and returns 1.
func updateFailed(env *cliEnv, err error, arg string) int {
	fmt.Fprintf(env.stderr, "error: %v\n", updateErrorText(err, arg))
	switch updater.KindOf(err) {
	case updater.ErrNotConfigured, updater.ErrDevBuild, updater.ErrManagedByApp, updater.ErrPending, 0:
	default:
		var e *updater.Error
		if errors.As(err, &e) && e.Err != nil {
			fmt.Fprintf(env.stderr, "Detail: %v\n", e.Err)
		}
	}
	return 1
}

// updateErrorText is the text of an update error of a kind. arg is the
// platform for ErrNoPlatform and the pending version for ErrPending.
func updateErrorText(err error, arg string) string {
	switch updater.KindOf(err) {
	case updater.ErrNotConfigured:
		return "updates are not configured in this binary (it has no release key): nothing was downloaded"
	case updater.ErrDevBuild:
		return "this is a development build: it neither checks for nor applies updates"
	case updater.ErrManagedByApp:
		return "this engine is part of a KoeCode desktop app: " + updater.DesktopAppUpdates
	case updater.ErrPending:
		return fmt.Sprintf("an update to version %s is already installed and waits for the engine's next start", arg)
	case updater.ErrFetch:
		return "the manifest could not be downloaded: nothing was changed"
	case updater.ErrBadSignature:
		return "the manifest's signature is not valid for this binary's key: nothing was changed"
	case updater.ErrBadManifest:
		return "the signed manifest cannot be used: nothing was changed"
	case updater.ErrWrongChannel:
		return "the manifest received is of another channel: nothing was changed"
	case updater.ErrNoPlatform:
		return fmt.Sprintf("there is no binary for this system (%s): nothing was changed", arg)
	case updater.ErrNotWritable:
		return "the binary's directory cannot be written: update it as the user who installed it, or reinstall it in a directory of yours; nothing was downloaded"
	case updater.ErrDownload:
		return "the new binary could not be downloaded: the download was deleted and the engine did not change"
	case updater.ErrSize:
		return "the downloaded binary's size is not the manifest's: it was deleted and the engine did not change"
	case updater.ErrHash:
		return "the downloaded binary's SHA-256 is not the manifest's: it was deleted and the engine did not change"
	case updater.ErrPreflight:
		return "the downloaded binary does not run or does not say the announced version: it was deleted and the engine did not change"
	case updater.ErrInstall:
		return "the binary could not be swapped: the engine did not change"
	}
	return err.Error()
}
