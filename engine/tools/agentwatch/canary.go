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

	"koecode.ai/engine/internal/testutil/recfile"
)

// The canary (docs/agent-tests.md, «The canary»): for each agent with a
// release newer than its recordings, it installs that release in a
// folder of its own, records every scenario with it against the scripted
// model, compares the new recordings with the committed ones, runs the
// tests that replay them, pushes a branch with them and opens an issue.
// It never merges anything, and it spends no AI quota: the recorders only
// talk to the scripted model, through a proxy that refuses the rest.

// canaryBranchPrefix starts the canary's branches: <prefix><id>-<version>.
const canaryBranchPrefix = "agent-canary/"

// maxIssueDiff is how much of the diff an issue holds (GitHub takes
// 65,536 characters in a body).
const maxIssueDiff = 45000

// checkRecordings compares the latest release of each recorded agent
// with the version its recordings hold. A newer one is no finding of the
// watch's (the canary opens the issue once it has recorded it): it goes
// to w.canary.
func checkRecordings(ctx context.Context, w *watch) report {
	var rows []string
	var errs []error
	for _, a := range recordedAgents {
		latest, err := w.net.latestRecorded(ctx, a)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.name, err))
			continue
		}
		if compareVersions(latest, a.version()) > 0 {
			w.canary = append(w.canary, a.id+"@"+latest)
			rows = append(rows, fmt.Sprintf("%s %s → %s", a.name, a.version(), latest))
		}
	}
	r := report{err: errors.Join(errs...)}
	if len(rows) > 0 {
		r.summary = "the canary records " + strings.Join(rows, ", ")
	}
	return r
}

// canary runs the canary for some agents.
type canary struct {
	net     *network
	tracker issueTracker
	run     runner
	// root is the engine's module root, and prefix its folder in the
	// repository ("engine/").
	root, prefix string
	// repo is the repository (owner/name), for the branch's link.
	repo string
	log  io.Writer
}

// canaryTarget is an agent and the version to record.
type canaryTarget struct {
	agent   recordedAgent
	version string
}

// parseTargets reads id[@version],… (empty versions are the latest's).
func (c *canary) parseTargets(ctx context.Context, spec string) ([]canaryTarget, error) {
	var out []canaryTarget
	for _, f := range strings.Split(spec, ",") {
		id, version, _ := strings.Cut(strings.TrimSpace(f), "@")
		if id == "" {
			continue
		}
		a, ok := findRecorded(id)
		if !ok {
			return nil, fmt.Errorf("no recorded agent %q", id)
		}
		if version == "" {
			v, err := c.net.latestRecorded(ctx, a)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", a.name, err)
			}
			version = v
		}
		if !versionRE.MatchString(version) {
			return nil, fmt.Errorf("%s: %q: %w", a.name, version, errNoVersion)
		}
		out = append(out, canaryTarget{a, version})
	}
	return out, nil
}

// canaryOutcome is what the canary found for one agent.
type canaryOutcome struct {
	canaryTarget
	// diffs are the recordings that differ from the committed ones.
	diffs []recordingDiff
	// branch is the branch pushed with the new recordings; tests the
	// replaying tests' outcome on it, and testOut their output when they
	// failed.
	branch  string
	testsOK bool
	testOut string
}

// runAll runs the canary for each target and files an issue for each
// one with something to say. It fails when an agent could not be
// recorded, after the others.
func (c *canary) runAll(ctx context.Context, targets []canaryTarget, issues bool) error {
	var reports []report
	for _, t := range targets {
		chk := check{id: "canary-" + t.agent.id, title: "Agent canary: " + t.agent.name}
		out, skip, err := c.runOne(ctx, t)
		switch {
		case err != nil:
			fmt.Fprintf(c.log, "%s %s: %v\n", t.agent.name, t.version, err)
			reports = append(reports, report{check: chk, err: fmt.Errorf("%s %s: %w", t.agent.name, t.version, err)})
		case skip != "":
			fmt.Fprintf(c.log, "%s %s: %s\n", t.agent.name, t.version, skip)
		default:
			r := c.report(ctx, out)
			r.check = chk
			fmt.Fprintf(c.log, "%s %s: %s\n", t.agent.name, t.version, r.summary)
			reports = append(reports, r)
		}
	}
	var failed error
	for _, r := range reports {
		failed = errors.Join(failed, r.err)
	}
	if issues {
		failed = errors.Join(failed, fileIssues(ctx, c.tracker, reports, c.log))
	}
	return failed
}

// runOne records the target and compares, tests and pushes what it
// recorded. skip says why there was nothing to do.
func (c *canary) runOne(ctx context.Context, t canaryTarget) (out canaryOutcome, skip string, err error) {
	out.canaryTarget = t
	a := t.agent
	branch := canaryBranchPrefix + a.id + "-" + t.version
	if exists, err := c.remoteBranch(ctx, branch); err != nil {
		return out, "", err
	} else if exists {
		return out, "branch " + branch + " is already there: the canary recorded this version", nil
	}
	job, err := os.MkdirTemp("", "agent-canary-"+a.id+"-")
	if err != nil {
		return out, "", err
	}
	defer os.RemoveAll(job)
	bin, err := install(ctx, c.net, c.run, a, t.version, filepath.Join(job, "agent"))
	if err != nil {
		return out, "", err
	}
	recorded := filepath.Join(job, "recordings")
	if err := os.Mkdir(recorded, 0o755); err != nil {
		return out, "", err
	}
	if err := c.record(ctx, a, t.version, bin, recorded); err != nil {
		return out, "", err
	}
	if out.diffs, err = a.compareRecordings(filepath.Join(c.root, a.pkg), recorded); err != nil {
		return out, "", err
	}
	if len(out.diffs) == 0 && t.version == a.version() {
		return out, "the same recordings as the committed ones", nil
	}
	out.branch = branch
	out.testsOK, out.testOut, err = c.pushBranch(ctx, a, t.version, branch, recorded, filepath.Join(job, "worktree"))
	return out, "", err
}

// record runs the agent's recorder with bin, writing into dir.
func (c *canary) record(ctx context.Context, a recordedAgent, version, bin, dir string) error {
	id := strings.ToUpper(a.id)
	env := append(withoutEnv(os.Environ(), "KOECODE_"+id+"_BIN", recfile.EnvRecordVersion(a.id), recfile.EnvRecordDir),
		"KOECODE_"+id+"_BIN="+bin, recfile.EnvRecordVersion(a.id)+"="+version, recfile.EnvRecordDir+"="+dir)
	if out, err := c.run(ctx, c.root, env, "go", "test", "-count=1", "-timeout", "40m", "-tags", a.tag, "-run", a.run, "./"+a.pkg); err != nil {
		return fmt.Errorf("its recorder failed: %w\n%s", err, tail(out, 6000))
	}
	names, err := a.recordingFiles(dir)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("its recorder wrote no recording")
	}
	return nil
}

// pushBranch commits the new recordings on branch, in a worktree of the
// current commit at wt, runs the tests that replay them there and pushes
// it. It is the tests' outcome.
func (c *canary) pushBranch(ctx context.Context, a recordedAgent, version, branch, recorded, wt string) (bool, string, error) {
	if out, err := c.run(ctx, c.root, nil, "git", "worktree", "add", "-q", "-b", branch, wt, "HEAD"); err != nil {
		return false, "", fmt.Errorf("git worktree add: %w: %s", err, out)
	}
	defer func() {
		_, _ = c.run(context.WithoutCancel(ctx), c.root, nil, "git", "worktree", "remove", "--force", wt)
		_, _ = c.run(context.WithoutCancel(ctx), c.root, nil, "git", "branch", "-D", branch)
	}()
	pkg := filepath.Join(wt, c.prefix, a.pkg)
	old, err := a.recordingFiles(pkg)
	if err != nil {
		return false, "", err
	}
	for _, n := range old {
		if err := os.Remove(filepath.Join(pkg, n)); err != nil {
			return false, "", err
		}
	}
	names, err := a.recordingFiles(recorded)
	if err != nil {
		return false, "", err
	}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(recorded, n))
		if err != nil {
			return false, "", err
		}
		if err := os.WriteFile(filepath.Join(pkg, n), b, 0o644); err != nil { //nolint:gosec // a committed file
			return false, "", err
		}
	}
	testOut, testErr := c.run(ctx, filepath.Join(wt, c.prefix), nil, "go", append([]string{"test", "-count=1"}, a.tests...)...)
	gitDir := filepath.Join(wt, c.prefix)
	for _, args := range [][]string{
		{"add", "-A", "--", a.pkg},
		{"commit", "-q", "-m", fmt.Sprintf("daemon: %s %s recordings, from the agent canary", a.name, version)},
		{"push", "-q", "origin", branch},
	} {
		if out, err := c.run(ctx, gitDir, nil, "git", args...); err != nil {
			return false, "", fmt.Errorf("git %s: %w: %s", args[0], err, out)
		}
	}
	if testErr != nil {
		return false, tail(testOut, 6000), nil
	}
	return true, "", nil
}

// remoteBranch says whether origin has branch.
func (c *canary) remoteBranch(ctx context.Context, branch string) (bool, error) {
	out, err := c.run(ctx, c.root, nil, "git", "ls-remote", "--heads", "origin", "refs/heads/"+branch)
	if err != nil {
		return false, fmt.Errorf("git ls-remote: %w: %s", err, out)
	}
	return strings.TrimSpace(out) != "", nil
}

// report is the issue of an agent the canary recorded.
func (c *canary) report(ctx context.Context, o canaryOutcome) report {
	a := o.agent
	var b strings.Builder
	fmt.Fprintf(&b, "The agent canary recorded **%s %s** (the committed recordings are of %s) against the scripted model, on Linux, and compared each recording with the committed one by its canonical text (`engine/docs/agent-tests.md`, «The canary»).\n\n", a.name, o.version, a.version())
	link := "`" + o.branch + "`"
	if c.repo != "" {
		link = fmt.Sprintf("[`%s`](https://github.com/%s/compare/main...%s)", o.branch, c.repo, o.branch)
	}
	fmt.Fprintf(&b, "- Branch with the new recordings: %s. Nothing merges it.\n", link)
	if o.testsOK {
		fmt.Fprintf(&b, "- The tests that replay them pass on it: `go test %s`.\n", strings.Join(a.tests, " "))
	} else {
		fmt.Fprintf(&b, "- **The tests that replay them fail on it**: `go test %s`.\n", strings.Join(a.tests, " "))
	}
	r := report{finding: true}
	if len(o.diffs) == 0 {
		b.WriteString("- **No recording differs** beyond the version: merging the branch moves the recordings to this version.\n")
		r.summary = fmt.Sprintf("%s: the same recordings", o.version)
	} else {
		names := make([]string, len(o.diffs))
		for i, d := range o.diffs {
			names[i] = "`" + d.name + "`"
		}
		fmt.Fprintf(&b, "- **%d recordings differ**: %s.\n", len(o.diffs), strings.Join(names, ", "))
		r.summary = fmt.Sprintf("%s: %d recordings differ", o.version, len(o.diffs))
	}
	if !o.testsOK {
		r.summary += ", the tests fail"
		fmt.Fprintf(&b, "\n<details><summary>The tests' output (its end)</summary>\n\n```\n%s\n```\n</details>\n", o.testOut)
	}
	if len(o.diffs) > 0 {
		var diff strings.Builder
		for _, d := range o.diffs {
			text, err := d.diffText(ctx)
			if err != nil {
				text = fmt.Sprintf("%s: %v\n", d.name, err)
			}
			diff.WriteString(text)
		}
		fmt.Fprintf(&b, "\n## The differences\n\nOf the canonical texts, `-` the committed recording and `+` the new one:\n\n```diff\n%s\n```\n", truncate(diff.String(), maxIssueDiff))
		// What the agent says to the engine changed: the real tests see
		// what the scripted model cannot.
		b.WriteString(realTestsSection("The real tests it calls for", a.id))
	} else {
		b.WriteString("- No real test is due: the agent says to the engine what it said.\n")
	}
	b.WriteString("\n## Accepting it\n\nRead each difference: what the engine reads of the agent may have changed. When the provider handles it (or once it does), merge the branch with what the provider needs and update the recordings' README; when a difference says nothing about the agent, add it to the accepted ones (`Accepted` of the recordings' `compare.go`) with why. See `engine/docs/agent-tests.md`, «The canary».\n")
	r.body = b.String()
	return r
}

// tail is the end of s, at most n bytes.
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

// canaryCommand is -canary: it runs the canary for spec (id[@version],…,
// as the watch's recordings check writes it) from the module root.
func canaryCommand(ctx context.Context, spec, repo string, issues bool, log io.Writer) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	c := &canary{net: newNet(), tracker: &ghIssues{repo: repo}, run: execRun, root: root, repo: repo, log: log}
	prefix, err := c.run(ctx, root, nil, "git", "rev-parse", "--show-prefix")
	if err != nil {
		return fmt.Errorf("git rev-parse: %w: %s", err, prefix)
	}
	c.prefix = strings.TrimSpace(prefix)
	targets, err := c.parseTargets(ctx, spec)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		fmt.Fprintln(log, "no agent to record")
		return nil
	}
	return c.runAll(ctx, targets, issues)
}
