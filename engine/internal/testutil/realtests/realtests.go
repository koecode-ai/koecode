// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package realtests holds the tests that run a real agent CLI
// (docs/agent-tests.md, «The real tests»): which they are, in the order
// to run them, how each one is turned on, whether it spends the account's
// quota, and its budget of prompts. A real test starts with Start, which
// skips it unless it was asked for and gives it the Meter that holds it to
// its budget; providertest.Driver counts the prompts it sends through it.
//
// The watch's canary reads the same list to say which real tests a new
// release of an agent calls for (tools/agentwatch).
package realtests

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/testguard"
)

// Test is one test against a real agent.
type Test struct {
	// Agent is the agent's id: the catalogue's and the recordings'.
	Agent string
	// Package is the test's package, from the module root
	// ("./internal/provider/acp/"), and Name its top-level function.
	Package, Name string
	// Tag is the build tag that builds it; empty for the Claude Code tests,
	// which Env turns on (KEY=value, or KEY=<folder> for a recorder).
	Tag, Env string
	// Quota: it runs on the account's model (the agent's own sign-in or
	// subscription) and spends its quota. Without it the test talks to the
	// scripted model or to no model.
	Quota bool
	// Prompts is its budget: the most prompts (a slash command included)
	// it may send to the agent, each a turn of the agent's. Start's Meter
	// fails the test before it sends one more.
	Prompts int
	// Sees is what it checks that no fake or recording shows.
	Sees string
}

// Command is the go test command that runs these tests (of one agent, as
// Of gives them), one line per package and switch, in their order.
func Command(tests []Test) []string {
	var out []string
	for i := 0; i < len(tests); {
		t := tests[i]
		names := []string{t.Name}
		j := i + 1
		for ; j < len(tests) && tests[j].Package == t.Package && tests[j].Tag == t.Tag && tests[j].Env == t.Env; j++ {
			names = append(names, tests[j].Name)
		}
		line := "go test -count=1 "
		if t.Env != "" {
			line = t.Env + " " + line
		}
		if t.Tag != "" {
			tags := t.Tag
			if t.Package == "./e2e/" {
				tags = "e2e," + tags
			}
			line += "-tags " + tags + " "
		}
		out = append(out, fmt.Sprintf("%s-run '^(%s)$' -v %s", line, strings.Join(names, "|"), t.Package))
		i = j
	}
	return out
}

// Of are agent's real tests, in their order.
func Of(agent string) []Test {
	var out []Test
	for _, t := range Tests {
		if t.Agent == agent {
			out = append(out, t)
		}
	}
	return out
}

// Find is the test name of pkg.
func Find(pkg, name string) (Test, bool) {
	i := slices.IndexFunc(Tests, func(t Test) bool { return t.Package == pkg && t.Name == name })
	if i < 0 {
		return Test{}, false
	}
	return Tests[i], true
}

// The switches of the tests that no build tag turns on.
var (
	realClaude   = testguard.EnvRealClaude + "=1"
	recordClaude = testguard.EnvRecordClaude + "=<folder>"
)

// claudeExecutable is the CLI the Claude Code tests need
// (claudecode.DefaultExecutable, which a test keeps in step).
const claudeExecutable = "claude"

// Meter holds a real test to its budget. A nil Meter counts nothing.
type Meter struct {
	test Test
	mu   sync.Mutex
	sent int
}

var (
	metersMu sync.Mutex
	meters   = map[string]*Meter{}
)

// Start begins the real test t runs in (its top-level test, which must be
// in Tests): it skips t unless the test was asked for (its tag built it,
// its switch is set and the run is not -short; for Claude Code, the CLI is
// installed), and gives the test's Meter. A test with subtests calls it
// first itself: a subtest gets the Meter its top-level test started, so
// the budget is the whole test's.
func Start(t testing.TB) *Meter {
	t.Helper()
	pkg, err := packageOf()
	if err != nil {
		t.Fatal(err)
	}
	name, _, _ := strings.Cut(t.Name(), "/")
	test, ok := Find(pkg, name)
	if !ok {
		t.Fatalf("%s of %s runs a real agent and is not in realtests.Tests: add it, with its budget", name, pkg)
	}
	if test.Env != "" {
		key, value, _ := strings.Cut(test.Env, "=")
		if got := os.Getenv(key); testing.Short() || got == "" || (value != "<folder>" && got != value) {
			t.Skipf("real %s not requested (%s)", test.Agent, test.Env)
		}
		if _, err := exec.LookPath(claudeExecutable); err != nil {
			t.Skipf("%s not installed", claudeExecutable)
		}
	}
	metersMu.Lock()
	defer metersMu.Unlock()
	m, ok := meters[name]
	if !ok && name != t.Name() {
		t.Fatalf("%s: call realtests.Start in %s before its subtests, so the budget is the whole test's", t.Name(), name)
	}
	if !ok {
		m = &Meter{test: test}
		meters[name] = m
		t.Cleanup(func() {
			t.Logf("BUDGET %s: %d of its %d prompts", name, m.Sent(), test.Prompts)
			metersMu.Lock()
			delete(meters, name)
			metersMu.Unlock()
		})
	}
	return m
}

// Prompt counts one prompt the test is about to send, and fails t, the
// test or subtest that sends it, when it would go over the budget.
func (m *Meter) Prompt(t testing.TB) {
	if m == nil {
		return
	}
	t.Helper()
	m.mu.Lock()
	m.sent++
	sent := m.sent
	m.mu.Unlock()
	if sent > m.test.Prompts {
		t.Fatalf("%s would send its prompt %d, over its budget of %d (realtests.Tests): raise the budget on purpose or send fewer",
			m.test.Name, sent, m.test.Prompts)
	}
}

// Sent is how many prompts the test sent.
func (m *Meter) Sent() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sent
}

// packageOf is the package of the running test binary ("./internal/x/"),
// from its folder (go test runs a test in its package's) up to go.mod.
func packageOf() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for root := dir; ; {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			rel, err := filepath.Rel(root, dir)
			if err != nil {
				return "", err
			}
			return "./" + filepath.ToSlash(rel) + "/", nil
		}
		up := filepath.Dir(root)
		if up == root {
			return "", fmt.Errorf("no go.mod above %s", dir)
		}
		root = up
	}
}
