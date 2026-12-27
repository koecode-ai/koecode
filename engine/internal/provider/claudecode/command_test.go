// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestBuildCommandNewSession(t *testing.T) {
	cmd := BuildCommand(CommandConfig{
		Cwd:          "/work/app",
		NewSessionID: "8f1c2d3e-0000-4000-8000-000000000001",
		Name:         "  App Mac ",
		SettingsPath: "/data/hooks/S1.json",
		SystemPrompt: "Line one\nIt's line two",
		Shell:        "/bin/zsh",
	})
	if cmd.Dir != "/work/app" {
		t.Fatalf("dir = %q", cmd.Dir)
	}
	wantArgv := []string{"claude", "--session-id", "8f1c2d3e-0000-4000-8000-000000000001", "--name", "App Mac",
		"--settings", "/data/hooks/S1.json", "--append-system-prompt", "Line one\nIt's line two"}
	if !reflect.DeepEqual(cmd.Argv, wantArgv) {
		t.Fatalf("argv = %q", cmd.Argv)
	}
	// Windows starts the CLI itself (Argv), with no login shell.
	if runtime.GOOS == "windows" {
		return
	}
	if cmd.Shell != "/bin/zsh" {
		t.Fatalf("shell = %q", cmd.Shell)
	}
	wantLine := `exec 'claude' '--session-id' '8f1c2d3e-0000-4000-8000-000000000001' '--name' 'App Mac' ` +
		`'--settings' '/data/hooks/S1.json' '--append-system-prompt' 'Line one` + "\n" + `It'\''s line two'`
	if want := []string{"-l", "-i", "-c", wantLine}; !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("args =\n%q\nwant\n%q", cmd.Args, want)
	}
}

func TestBuildCommandResumeWinsAndDefaults(t *testing.T) {
	argv := BuildCommand(CommandConfig{
		ResumeSessionID: "abc",
		NewSessionID:    "def",
		Name:            "   ",
		PermissionMode:  koewire.PermissionModeDefault,
		Shell:           "/bin/sh",
	}).Argv
	if !reflect.DeepEqual(argv, []string{"claude", "--resume", "abc", "--permission-mode", "default"}) {
		t.Fatalf("argv = %q", argv)
	}
	if got := BuildCommand(CommandConfig{Shell: "/bin/sh"}).Argv; !reflect.DeepEqual(got, []string{"claude"}) {
		t.Fatalf("bare argv = %q", got)
	}
}

// A mode is one argument whatever it holds; how the login shell's line
// quotes it is TestCommandLineRoundTrip's.
func TestPermissionModes(t *testing.T) {
	for mode, want := range map[koewire.PermissionMode][]string{
		"":                                      nil,
		koewire.PermissionModeDefault:           {"--permission-mode", "default"},
		"autoMode":                              {"--permission-mode", "auto"},
		koewire.PermissionModeAcceptEdits:       {"--permission-mode", "acceptEdits"},
		koewire.PermissionModeBypassPermissions: {"--permission-mode", "bypassPermissions"},
		koewire.PermissionModePlan:              {"--permission-mode", "plan"},
		"evil; rm -rf /":                        {"--permission-mode", "evil; rm -rf /"},
	} {
		argv := BuildCommand(CommandConfig{PermissionMode: mode, Executable: "/opt/claude", Shell: "/bin/sh"}).Argv
		if want := append([]string{"/opt/claude"}, want...); !reflect.DeepEqual(argv, want) {
			t.Errorf("mode %q: argv = %q, want %q", mode, argv, want)
		}
	}
}

// The whole command of each mode, new and resumed: a mode changes only the
// value of --permission-mode. Koe runs in autoMode.
func TestCommandOfEachMode(t *testing.T) {
	for _, c := range []struct {
		mode koewire.PermissionMode
		flag []string
	}{
		{koewire.PermissionModeDefault, []string{"--permission-mode", "default"}},
		{koewire.PermissionModeAcceptEdits, []string{"--permission-mode", "acceptEdits"}},
		{koewire.PermissionModePlan, []string{"--permission-mode", "plan"}},
		{koewire.PermissionModeAutoMode, []string{"--permission-mode", "auto"}},
		{koewire.PermissionModeBypassPermissions, []string{"--permission-mode", "bypassPermissions"}},
		{"", nil},
	} {
		for _, resume := range []bool{false, true} {
			cfg := CommandConfig{NewSessionID: "new", Name: "App", SettingsPath: "/s.json", MCPConfig: "{}", SystemPrompt: "sys",
				PluginDirs: []string{"/p"}, PermissionMode: c.mode, Model: "opus", Effort: "high", Shell: "/bin/sh"}
			want := []string{"claude", "--session-id", "new"}
			if resume {
				cfg.ResumeSessionID = "old"
				want = []string{"claude", "--resume", "old"}
			}
			want = append(want, "--name", "App", "--settings", "/s.json", "--mcp-config", "{}", "--append-system-prompt", "sys", "--plugin-dir", "/p")
			want = append(append(want, c.flag...), "--model", "opus", "--effort", "high")
			if argv := BuildCommand(cfg).Argv; !reflect.DeepEqual(argv, want) {
				t.Errorf("mode %q, resume %v: argv = %q, want %q", c.mode, resume, argv, want)
			}
		}
	}
}

func TestBuildCommandModel(t *testing.T) {
	for model, want := range map[string][]string{
		"":                 nil,
		"default":          nil,
		"  ":               nil,
		"opus":             {"--model", "opus"},
		"claude-haiku-5-5": {"--model", "claude-haiku-5-5"},
		"a'b":              {"--model", "a'b"},
	} {
		argv := BuildCommand(CommandConfig{Model: model, PermissionMode: koewire.PermissionModePlan, Executable: "/opt/claude", Shell: "/bin/sh"}).Argv
		if want := append([]string{"/opt/claude", "--permission-mode", "plan"}, want...); !reflect.DeepEqual(argv, want) {
			t.Errorf("model %q: argv = %q, want %q", model, argv, want)
		}
	}
}

// The initial prompt comes after --, so one that starts with - is not an
// option; with no shell given, the user's login shell runs the CLI (Unix).
func TestInitialPromptAndShellDefault(t *testing.T) {
	cmd := BuildCommand(CommandConfig{InitialPrompt: "-x 'quoted'", Shell: ""})
	if argv := cmd.Argv; len(argv) < 2 || !reflect.DeepEqual(argv[len(argv)-2:], []string{"--", "-x 'quoted'"}) {
		t.Fatalf("argv = %q", cmd.Argv)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if cmd.Shell == "" {
		t.Fatal("no login shell")
	}
	if line := cmd.Args[len(cmd.Args)-1]; !strings.HasSuffix(line, ` '--' '-x '\''quoted'\'''`) {
		t.Fatalf("line = %q", line)
	}
}

// TestCommandLineRoundTrip runs the built line through real shells with a
// stand-in executable that prints its arguments: every value arrives as one
// argument, byte for byte, newlines and quotes included.
func TestCommandLineRoundTrip(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "fake-claude")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '%s\\0' \"$a\"; done\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	prompt := "Línea 1\nline 'two' \"three\" $HOME `x` \\ end\n\ttab"
	cfg := CommandConfig{
		NewSessionID:   "id-1",
		Name:           "Ñame 'q'",
		SettingsPath:   filepath.Join(dir, "a b.json"),
		SystemPrompt:   prompt,
		PermissionMode: "autoMode",
		InitialPrompt:  "-first\nprompt",
		Executable:     exe,
	}
	for _, sh := range []string{"/bin/sh", "/bin/bash", "/bin/zsh"} {
		if _, err := os.Stat(sh); err != nil {
			continue
		}
		cmd := BuildCommand(cfg)
		// -l -i would read the user's profile; the quoting is what is tested.
		out, err := exec.Command(sh, "-c", cmd.Args[len(cmd.Args)-1]).Output()
		if err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
		want := []string{"--session-id", "id-1", "--name", "Ñame 'q'", "--settings", cfg.SettingsPath,
			"--append-system-prompt", prompt, "--permission-mode", "auto", "--", "-first\nprompt"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: args =\n%q\nwant\n%q", sh, got, want)
		}
	}
}

func TestLaunchIDs(t *testing.T) {
	for _, c := range []struct {
		id         string
		transcript bool
		resume, nw string
	}{
		{"", false, "", ""},
		{"", true, "", ""},
		{"x", false, "", "x"},
		{"x", true, "x", ""},
	} {
		r, n := LaunchIDs(c.id, c.transcript)
		if r != c.resume || n != c.nw {
			t.Errorf("LaunchIDs(%q, %v) = %q, %q", c.id, c.transcript, r, n)
		}
	}
}

// Expected values produced by the CLI's own function under Node.
func TestEncodedName(t *testing.T) {
	if got := EncodedName("/home/sam/src/koecode/app"); got != "-home-sam-src-koecode-app" {
		t.Errorf("short = %q", got)
	}
	if got := EncodedName("/home/me/Projects/Café 😀/x"); got != "-home-me-Projects-Caf-----x" {
		t.Errorf("unicode = %q", got)
	}
	if got := EncodedName("/home/me/" + strings.Repeat("a", 230)); got != "-home-me-"+strings.Repeat("a", 191)+"-yubr7u" {
		t.Errorf("long = %q", got)
	}
	nested := EncodedName("/private/tmp/" + strings.Repeat("carpeta-larga/", 16) + "fin")
	if !strings.HasSuffix(nested, "-carpe-s2lj0o") || len(nested) != maxEncodedLength+len("-s2lj0o") {
		t.Errorf("nested = %q", nested)
	}
	if got := EncodedName(strings.Repeat("Z", 250)); got != strings.Repeat("Z", 200)+"-ijqjsw" {
		t.Errorf("Z = %q", got)
	}
	if got := EncodedName("/" + strings.Repeat("b", 199)); got != "-"+strings.Repeat("b", 199) {
		t.Errorf("boundary = %q", got)
	}
}

func TestTranscriptPaths(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	id := "AAAA-1"
	if ExistingTranscript(home, cwd, id) != "" {
		t.Fatal("found a transcript in an empty home")
	}
	p := TranscriptPath(home, cwd, id)
	if filepath.Base(p) != "aaaa-1.jsonl" || filepath.Dir(filepath.Dir(p)) != ProjectsRoot(home) {
		t.Fatalf("path = %q", p)
	}
	other := filepath.Join(ProjectsRoot(home), "elsewhere")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "aaaa-1.jsonl"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ExistingTranscript(home, cwd, id); got != filepath.Join(other, "aaaa-1.jsonl") {
		t.Fatalf("fallback = %q", got)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ExistingTranscript(home, cwd, id); got != p {
		t.Fatalf("expected = %q", got)
	}
}

// An engine started inside a Claude Code session must not pass that
// session's markers on: the CLI would take itself for a child and stop
// saving its transcript.
func TestEnvDropsParentSessionMarkers(t *testing.T) {
	base := []string{"PATH=/bin", "CLAUDECODE=1", "CLAUDE_CODE_CHILD_SESSION=1", "CLAUDE_CODE_SESSION_ID=x",
		"CLAUDE_CODE_ENTRYPOINT=cli", "CLAUDE_PID=1", "ANTHROPIC_MODEL=haiku", "CLAUDE_CODE_USE_BEDROCK=1"}
	got := strings.Join(withoutParentMarkers(base, []string{"A=b"}), " ")
	want := "PATH=/bin ANTHROPIC_MODEL=haiku CLAUDE_CODE_USE_BEDROCK=1 A=b"
	if got != want {
		t.Errorf("env %q, want %q", got, want)
	}
}

// The CLI reports its state to its terminal unless
// CLAUDE_CODE_DISABLE_TERMINAL_TITLE is set: the engine never passes it
// on, from its own environment or from the configured one, to the
// session's terminal or any other command of the CLI.
func TestEnvNeverDisablesTheCLIStatus(t *testing.T) {
	t.Setenv(disableStatusVar, "1")
	for _, env := range [][]string{
		inheritedEnv(nil),
		inheritedEnv([]string{disableStatusVar + "=1"}),
		cliCommand("", []string{"claude"}, term.AfterProfile{}, t.TempDir(), []string{disableStatusVar + "=true"}).Env,
		BuildCommand(CommandConfig{Cwd: t.TempDir(), Env: []string{disableStatusVar + "=1"}}).Spec("s").Env,
	} {
		for _, kv := range env {
			if strings.HasPrefix(kv, disableStatusVar+"=") {
				t.Fatalf("the CLI's environment has %s", kv)
			}
		}
	}
}
