// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The summary of a report (testdata/report.json, cut from a real run's
// shape): the verdict, the counts of each tier, and each failed
// requirement with what it asks and the assertion that failed, a
// MANDATORY one first.
func TestMarkdown(t *testing.T) {
	r, err := ReadReport(filepath.Join("testdata", "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	md := r.Markdown("gemini")
	for _, want := range []string{
		"### acp-tck 0.5.0: Gemini CLI 0.73.0, **not conformant**\n",
		"| Tier | PASS | FAIL | SKIPPED | NOT_TESTED |\n|---|---|---|---|---|\n",
		"| MANDATORY | 1 | 0 | 0 | 1 |\n",
		"| ADVISORY | 0 | 2 | 0 | 0 |\n",
		"- `ACP-PROMPT-001` (MANDATORY, NOT_TESTED): A prompt turn ends with a stop reason.\n",
		"- `ACP-LIST-003` (ADVISORY, FAIL): `session/list` with a `cursor` the agent never issued SHOULD fail with `-32602` (Invalid params). " +
			"Failed: `AssertionError: session/list with a never-issued cursor should fail with -32602, but did not return an error: '{}'`\n",
		"- `ACP-ERROR-003` (ADVISORY, FAIL): An unknown method is answered `-32601`. Failed: `the agent closed its output`\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("the summary lacks %q:\n%s", want, md)
		}
	}
	if strings.Index(md, "ACP-PROMPT-001") > strings.Index(md, "ACP-LIST-003") || strings.Contains(md, "ACP-ADDDIRS-001") || strings.Contains(md, "ACP-INIT-001") {
		t.Errorf("the failures' order or a requirement that did not fail:\n%s", md)
	}

	r.Verdict.Conformant, r.Verdict.BlockedByAuth, r.AgentInfo = true, false, nil
	if md := r.Markdown("grok"); !strings.HasPrefix(md, "### acp-tck 0.5.0: grok, conformant\n") {
		t.Errorf("a conformant agent with no info:\n%s", md)
	}
}

func TestReadReportRefuses(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"bad.json": "not json", "empty.json": `{"requirements": []}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadReport(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := ReadReport(filepath.Join(dir, "none.json")); err == nil {
		t.Error("no report: no error")
	}
}

// The kit runs pinned, against the command, with the agent's environment
// overlaid one variable at a time and the scripted model's slow answer
// for the cancel tests.
func TestArgs(t *testing.T) {
	got := Args([]string{"HOME=/h", "A=1"}, "/w", "/r.json", []string{"/bin/grok", "agent", "stdio"})
	want := []string{"--from", "git+https://github.com/agentclientprotocol/acp-tck@" + Version, "acp-tck",
		"--protocol-version", "1", "--agent-cwd", "/w", "--report-json", "/r.json",
		"--timeout", "60", "--startup-timeout", "60", "--test-timeout", "180",
		"--cancel-prompt", CancelPrompt, "--agent-env", "HOME=/h", "--agent-env", "A=1", "--", "/bin/grok", "agent", "stdio"}
	if !slices.Equal(got, want) {
		t.Errorf("Args:\n%q\nwant\n%q", got, want)
	}
}
