// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"testing"
)

// TestMain gives git an identity for the commits the run service makes in
// the tests' repositories: a machine without one (a CI container) has
// none, and t.Setenv cannot be used by parallel tests. And the git the
// engine runs and the tests' own read the same configuration, none of the
// system's: Git for Windows' sets core.autocrlf, so a file one of them
// checks out with CRLF would read as changed to the other.
func TestMain(m *testing.M) {
	if real := os.Getenv(envOldGit); real != "" {
		os.Exit(oldGit(real, os.Args[1:]))
	}
	for k, v := range map[string]string{
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME":     "KoeCode Test",
		"GIT_COMMITTER_NAME":  "KoeCode Test",
		"GIT_AUTHOR_EMAIL":    "test@koecode.invalid",
		"GIT_COMMITTER_EMAIL": "test@koecode.invalid",
	} {
		_ = os.Setenv(k, v)
	}
	os.Exit(m.Run())
}

// envOldGit, when set, makes this test binary a git before 2.36: the real
// git it names, but one that takes `worktree … -z` for a usage error.
const envOldGit = "KOECODE_TEST_OLD_GIT"

// oldGit runs args as envOldGit's git does and returns its exit status.
func oldGit(real string, args []string) int {
	if slices.Contains(args, "worktree") && slices.Contains(args, "-z") {
		fmt.Fprintln(os.Stderr, "error: unknown switch `z'")
		return 129
	}
	cmd := exec.Command(real, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return exit.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
