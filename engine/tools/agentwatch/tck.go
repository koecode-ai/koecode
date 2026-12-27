// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/testutil/fakeacp/tck"
)

// tckRun installs the latest release of each of tck.Agents in a folder of
// its own, as the canary does, and runs acp-tck against them with the
// scripted model (internal/testutil/fakeacp/tck, docs/agent-tests.md,
// «ACP conformance»). Each agent's summary goes to summary (the job's,
// through tck.EnvSummary) when it is set. It is informative: an agent
// that does not conform is no error; one that cannot be installed, or a
// kit that cannot run, is.
func tckRun(ctx context.Context, n *network, run runner, root, summary string, log io.Writer) error {
	job, err := os.MkdirTemp("", "agent-tck-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(job)
	env := withoutEnv(os.Environ(), tck.EnvSummary)
	if summary != "" {
		env = append(env, tck.EnvSummary+"="+summary)
	}
	var ids []string
	var errs []error
	for _, id := range tck.Agents {
		a, ok := findRecorded(id)
		if !ok {
			errs = append(errs, fmt.Errorf("%s: no recorded agent to install", id))
			continue
		}
		version, err := n.latestRecorded(ctx, a)
		if err == nil {
			var bin string
			bin, err = install(ctx, n, run, a, version, filepath.Join(job, id))
			name := "KOECODE_" + strings.ToUpper(id) + "_BIN"
			env = append(withoutEnv(env, name), name+"="+bin)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.name, err))
			continue
		}
		fmt.Fprintf(log, "acp-tck: %s %s\n", a.name, version)
		ids = append(ids, id)
	}
	if len(ids) > 0 {
		out, err := run(ctx, root, env, "go", "test", "-count=1", "-timeout", "90m", "-tags", "acp_tck",
			"-run", "^TestTCK$/^("+strings.Join(ids, "|")+")$", "-v", "./internal/testutil/fakeacp/tck/")
		fmt.Fprint(log, out)
		if err != nil {
			errs = append(errs, fmt.Errorf("acp-tck could not run: %w", err))
		}
	}
	return errors.Join(errs...)
}
