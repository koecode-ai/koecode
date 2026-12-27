// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package tck runs ACP's conformance kit, acp-tck, against the real ACP
// agents pointed at the scripted model (docs/agent-tests.md, «ACP
// conformance»): it says whether an agent keeps the protocol, so a fault
// of the agent's is told from one of the engine's. It tests the agent,
// never the engine. It is informative: the nightly watch puts its summary
// in the job's and fails nothing.
//
// The test that runs it (tag acp_tck, run_test.go) needs uv, which
// fetches acp-tck at Version and its Python, and the agents' CLIs
// ($KOECODE_<ID>_BIN or the PATH); `go run ./tools/agentwatch -tck`
// installs the latest of each in a folder of its own and runs it.
package tck

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Version is the acp-tck release it runs.
const Version = "v0.5.0"

// Agents are the agents it runs, by their catalogue id: those with a
// scripted model of their own whose turns stay on the machine.
var Agents = []string{"gemini", "grok"}

// CancelPrompt keeps the agent busy long enough for the kit's
// session/cancel to land: the scripted model's slow answer.
const CancelPrompt = "[slow] Write a long answer."

// EnvSummary, when set, is a file the test appends each agent's summary
// to (the job's summary, in the nightly watch).
const EnvSummary = "KOECODE_TCK_SUMMARY"

// Args are uvx's arguments that run acp-tck against the agent command,
// in dir with env overlaid on the agent's environment, writing its report
// to report.
func Args(env []string, dir, report string, command []string) []string {
	args := []string{"--from", "git+https://github.com/agentclientprotocol/acp-tck@" + Version, "acp-tck",
		"--protocol-version", "1", "--agent-cwd", dir, "--report-json", report,
		"--timeout", "60", "--startup-timeout", "60", "--test-timeout", "180",
		"--cancel-prompt", CancelPrompt}
	for _, kv := range env {
		args = append(args, "--agent-env", kv)
	}
	return append(append(args, "--"), command...)
}

// Report is what the engine reads of acp-tck's JSON report.
type Report struct {
	TCKVersion string `json:"tck_version"`
	AgentInfo  *struct {
		Title   string `json:"title"`
		Version string `json:"version"`
	} `json:"agent_info"`
	Requirements []Requirement `json:"requirements"`
	Verdict      struct {
		Conformant               bool                      `json:"conformant"`
		BlockedByAuth            bool                      `json:"blocked_by_auth"`
		BlockedByVersionMismatch bool                      `json:"blocked_by_version_mismatch"`
		TierCounts               map[string]map[string]int `json:"tier_counts"`
	} `json:"verdict"`
}

// Requirement is one requirement of the protocol, with its tier
// (MANDATORY, CAPABILITY, ADVISORY, INFORMATIONAL), its status (PASS,
// FAIL, SKIPPED, NOT_TESTED) and its tests.
type Requirement struct {
	ID     string `json:"id"`
	Tier   string `json:"tier"`
	Text   string `json:"text"`
	Status string `json:"status"`
	Tests  []struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	} `json:"tests"`
}

// ReadReport reads the report at path.
func ReadReport(path string) (Report, error) {
	var r Report
	b, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("acp-tck's report %s: %w", path, err)
	}
	if len(r.Requirements) == 0 {
		return r, fmt.Errorf("acp-tck's report %s has no requirement", path)
	}
	return r, nil
}

// tiers and statuses are the report's, in the order the summary shows
// them.
var (
	tiers    = []string{"MANDATORY", "CAPABILITY", "ADVISORY", "INFORMATIONAL"}
	statuses = []string{"PASS", "FAIL", "SKIPPED", "NOT_TESTED"}
)

// maxReason is how much of a failure's reason the summary holds.
const maxReason = 300

// Markdown is the report's summary for the agent (its catalogue id): the
// verdict, the count of each tier's statuses and each requirement that
// failed, with what it asks and why it failed.
func (r Report) Markdown(agent string) string {
	var b strings.Builder
	name := agent
	if r.AgentInfo != nil && r.AgentInfo.Title != "" {
		name = strings.TrimSpace(r.AgentInfo.Title + " " + r.AgentInfo.Version)
	}
	verdict := "conformant"
	switch {
	case r.Verdict.BlockedByAuth:
		verdict = "**not conformant**: blocked by authentication"
	case r.Verdict.BlockedByVersionMismatch:
		verdict = "**not conformant**: protocol version mismatch"
	case !r.Verdict.Conformant:
		verdict = "**not conformant**"
	}
	fmt.Fprintf(&b, "### acp-tck %s: %s, %s\n\n", r.TCKVersion, name, verdict)
	b.WriteString("| Tier | " + strings.Join(statuses, " | ") + " |\n|---" + strings.Repeat("|---", len(statuses)) + "|\n")
	for _, tier := range tiers {
		counts := r.Verdict.TierCounts[tier]
		row := make([]string, len(statuses))
		for i, s := range statuses {
			row[i] = fmt.Sprint(counts[s])
		}
		fmt.Fprintf(&b, "| %s | %s |\n", tier, strings.Join(row, " | "))
	}
	var failed []Requirement
	for _, q := range r.Requirements {
		if q.Status == "FAIL" || (q.Status == "NOT_TESTED" && q.Tier == "MANDATORY") {
			failed = append(failed, q)
		}
	}
	slices.SortStableFunc(failed, func(a, b Requirement) int {
		return slices.Index(tiers, a.Tier) - slices.Index(tiers, b.Tier)
	})
	if len(failed) > 0 {
		b.WriteString("\nWhat failed (each requirement, what it asks, and why):\n\n")
	}
	for _, q := range failed {
		fmt.Fprintf(&b, "- `%s` (%s, %s): %s", q.ID, q.Tier, q.Status, strings.Join(strings.Fields(q.Text), " "))
		if reason := q.reason(); reason != "" {
			fmt.Fprintf(&b, " Failed: `%s`", reason)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// reason is the assertion of the requirement's first failed test (the
// pytest line that starts with "E "), else its message's first line.
func (q Requirement) reason() string {
	for _, t := range q.Tests {
		if t.Status != "FAIL" {
			continue
		}
		lines := strings.Split(t.Message, "\n")
		reason := lines[0]
		for _, l := range lines {
			if strings.HasPrefix(l, "E ") {
				reason = strings.TrimPrefix(l, "E ")
				break
			}
		}
		reason = strings.ReplaceAll(strings.TrimSpace(reason), "`", "'")
		if runes := []rune(reason); len(runes) > maxReason {
			reason = string(runes[:maxReason]) + "…"
		}
		return reason
	}
	return ""
}
