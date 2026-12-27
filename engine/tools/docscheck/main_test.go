// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeHelp answers like the binary, in its formats: the top-level list,
// package flag's "Usage of", a usage line naming subcommands, the client's
// "Commands:" list.
func fakeHelp(args ...string) string {
	switch strings.Join(args, " ") {
	case "help":
		return "Usage: koecode <command> [options]\n\nCommands:\n  serve      Run the engine\n  devices    List or revoke\n  update     Check\n  service    Install\n  client     Test client\n  pair       Pair\n"
	case "serve --help":
		return "Usage of serve:\n  -listen string\n    \tTCP address\n  -debug\n    \tdebug\n"
	case "update --help":
		return "Usage of update:\n  -check\n    \tonly report\n  -socket string\n    \tsocket\n"
	case "devices --help", "devices list --help", "devices revoke --help":
		return "usage: koecode devices list | koecode devices revoke <id>\n  -socket string\n    \tsocket\n"
	case "service --help":
		return "Usage: koecode service install [--listen host:port] [--data-dir dir] | koecode service uninstall\n"
	case "service install --help", "service uninstall --help":
		return "Usage of service install:\n  -listen string\n    \taddr\n"
	case "client --help":
		return "Usage: koecode client <command> [arguments] [flags]\n\nCommands:\n  pair <link> | --host <host[:port]> --pin <pin>   pair\n  send <session> <text> [--wait]   send\n  engines   list\n\nFlags of every command:\n  --engine <name|engine_id|host:port>  a paired engine\n  --json   print JSON\n"
	case "client send --help":
		return "Usage of client send:\n  -engine string\n    \tengine\n  -wait\n    \twait\n"
	case "client pair --help":
		return "Usage of client pair:\n  -host string\n    \thost\n  -pin string\n    \tpin\n"
	case "client engines --help":
		return "Usage of client engines:\n  -json\n    \tjson\n"
	case "pair --help":
		return "Usage of pair:\n  -socket string\n    \tsocket\n"
	}
	return "unknown command: " + strings.Join(args, " ")
}

func write(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func problems(c *checker) string { return strings.Join(c.problems, "\n") }

func TestCommands(t *testing.T) {
	root := t.TempDir()
	write(t, root, "README.md", "# R\n\n"+
		"```sh\n"+
		"koecode serve --listen :8765 --debug          # fine\n"+
		"koecode update --check --socket s\n"+
		"koecode devices list\n"+
		"koecode service install --listen host:port\n"+
		"koecode client pair 'koecode://pair?…'      # or: --host x --bogus\n"+
		"koecode client --engine <name> send s \"hi --nope\" --wait\n"+
		"go build -o koecode ./cmd/koecode\n"+
		"~/.local/bin/koecode pair\n"+
		"curl -fsSL https://get.koecode.ai/install.sh | sh -s -- --no-pair\n"+
		"koecode serve --bogus\n"+
		"koecode devices remove x\n"+
		"koecode frobnicate\n"+
		"koecode service\n"+
		"koecode client --engine x sned s hi\n"+
		"```\n\n"+
		"Run `koecode update --now` and `koecode client engines --json`, not `koecode://pair`.\n")
	c := &checker{root: root, help: fakeHelp}
	c.checkCommands("README.md")
	got := problems(c)
	for _, want := range []string{
		`"koecode serve --bogus": koecode serve  has no flag --bogus`,
		`"remove" is not a subcommand of koecode devices`,
		`"frobnicate" is not a command of koecode`,
		`koecode service needs a subcommand`,
		`"sned" is not a subcommand of koecode client`,
		`koecode update  has no flag --now`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if n := len(c.problems); n != 6 {
		t.Errorf("%d problems, want 6:\n%s", n, got)
	}
}

func TestInstallURLs(t *testing.T) {
	root := t.TempDir()
	write(t, root, "packaging/install.sh.in", "BASE=${KOECODE_INSTALL_BASE:-https://get.koecode.ai}\n")
	write(t, root, "packaging/install.sh", "")
	write(t, root, "README.md", "curl -fsSL https://get.koecode.ai/install.sh | sh\n"+
		"(https://get.koecode.ai/install.sh).\n"+
		"curl -fsSL https://get.koecode.ai/instal.sh | sh\n")
	c := &checker{root: root}
	c.checkInstallURLs("README.md")
	if len(c.problems) != 1 || !strings.Contains(c.problems[0], "README.md:3: https://get.koecode.ai/instal.sh") {
		t.Fatalf("problems:\n%s", problems(c))
	}
}

func TestLinks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/engine.md", "# KoeCode engine\n\n## 6. Security\n\n### Notifications without a Mac — [U6]\n\n## Drive it with `koecode client`\n\n## Twice\n\n## Twice\n\n```md\n## Not a heading\n```\n")
	write(t, root, "schema/LICENSE", "MIT")
	write(t, root, "README.md", "# Top\n\n"+
		"[a](docs/engine.md) [b](docs/engine.md#6-security) [c](docs/engine.md#notifications-without-a-mac--u6)\n"+
		"[d](docs/engine.md#drive-it-with-koecode-client) [e](docs/engine.md#twice-1) [f](schema/) [g](schema/LICENSE)\n"+
		"[h](#top) [i](https://example.com/x) [j](mailto:x@y)\n"+
		"[bad1](docs/missing.md) [bad2](../apple/docs/x.md) [bad3](docs/engine.md#not-a-heading) [bad4](#nowhere)\n"+
		"`[code](not/checked.md)`\n"+
		"```\n[code](not/checked.md)\n```\n"+
		"[ref]: docs/gone.md\n"+
		"A [link whose text\nwraps](docs/wrapped.md#x).\n")
	c := &checker{root: root}
	c.checkLinks("README.md")
	got := problems(c)
	for _, want := range []string{
		`README.md:6: link "docs/missing.md": docs/missing.md does not exist`,
		`README.md:6: link "../apple/docs/x.md" leaves the repository`,
		`README.md:6: link "docs/engine.md#not-a-heading": docs/engine.md has no heading`,
		`README.md:6: link "#nowhere": README.md has no heading`,
		`README.md:11: link "docs/gone.md": docs/gone.md does not exist`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if len(c.problems) != 6 {
		t.Errorf("%d problems, want 6:\n%s", len(c.problems), got)
	}
}

func TestInternal(t *testing.T) {
	root := t.TempDir()
	write(t, root, "README.md", "fine: ~/.local/bin and $HOME/.config/koecode and /Users/<you>\n"+
		"/Users/someone/src\n"+
		"team QS9964F28L\n"+
		"arn:aws:s3:::x\n"+
		"account 123456789012\n"+
		"distribution E1ABCDEF2GHIJK\n"+
		"Plan 11 "+"#4 and plan/11-motor\n"+
		"ENVIRONMENTALS and EXTRAORDINARY words are fine\n")
	c := &checker{root: root}
	c.checkInternal("README.md")
	if len(c.problems) != 7 {
		t.Fatalf("%d problems, want 7:\n%s", len(c.problems), problems(c))
	}
	for i, p := range c.problems {
		if !strings.HasPrefix(p, "README.md:") || strings.HasPrefix(p, "README.md:1:") || strings.HasPrefix(p, "README.md:8:") {
			t.Errorf("problem %d on the wrong line: %s", i, p)
		}
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"8. Plan":                            "8-plan",
		"Notifications without a Mac — [U6]": "notifications-without-a-mac--u6",
		"Drive it with `koecode client`":     "drive-it-with-koecode-client",
		"Updates (Linux and headless Mac)":   "updates-linux-and-headless-mac",
		"See [the guide](x.md) now":          "see-the-guide-now",
		"Información del motor":              "información-del-motor",
	} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

// Each process pattern finds its data, and leaves alone what only looks like
// it: the product's own formats, made-up ids, the test domains.
func TestProcessPatterns(t *testing.T) {
	for _, tc := range []struct {
		line, want string // want: the problem's description, or "" for none
	}{
		{"// see /Users/someone/src/koecode", "a local macOS path"},
		{`for _, bad := range []string{"/Users/", "/home/"}`, ""},
		{"~/.config and /Users/<you> are placeholders", ""},
		{"// (plan 11 #2, see there)", "a KoeCode plan number"},
		{"// Plan 4: the old layout", "a KoeCode plan number"},
		{`"Plan 3 «Login»: #1 «API»: BLOCKED"`, ""},
		{`"plan 1 is running; abort it first"`, ""},
		{"// a plan of 3 tasks; plans 2", ""},
		{"// FR-" + "008: the session survives", "a requirement or user story id"},
		{"// as SC-" + "002 asks", "a requirement or user story id"},
		{"// US1.4 and the rest", "a requirement or user story id"},
		{"// H3" + "-11: the queue is kept", "a requirement or user story id"},
		{"// Story " + "4.2: the item is bound", "a requirement or user story id"},
		{"// (stories " + "1 and 2)", "a requirement or user story id"},
		{"// E-" + "6a's dispatcher", "a development task or root cause id"},
		{"// (RC-" + "2) one request at a time", "a development task or root cause id"},
		{"// 1E-5, LINE-4, 3.0.0-RC-1, UTF-8, P-256", ""},
		{"// the history 4 entries back", ""},
		{"// FRAME-1 and USB3 are not", ""},
		{"// found in task 4e7a19c2", "a task id"},
		{"// (task #b52d08f6)", "a task id"},
		{`"task 0c000000-0000-4000-8000-0000000000cc not found"`, ""},
		{"// the task deadbeef word", ""},
		{"git config user.email dev@gmail.com", "an email address outside the project's and the test domains"},
		{"report@" + "koecode." + "dev", "an email address outside the project's and the test domains"},
		{"security@koecode.ai, t@example.com, e2e@example.invalid", ""},
		{"systemctl --user user@1000.service; rpc@identity.import.json", ""},
	} {
		root := t.TempDir()
		write(t, root, "x.go", tc.line+"\n")
		c := &checker{root: root}
		c.checkScanned("x.go")
		switch {
		case tc.want == "" && len(c.problems) != 0:
			t.Errorf("%q: unexpected %s", tc.line, problems(c))
		case tc.want != "" && (len(c.problems) != 1 || !strings.Contains(c.problems[0], "x.go:1: "+tc.want)):
			t.Errorf("%q: got %q, want one %q", tc.line, c.problems, tc.want)
		}
	}
}

// The public documents get the infrastructure patterns too; the scanned
// files only the process ones, since tests use /home paths as neutral data.
func TestScannedSkipsInfraPatterns(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a_test.go", `home := "/home/alex/code"; arn := "arn:aws:s3:::x"`+"\n")
	c := &checker{root: root}
	c.checkScanned("a_test.go")
	c.checkInternal("a_test.go")
	if len(c.problems) != 2 {
		t.Fatalf("%d problems, want the 2 of checkInternal:\n%s", len(c.problems), problems(c))
	}
}

// With keys, a scanned file is checked only for those kinds.
func TestKeys(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.ts", "const root = '/Users/demo'; // plan 5\n// US"+"3-1: the queue\n")
	c := &checker{root: root, keys: []string{"requirement"}}
	c.checkScanned("a.ts")
	if len(c.problems) != 1 || !strings.Contains(c.problems[0], "a.ts:2: a requirement") {
		t.Fatalf("problems: %q, want only the requirement", c.problems)
	}
}

func TestPrivateTerms(t *testing.T) {
	terms, err := parsePrivate("# names\n\nzorblax\nstudio-lab\nÁurea\nre:bucket-[a-z]+\n")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	write(t, root, "x.md", "fine words\nthe host Zorblax.local\nzorblaxes is another word\nZORBLAX-LAB\nhola áurea\nmy-bucket-one\nstudio.local studio-lab-2\nmy-zorblax\nstudio-lab.\n")
	c := &checker{root: root, private: terms}
	c.checkScanned("x.md")
	want := []string{`x.md:2: a private name ("Zorblax")`, `x.md:4: a private name ("ZORBLAX")`, `x.md:5: a private name ("áurea")`, `x.md:6: a private name ("bucket-one")`,
		`x.md:8: a private name ("zorblax")`, `x.md:9: a private name ("studio-lab")`}
	if !slices.Equal(c.problems, want) {
		t.Fatalf("problems: %q, want %q", c.problems, want)
	}
	c = &checker{root: root}
	if c.checkScanned("x.md"); len(c.problems) != 0 {
		t.Fatalf("problems with no private file: %q", c.problems)
	}
	for _, bad := range []string{"", "# only a comment\n", "re:("} {
		if _, err := parsePrivate(bad); err == nil {
			t.Errorf("parsePrivate(%q) accepted", bad)
		}
	}
}

func TestAllow(t *testing.T) {
	root := t.TempDir()
	write(t, root, "templates/spec.md", "- **FR-"+"001**: System MUST\n")
	write(t, root, "prompts.go", `"requirements (FR-`+`001…)"`+"\n")
	write(t, root, "other.go", "// FR-"+"002 and plan 7\n")
	write(t, root, "own_test.go", "// FR-"+"003, plan 8, task 1234abcd\n")
	allow, err := parseAllow("templates/:requirement,prompts.go:requirement,own_test.go:*,gone.go:plan")
	if err != nil {
		t.Fatal(err)
	}
	c := &checker{root: root, allow: allow}
	for _, f := range []string{"templates/spec.md", "prompts.go", "other.go", "own_test.go"} {
		c.checkScanned(f)
	}
	c.checkAllowances()
	got := problems(c)
	for _, want := range []string{"other.go:1: a requirement", "other.go:1: a KoeCode plan number", "gone.go:0: -allow gone.go:plan matches nothing"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if len(c.problems) != 3 {
		t.Errorf("%d problems, want 3:\n%s", len(c.problems), got)
	}
	for _, bad := range []string{"x", ":plan", "x:"} {
		if _, err := parseAllow(bad); err == nil {
			t.Errorf("parseAllow(%q) accepted", bad)
		}
	}
}

// scanned lists the tracked and the new files, not the ignored ones, and
// checkScanned skips binaries.
func TestScanned(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	write(t, root, ".gitignore", "build/\n")
	write(t, root, "tracked.go", "// plan 5\n")
	write(t, root, "sub/new.md", "FR-"+"009\n")
	write(t, root, "build/out.txt", "plan 6\n")
	write(t, root, "blob.bin", "plan 7\x00\n")
	git("add", "tracked.go")
	files, err := scanned(root, []string{"."})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(files, " "); got != ".gitignore blob.bin sub/new.md tracked.go" {
		t.Fatalf("scanned: %s", got)
	}
	c := &checker{root: root}
	for _, f := range files {
		c.checkScanned(f)
	}
	if c.nScanned != 3 || len(c.problems) != 2 {
		t.Fatalf("%d scanned, problems:\n%s", c.nScanned, problems(c))
	}
}
