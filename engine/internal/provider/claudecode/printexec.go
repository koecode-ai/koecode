// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"errors"
	"io/fs"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/term"
)

// runnable is the CLI a plan agent of job runs, checked before the login
// shell runs it: the shell would say only in its own words, which each
// shell words its own way, that the CLI is not there or cannot be
// executed. The check is the provider's, the CLI telling its version read
// once per install (installedVersions), so a plan agent of an install
// already read runs no CLI before its own: a CLI that is not found is the
// agent not installed (an error that wraps provider.ErrAgentNotInstalled);
// one that does not start, because the system refuses to execute it or it
// is not a program the engine starts, cannot run
// (*provider.CannotRunError). One that started can run, whatever it
// answered.
func (r *PrintRunner) runnable(job provider.PrintJob) (string, error) {
	name := cliExecutable(r.opts.Executable)
	exe := findCLI(r.opts.Shell, name, job.PathPrepend)
	if exe == "" {
		return "", provider.AgentNotFoundStartError(Name, name, fs.ErrNotExist)
	}
	_, err := installedVersions.version(context.Background(), r.opts.Shell, exe, r.opts.Env, r.log)
	if _, ok := errors.AsType[*term.NotStartedError](err); ok {
		err = provider.ExecError(Name, "", err)
		if errors.Is(err, provider.ErrAgentNotInstalled) {
			return "", provider.AgentNotFoundStartError(Name, name, err)
		}
		return "", err
	}
	return exe, nil
}

// findCLI is the path of the CLI name, the one search of the provider:
// name itself when it is a path to a file, else the program of that name
// in the folders put first in the agent's PATH (pathPrepend), then in the
// user's PATH as the login shell sets it, and then where its installer puts
// it, by the rule of what the engine starts (term.FindIn, term.LookPath).
// "" when there is none.
func findCLI(shell, name string, pathPrepend []string) string {
	if platform.HasDir(name) {
		if platform.IsFile(name) {
			return name
		}
		return ""
	}
	if exe := term.FindIn(pathPrepend, name); exe != "" {
		return exe
	}
	return lookCLI(shell, name).Exe
}

// lookCLI is term.Find for the CLI name, within the lookup's limit.
func lookCLI(shell, name string) term.Found {
	ctx, cancel := context.WithTimeout(context.Background(), agentkit.LookupTimeout)
	defer cancel()
	return term.Find(ctx, shell, name, nil)
}
