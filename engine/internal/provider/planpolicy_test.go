// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// abs is the absolute path of the slash-separated rel under the
// filesystem's root (the temporary folder's drive on Windows).
func abs(t *testing.T, rel string) string {
	root := filepath.VolumeName(os.TempDir()) + string(filepath.Separator)
	return filepath.Join(root, filepath.FromSlash(rel))
}

// The plan agent's rule: writes in its worktree, reads in its read
// folders, its role's KoeCode tools; everything else refused.
func TestPlanPolicy(t *testing.T) {
	p := PlanPolicy{Dir: abs(t, "w/task"), ReadDirs: []string{abs(t, "w/docs")}, Tools: []string{"mcp__koecode__finish_step"}}
	in := func(key, path string) string {
		b, _ := json.Marshal(map[string]string{key: path})
		return string(b)
	}
	cases := []struct {
		tool, input string
		want        bool
	}{
		{"Edit", in("file_path", abs(t, "w/task/main.go")), true},
		{"edit", `{"path":"main.go"}`, true},
		{"Write", in("file_path", abs(t, "w/docs/x.md")), false},
		{"Read", in("file_path", abs(t, "w/docs/x.md")), true},
		{"read", `{"locations":[{"path":` + jsonString(abs(t, "etc/passwd")) + `}]}`, false},
		{"Edit", in("file_path", abs(t, "w/task")+string(filepath.Separator)+".."+string(filepath.Separator)+"other"), false},
		{"Bash", `{"command":"go test ./..."}`, true},
		{"mcp__koecode__finish_step", `{}`, true},
		{"mcp__koecode__add_steps", `{}`, false},
		{"mcp__other__tool", `{}`, false},
	}
	for _, c := range cases {
		if got := p.Allow(c.tool, json.RawMessage(c.input)); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.tool, c.input, got, c.want)
		}
	}
}

// jsonString is s as a JSON string.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// The plans' path rules, in Claude Code's form, reach every agent: a
// builder writes its checklist outside the worktree (OpenCode ends its turn
// on a refused write, seen with a real plan) and reads the plan's folders.
func TestPlanPolicyForPathRules(t *testing.T) {
	wt, plan, checklist := abs(t, "wt"), abs(t, "plan"), abs(t, "plan/003/tasks.md")
	p := PlanPolicyFor(PrintJob{
		Dir: wt,
		AllowedTools: []string{
			FolderRule("Read", plan), "Bash", FolderRule("Edit", wt), "Edit(/" + rulePath(checklist) + ")",
			"mcp__koecode__finish_step", "Edit(relative)",
		},
	})
	in := func(path string) json.RawMessage {
		b, _ := json.Marshal(map[string]string{"filePath": path})
		return b
	}
	for _, c := range []struct {
		tool, path string
		want       bool
	}{
		{"write", checklist, true},
		{"edit", checklist, true},
		{"write", abs(t, "plan/003/spec.md"), false},
		{"read", abs(t, "plan/003/spec.md"), true},
		{"write", abs(t, "wt/main.go"), true},
		{"read", abs(t, "elsewhere/x"), false},
		{"write", "relative", true}, // inside the worktree
	} {
		if got := p.Allow(c.tool, in(c.path)); got != c.want {
			t.Errorf("Allow(%s, %s) = %v, want %v", c.tool, c.path, got, c.want)
		}
	}
	if want := []string{wt, checklist}; len(p.Writes) != 2 || p.Writes[0] != want[0] || p.Writes[1] != want[1] {
		t.Errorf("Writes %v, want %v", p.Writes, want)
	}
}

// A path rule names an absolute path as Claude Code matches it: with
// forward slashes, a Windows drive as the folder /c; the policy reads the
// path back from it.
func TestPathRules(t *testing.T) {
	cases := []struct{ path, folder, file string }{
		{"/srv/ana/wt", "Edit(//srv/ana/wt/**)", "Edit(//srv/ana/wt)"},
	}
	if filepath.Separator == '\\' {
		cases = []struct{ path, folder, file string }{
			{`C:\Work\Ana María\wt`, "Edit(//c/Work/Ana María/wt/**)", "Edit(//c/Work/Ana María/wt)"},
			{`D:\`, "Edit(//d//**)", "Edit(//d/)"},
		}
	}
	for _, c := range cases {
		if got := FolderRule("Edit", c.path); got != c.folder {
			t.Errorf("FolderRule(%q) = %q, want %q", c.path, got, c.folder)
		}
		for _, rule := range []string{c.folder, c.file} {
			if got, ok := ruleAbsPath(rule, "Edit"); !ok || got != filepath.Clean(c.path) {
				t.Errorf("ruleAbsPath(%q) = %q %v, want %q", rule, got, ok, c.path)
			}
		}
	}
}

// A link in the worktree that leads outside it is outside: the rule
// judges real paths (PathInside), for a write and for a read.
func TestPlanPolicyLinkOutside(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	p := PlanPolicy{Dir: dir}
	for path, want := range map[string]bool{
		filepath.Join(dir, "main.go"):     true,
		"main.go":                         true,
		filepath.Join(dir, "out", "x"):    false,
		"out/x":                           false,
		filepath.Join(outside, "x"):       false,
		filepath.Join(dir, "out"):         false,
		filepath.Join(dir, "new", "a.go"): true,
	} {
		for _, write := range []bool{true, false} {
			if got := p.AllowPath(path, write); got != want {
				t.Errorf("AllowPath(%q, write %v) = %v, want %v", path, write, got, want)
			}
		}
	}
	if p.AllowCall("Edit", true, []string{"main.go", "out/x"}) {
		t.Error("a call with a path through the link is allowed")
	}
}
