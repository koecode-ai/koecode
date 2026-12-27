// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package scriptedmodel

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// TestScript: each marker of Claude Code's tools gets its call, at the
// path the CLI posts to (ANTHROPIC_BASE_URL plus /v1/messages).
func TestScript(t *testing.T) {
	dir := t.TempDir()
	_, base := New(t, dir)
	for prompt, want := range map[string][]string{
		"[bash] Run it.":       {`"name":"Bash"`, "curl -s -m 1 http://127.0.0.1:9/"},
		"[question] Ask.":      {`"name":"AskUserQuestion"`, "Red", "Blue"},
		"[task] Delegate.":     {`"name":"Agent"`, "[late-child]", "general-purpose"},
		"[late-child] Say hi.": {`"text":"Hi from the subagent."`},
		"[list-tasks] List.":   {`"name":"mcp__koecode__list_tasks"`},
		"[write] Write.":       {`"name":"Write"`, inPartialJSON(filepath.Join(dir, "hello.txt"))},
		"[run echo hi]":        {`"name":"Bash"`, "echo hi"},
	} {
		body := `{"tools":[{"name":"Bash"}],"messages":[{"role":"user","content":"` + prompt + `"}]}`
		res, err := http.Post(base+"/v1/messages?beta=true", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		out, _ := io.ReadAll(res.Body)
		res.Body.Close()
		for _, w := range want {
			if !strings.Contains(string(out), w) {
				t.Errorf("%s: no %s in\n%s", prompt, w, out)
			}
		}
	}
}

// inPartialJSON is s as it shows in a streamed tool input: a JSON string
// inside the JSON string of partial_json (a Windows path's backslashes
// escaped twice).
func inPartialJSON(s string) string {
	for range 2 {
		q, _ := json.Marshal(s)
		s = string(q[1 : len(q)-1])
	}
	return s
}

// TestAccount: the home's .claude.json skips the onboarding and trusts the
// projects, and the environment logs in with no key and no traffic but
// the model's.
func TestAccount(t *testing.T) {
	var account struct {
		HasCompletedOnboarding bool
		Projects               map[string]struct{ HasTrustDialogAccepted bool }
	}
	if err := json.Unmarshal(AccountJSON("/w/a", "/w/b"), &account); err != nil {
		t.Fatal(err)
	}
	if !account.HasCompletedOnboarding || !account.Projects["/w/a"].HasTrustDialogAccepted || !account.Projects["/w/b"].HasTrustDialogAccepted {
		t.Errorf("account %+v", account)
	}
	env := strings.Join(Env("http://127.0.0.1:1", "/h"), "\n")
	for _, w := range []string{"HOME=/h", "ANTHROPIC_BASE_URL=http://127.0.0.1:1", "ANTHROPIC_AUTH_TOKEN=", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"} {
		if !strings.Contains(env, w) {
			t.Errorf("no %s in\n%s", w, env)
		}
	}
	if strings.Contains(env, "ANTHROPIC_API_KEY") {
		t.Errorf("an API key, whose dialog the CLI shows, in\n%s", env)
	}
}
