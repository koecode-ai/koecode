// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command agentwatch compares what the agents publish with what the
// engine pins or generates (docs/agent-tests.md, «The watch»): their
// latest versions, Codex's app-server schema and ACP's schema through the
// repository's generators, the catalogue's agents in the ACP registry's
// nightly protocol matrix, OpenCode's OpenAPI, the types of the Claude
// Code SDK and the releases of the agents the repository holds recordings
// of. It needs no agent binary, no account and no AI quota.
//
// Run it from the engine's module root, through scripts/agent-watch.sh,
// which provides the TypeScript compiler the Claude Code check reads the
// SDK with:
//
//	scripts/agent-watch.sh            # the report, on the standard output
//	scripts/agent-watch.sh -issues    # and an issue per finding (gh)
//	scripts/agent-watch.sh -update    # rewrite baseline.json from what is published now
//
// -update takes the latest Claude Code SDK, or -sdk-version's: the one of
// the Claude Code the engine was checked against.
//
// -canary records agents' new releases and compares the recordings
// («The canary»: it installs and runs them, against the scripted model);
// -compare compares a folder of recordings with the committed ones; -tck
// runs ACP's conformance kit against the latest Gemini CLI and Grok Build
// («ACP conformance», with the scripted model too).
//
// It exits 1 when a check could not run, after the others ran.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// defaultBaseline is the baseline's path from the module root.
const defaultBaseline = "tools/agentwatch/baseline.json"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("agentwatch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	issues := fs.Bool("issues", false, "open or update an issue per finding (gh)")
	update := fs.Bool("update", false, "rewrite the baseline from what is published now")
	baselinePath := fs.String("baseline", defaultBaseline, "the baseline file")
	typescript := fs.String("typescript", os.Getenv("AGENTWATCH_TYPESCRIPT"), "the typescript package's folder (node_modules/typescript)")
	repo := fs.String("repo", os.Getenv("GITHUB_REPOSITORY"), "the repository of the issues (owner/name); empty is gh's default")
	only := fs.String("only", "", "run only these checks (comma-separated ids)")
	sdkVersion := fs.String("sdk-version", "", "with -update, the Claude Code SDK version to take (default: the latest)")
	compare := fs.String("compare", "", "compare this agent's recordings in -recordings with the committed ones")
	recordings := fs.String("recordings", "", "with -compare, the folder of the recordings to compare")
	canarySpec := fs.String("canary", "", "run the canary for these agents (id[@version],…; no version: the latest)")
	tckFlag := fs.Bool("tck", false, "run acp-tck against the latest release of the ACP agents it covers (informative)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *canarySpec != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
		defer cancel()
		if err := canaryCommand(ctx, *canarySpec, *repo, *issues, stdout); err != nil {
			fmt.Fprintln(stderr, "agentwatch: canary:", err)
			return 1
		}
		return 0
	}
	if *tckFlag {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		root, err := os.Getwd()
		if err == nil {
			err = tckRun(ctx, newNet(), execRun, root, os.Getenv("GITHUB_STEP_SUMMARY"), stdout)
		}
		if err != nil {
			fmt.Fprintln(stderr, "agentwatch: tck:", err)
			return 1
		}
		return 0
	}
	if *compare != "" {
		same, err := compareCommand(*compare, *recordings, stdout)
		switch {
		case err != nil:
			fmt.Fprintln(stderr, "agentwatch:", err)
			return 1
		case !same:
			return 3
		}
		fmt.Fprintln(stdout, "the same recordings")
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	base, err := loadBaseline(*baselinePath)
	if err != nil {
		fmt.Fprintln(stderr, "agentwatch:", err)
		return 1
	}
	w := &watch{net: newNet(), base: base, typescript: *typescript, sdkVersion: *sdkVersion}
	if *update {
		if err := w.updateBaseline(ctx, *baselinePath); err != nil {
			fmt.Fprintln(stderr, "agentwatch:", err)
			return 1
		}
		fmt.Fprintln(stdout, "wrote", *baselinePath)
		return 0
	}

	var reports []report
	for _, c := range checks() {
		if *only != "" && !contains(strings.Split(*only, ","), c.id) {
			continue
		}
		r := c.run(ctx, w)
		r.check = c
		reports = append(reports, r)
	}

	md := summary(reports)
	fmt.Fprint(stdout, md)
	// The canary's job records what the recordings check found.
	if p := os.Getenv("GITHUB_OUTPUT"); p != "" && len(w.canary) > 0 {
		if err := appendFile(p, "canary="+strings.Join(w.canary, ",")+"\n"); err != nil {
			fmt.Fprintln(stderr, "agentwatch:", err)
			return 1
		}
	}
	if p := os.Getenv("GITHUB_STEP_SUMMARY"); p != "" {
		_ = appendFile(p, md)
	}

	failed := false
	for _, r := range reports {
		if r.err != nil {
			failed = true
		}
	}
	if *issues {
		gh := &ghIssues{repo: *repo}
		if err := fileIssues(ctx, gh, reports, stdout); err != nil {
			fmt.Fprintln(stderr, "agentwatch: issues:", err)
			failed = true
		}
	}
	if failed {
		return 1
	}
	return 0
}

// watch is what the checks share: the network, the baseline and the
// TypeScript compiler.
type watch struct {
	matrixCache
	net        *network
	base       *baseline
	typescript string
	// sdkVersion is the Claude Code SDK's version -update takes.
	sdkVersion string
	// canary are the recorded agents with a newer release
	// (id@version), which the recordings check finds.
	canary []string
}

// check is one comparison of the watch.
type check struct {
	id    string
	title string
	// quiet: its issue is updated without a comment (it changes often).
	quiet bool
	run   func(context.Context, *watch) report
}

// report is a check's outcome: in sync (no finding), a finding, or an
// error (the check could not run).
type report struct {
	check   check
	finding bool
	// summary is one line for the report's table.
	summary string
	// body is the finding's details, in Markdown: what changed and where
	// to look. It must not change from one run to the next while
	// upstream does not, as an issue is updated when it does.
	body string
	err  error
}

func checks() []check {
	return []check{
		{id: "versions", title: "Agent watch: new agent versions", quiet: true, run: checkVersions},
		{id: "codex-schema", title: "Agent watch: Codex app-server schema", run: checkCodexSchema},
		{id: "acp-schema", title: "Agent watch: ACP schema", run: checkACPSchema},
		{id: "acp-registry", title: "Agent watch: ACP registry protocol matrix", run: checkACPRegistry},
		{id: "opencode-api", title: "Agent watch: OpenCode server API", run: checkOpenCodeAPI},
		{id: "claude-sdk", title: "Agent watch: Claude Code SDK types", run: checkClaudeSDK},
		{id: "recordings", title: "Agent watch: recorded agents", run: checkRecordings},
	}
}

// summary is the whole report in Markdown.
func summary(reports []report) string {
	var b strings.Builder
	b.WriteString("## Agent watch\n\n| Check | Result |\n| --- | --- |\n")
	for _, r := range reports {
		state := "in sync"
		switch {
		case r.err != nil:
			state = "**could not run**: " + oneLine(r.err.Error())
		case r.finding:
			state = "**changed**: " + r.summary
		case r.summary != "":
			state += ": " + r.summary
		}
		fmt.Fprintf(&b, "| %s | %s |\n", r.check.id, state)
	}
	for _, r := range reports {
		if r.finding || r.err != nil {
			fmt.Fprintf(&b, "\n### %s\n\n%s\n", r.check.title, issueBody(r))
		}
	}
	return b.String()
}

// appendFile appends s to the file at p (a file of the job's).
func appendFile(p, s string) error {
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // the job's file
	if err != nil {
		return err
	}
	_, err = f.WriteString(s)
	return errors.Join(err, f.Close())
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", "\\|")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if strings.TrimSpace(x) == s {
			return true
		}
	}
	return false
}
