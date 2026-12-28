// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// koecode doctor: what the engine needs from this machine,
// one line per check (internal/doctor), and the state of the service. It
// works with or without the engine running and ends within its timeout.

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
	"time"

	"koecode.ai/engine/internal/doctor"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/service"
)

// doctorHooks is what `koecode doctor` takes from the machine; tests
// replace it.
type doctorHooks struct {
	// config fills the checks' hooks (doctor.WithSystem).
	config func(doctor.Config) doctor.Config
	// timeout bounds the whole command (under 10 s).
	timeout time.Duration
	// serviceTimeout bounds the question to the service manager.
	serviceTimeout time.Duration
}

// machineDoctorHooks are this machine's own.
func machineDoctorHooks() doctorHooks {
	return doctorHooks{
		config:         doctor.WithSystem,
		timeout:        8 * time.Second,
		serviceTimeout: 3 * time.Second,
	}
}

func doctorCommand(env *cliEnv, args []string) int {
	var o localFlags
	var listen string
	fs := newLocalFlagSet(env, "doctor", &o)
	fs.StringVar(&listen, "listen", DefaultListen, "TCP address (host:port) for devices, or «none» not to listen")
	if fs.Parse(args) != nil || !noArgs(env, fs) {
		return 2
	}
	dirs, err := dataDirs(o.dataDir, false)
	if err != nil {
		return failWith(env, err)
	}
	svc, doc := env.serviceHooks(), env.doctorHooks()
	sys := svc.system()
	cfg := doctor.Config{
		ListenAddr: listen,
		DataDir:    dirs.State,
		Elevated:   svc.elevated(),
		User:       sys.User,
		Environ:    os.Environ(),
		ServiceEnv: envList(serviceEnv(sys)),
	}
	if id, err := identity.ReadEngineID(dirs.Config); err == nil {
		cfg.EngineID = id
	}
	cfg = doc.config(cfg)

	sigCtx, stop := signalContext()
	defer stop()
	ctx, cancel := context.WithTimeout(sigCtx, doc.timeout)
	defer cancel()

	var results []doctor.Result
	var svcLine doctor.Result
	var wg sync.WaitGroup
	wg.Go(func() { results = doctor.Run(ctx, cfg) })
	wg.Go(func() { svcLine = serviceLine(ctx, sys, svc, doc) })
	wg.Wait()
	if path, err := platform.ConsoleRuntime(); err != nil {
		results = append(results, doctor.Result{Name: "ConPTY", Status: doctor.Fail, Detail: err.Error(), Fix: "Reinstall the Windows engine."})
	} else if path != "" {
		results = append(results, doctor.Result{Name: "ConPTY", Status: doctor.OK, Detail: path})
	}

	for _, r := range append(results, svcLine) {
		printDoctorLine(env.stdout, r)
	}
	fmt.Fprintln(env.stdout)
	fails, warns := 0, 0
	for _, r := range results {
		switch r.Status {
		case doctor.Fail:
			fails++
		case doctor.Warn:
			warns++
		}
	}
	switch {
	case fails > 0:
		fmt.Fprintf(env.stdout, "Failures: %d. The engine will not work well until they are fixed.\n", fails)
	case warns > 0:
		fmt.Fprintf(env.stdout, "No failures (warnings: %d).\n", warns)
	default:
		fmt.Fprintln(env.stdout, "Everything the engine needs is there.")
	}
	if doctor.Failed(results) {
		return 1
	}
	return 0
}

// serviceLine is the state of the engine's service: information only, it
// never fails doctor.
func serviceLine(ctx context.Context, sys service.System, svc serviceHooks, doc doctorHooks) doctor.Result {
	r := doctor.Result{Name: "service", Status: doctor.Info}
	m, err := svc.manager(sys)
	if err != nil {
		r.Detail = fmt.Sprintf("not available: %s", err)
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, doc.serviceTimeout)
	defer cancel()
	r.Detail = serviceStateText(m, m.Status(ctx))
	return r
}

func printDoctorLine(w io.Writer, r doctor.Result) {
	fmt.Fprintf(w, "%-8s %s: %s\n", "["+doctorStatusText(r.Status)+"]", r.Name, r.Detail)
	if r.Fix != "" {
		fmt.Fprintf(w, "%-8s what to do: %s\n", "", r.Fix)
	}
}

func doctorStatusText(s doctor.Status) string {
	switch s {
	case doctor.Info:
		return "info"
	case doctor.Warn:
		return "warn"
	case doctor.Fail:
		return "FAIL"
	}
	return "ok"
}

// envList is env as KEY=value lines, in order.
func envList(env map[string]string) []string {
	list := make([]string, 0, len(env))
	for k, v := range env {
		list = append(list, k+"="+v)
	}
	sort.Strings(list)
	return list
}
