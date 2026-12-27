// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	acprec "koecode.ai/engine/internal/testutil/fakeacp/recordings"
	clauderec "koecode.ai/engine/internal/testutil/fakeclaude/recordings"
	codexrec "koecode.ai/engine/internal/testutil/fakecodex/recordings"
	opencoderec "koecode.ai/engine/internal/testutil/fakeopencode/recordings"
	"koecode.ai/engine/internal/testutil/recfile"
)

// recordedAgent is an agent the repository holds recordings of
// (docs/agent-tests.md, «Recordings»): where it is installed from, how
// its recorder runs, and how its recordings compare.
type recordedAgent struct {
	// id is its id: the catalogue's, and the <ID> of its recorder's
	// variables (KOECODE_<ID>_BIN, KOECODE_RECORD_<ID>_VERSION).
	id, name string
	// npm is the package it is installed from; empty for Grok, installed
	// with xAI's installer.
	npm string
	// tag is its recorder's build tag; pkg the recordings' package, from
	// the module root; run the recorder's -run pattern.
	tag, pkg, run string
	// prefix is the start of its recordings' file names, in a package
	// that holds other agents' too ("grok_").
	prefix string
	// tests are the packages whose tests replay its recordings.
	tests []string
	// version is the version its recordings hold.
	version func() string
	// canonical is the text a recording of it compares by.
	canonical func([]byte) ([]byte, error)
	// accepted are its accepted differences, besides recfile.Platform.
	accepted []recfile.Accepted
}

// recordedAgents are the agents with recordings, in the docs' order.
var recordedAgents = []recordedAgent{
	{
		id: "claude", name: "Claude Code", npm: "@anthropic-ai/claude-code",
		tag: "claude_record", pkg: "internal/testutil/fakeclaude/recordings", run: "^TestRecord$",
		tests:   []string{"./internal/testutil/fakeclaude/...", "./internal/provider/claudecode/"},
		version: clauderec.Version, canonical: clauderec.Canonical, accepted: clauderec.Accepted,
	},
	{
		id: "codex", name: "Codex", npm: "@openai/codex",
		tag: "codex_record", pkg: "internal/testutil/fakecodex/recordings", run: "^TestRecord$",
		tests:   []string{"./internal/testutil/fakecodex/...", "./internal/provider/codex/", "./internal/server/"},
		version: codexrec.Version, canonical: codexrec.Canonical, accepted: codexrec.Accepted,
	},
	{
		id: "opencode", name: "OpenCode", npm: "@opencode/cli",
		tag: "opencode_record", pkg: "internal/testutil/fakeopencode/recordings", run: "^TestRecord$",
		tests:   []string{"./internal/testutil/fakeopencode/...", "./internal/provider/opencode/"},
		version: opencoderec.Version, canonical: opencoderec.Canonical, accepted: opencoderec.Accepted,
	},
	acpAgent("gemini", "Gemini CLI", "@google/gemini-cli"),
	acpAgent("copilot", "GitHub Copilot CLI", "@github/copilot"),
	acpAgent("grok", "Grok Build", ""),
}

// acpAgent is an ACP agent of fakeacp's recordings.
func acpAgent(id, name, npm string) recordedAgent {
	return recordedAgent{
		id: id, name: name, npm: npm,
		tag: "acp_record", pkg: "internal/testutil/fakeacp/recordings", run: "^TestRecord$/^" + id + "$", prefix: id + "_",
		tests:   []string{"./internal/testutil/fakeacp/...", "./internal/provider/acp/"},
		version: func() string { return acprec.Version(id) }, canonical: acprec.Canonical, accepted: acprec.Accepted,
	}
}

// findRecorded is the recorded agent of id.
func findRecorded(id string) (recordedAgent, bool) {
	i := slices.IndexFunc(recordedAgents, func(a recordedAgent) bool { return a.id == id })
	if i < 0 {
		return recordedAgent{}, false
	}
	return recordedAgents[i], true
}

// recordingFiles are the names of the agent's recordings in dir.
func (a recordedAgent) recordingFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if n := e.Name(); strings.HasPrefix(n, a.prefix) && strings.HasSuffix(n, ".jsonl") && !e.IsDir() {
			out = append(out, n)
		}
	}
	return out, nil
}

// recordingDiff is one recording that differs between two sets.
type recordingDiff struct {
	name string
	// old and new are their canonical texts; nil when the recording is
	// not in that set.
	old, new []byte
}

// compareRecordings compares the agent's recordings in oldDir with those
// in newDir, by their canonical texts: the recordings that differ, with
// those in one set only.
func (a recordedAgent) compareRecordings(oldDir, newDir string) ([]recordingDiff, error) {
	oldNames, err := a.recordingFiles(oldDir)
	if err != nil {
		return nil, err
	}
	newNames, err := a.recordingFiles(newDir)
	if err != nil {
		return nil, err
	}
	names := slices.Compact(slices.Sorted(slices.Values(append(oldNames, newNames...))))
	var out []recordingDiff
	for _, n := range names {
		d := recordingDiff{name: n}
		if d.old, err = a.canonicalFile(oldDir, n, oldNames); err != nil {
			return nil, err
		}
		if d.new, err = a.canonicalFile(newDir, n, newNames); err != nil {
			return nil, err
		}
		if d.old == nil || d.new == nil || string(d.old) != string(d.new) {
			out = append(out, d)
		}
	}
	return out, nil
}

// canonicalFile is the canonical text of recording name of dir, nil when
// names has none.
func (a recordedAgent) canonicalFile(dir, name string, names []string) ([]byte, error) {
	if !slices.Contains(names, name) {
		return nil, nil
	}
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	c, err := a.canonical(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, name), err)
	}
	return c, nil
}

// diffText is the unified diff of a recording's canonical texts, old to
// new.
func (d recordingDiff) diffText(ctx context.Context) (string, error) {
	tmp, err := os.MkdirTemp("", "agentwatch-diff-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	paths := [2]string{filepath.Join(tmp, "old"), filepath.Join(tmp, "new")}
	for i, b := range [2][]byte{d.old, d.new} {
		if err := os.WriteFile(paths[i], b, 0o600); err != nil {
			return "", err
		}
	}
	return unifiedDiff(ctx, paths[0], paths[1], "a/"+d.name, "b/"+d.name) + "\n", nil
}

// compareCommand compares the agent's committed recordings (pkg, from
// the module root) with those in dir and writes each difference's diff to
// w. It reports whether they are the same.
func compareCommand(id, dir string, w io.Writer) (bool, error) {
	a, ok := findRecorded(id)
	if !ok {
		return false, fmt.Errorf("no recorded agent %q", id)
	}
	diffs, err := a.compareRecordings(a.pkg, dir)
	if err != nil {
		return false, err
	}
	for _, d := range diffs {
		text, err := d.diffText(context.Background())
		if err != nil {
			return false, err
		}
		fmt.Fprint(w, text)
	}
	return len(diffs) == 0, nil
}
