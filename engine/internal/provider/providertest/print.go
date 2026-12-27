// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/printrun"
)

// PrintRunner is the plan-agent runner of the providers driven through
// their session (the core, printrun.Runner, with agentkit's driver)
// driving p's sessions on the rig's host, each job under its owner
// run/<job id>, which ends with the job. tune, when given, changes the
// options before the runner is made (its clock, its limits).
func (r *Rig) PrintRunner(p provider.Provider, tune ...func(*agentkit.PrintOptions)) *printrun.Runner {
	owner := func(id string) host.Owner { return host.Owner{Kind: host.OwnerRun, ID: id} }
	opts := agentkit.PrintOptions{
		Provider: p, Name: "Fake", StateDir: r.State, Check: 20 * time.Millisecond,
		Spawner: func(id string) (provider.Spawner, error) {
			if err := r.Procs.Open(owner(id)); err != nil {
				return nil, err
			}
			return r.Procs.For(owner(id)), nil
		},
		End: func(id string) { _ = r.Procs.CloseOwner(r.T.Context(), owner(id)) },
	}
	for _, f := range tune {
		f(&opts)
	}
	return agentkit.NewPrintRunner(opts)
}

// RunJob launches job on pr, calls during (when not nil) and waits for the
// job's exit; the job must not run after it.
func (r *Rig) RunJob(pr *printrun.Runner, job provider.PrintJob, during func()) provider.PrintExit {
	r.T.Helper()
	if job.Dir == "" {
		job.Dir = r.Cwd
	}
	exits := make(chan provider.PrintExit, 1)
	if err := pr.Launch(job, func(e provider.PrintExit) { exits <- e }); err != nil {
		r.T.Fatal(err)
	}
	if during != nil {
		during()
	}
	select {
	case e := <-exits:
		if pr.Running(job.ID) {
			r.T.Error("the job still runs after its exit")
		}
		return e
	case <-time.After(20 * time.Second):
		r.T.Fatal("the plan agent never ended")
	}
	return provider.PrintExit{}
}
