// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/fakeqwen/recordings"
	"koecode.ai/engine/internal/wire/koewire"
)

// recordingsDir holds Qwen Code's recordings.
const recordingsDir = "../../testutil/fakeqwen/recordings"

// recorded are the data of the lines of kind in recording name, and the
// arguments of its first launch.
func recorded(t *testing.T, name, kind string) (lines []json.RawMessage, args []string) {
	t.Helper()
	f, err := os.Open(filepath.Join(recordingsDir, name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		var l struct {
			Kind string          `json:"kind"`
			Args []string        `json:"args"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		if l.Kind == "launch" && args == nil {
			args = l.Args
		}
		if l.Kind == kind {
			lines = append(lines, l.Data)
		}
	}
	return lines, args
}

// launchArgs is the argv of the launch of cfg, without the executable.
func launchArgs(t *testing.T, cfg provider.SessionConfig, resume string) []string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the launch read from the line of a POSIX login shell, which Windows has not")
	}
	cfg.SessionID = "S1"
	dir := t.TempDir()
	spec, err := launch(tuihooks.LaunchInput{Config: cfg, Resume: resume, New: "N1",
		HookFile: filepath.Join(dir, defaultsFile), InputFile: filepath.Join(dir, inputFile), StreamFile: filepath.Join(dir, streamFile),
		Shell: "/bin/sh"})
	if err != nil {
		t.Fatal(err)
	}
	// The shell's line: exec '<qwen>' '<arg>'…
	line := spec.Args[len(spec.Args)-1]
	_, cmd, ok := strings.Cut(line, "exec ")
	if !ok {
		t.Fatalf("line %q", line)
	}
	var words []string
	for _, w := range strings.Split(cmd, "' '") {
		words = append(words, strings.ReplaceAll(strings.Trim(w, "'"), `'\''`, "'"))
	}
	if words[0] != DefaultExecutable {
		t.Fatalf("executable %q", words[0])
	}
	return words[1:]
}

// Qwen Code's own question tool is excluded from every launch, whatever
// the mode, the resume or the MCP server; the engine's ask_user and the
// KoeCode tools that ask nothing are allowed whenever the server is there,
// and nothing else is.
func TestLaunchExcludesItsQuestionTool(t *testing.T) {
	askUser := provider.KoeCodeToolPrefix + catalog.AskUserTool
	for _, mode := range []koewire.PermissionMode{"", koewire.PermissionModeDefault, koewire.PermissionModePlan, koewire.PermissionModeAcceptEdits,
		koewire.PermissionModeBypassPermissions, koewire.PermissionModeAutoMode} {
		for _, mcp := range []*provider.MCPServer{nil, koecodeMCP} {
			for _, resume := range []string{"", "R1"} {
				for _, koe := range []bool{false, true} {
					args := launchArgs(t, provider.SessionConfig{PermissionMode: mode, KoeCodeMCP: mcp, Orchestrator: koe}, resume)
					i := slices.Index(args, "--exclude-tools")
					if i < 0 || args[i+1] != "ask_user_question" || slices.Contains(args[i+2:], "ask_user_question") {
						t.Fatalf("%q %v %q: %q", mode, mcp != nil, resume, args)
					}
					j := slices.Index(args, "--allowed-tools")
					if mcp == nil {
						if j >= 0 || slices.Contains(args, "--mcp-config") {
							t.Fatalf("no server, yet %q", args)
						}
						continue
					}
					want := append(provider.KoeCodeNoAskTools(koe), askUser)
					if j != len(args)-len(want)-1 || !slices.Equal(args[j+1:], want) {
						t.Fatalf("allowed %q, want %q", args[j+1:], want)
					}
				}
			}
		}
	}
}

// The approval mode is the engine's permission mode as Qwen Code names
// it; one it has no name for is no launch.
func TestLaunchApprovalMode(t *testing.T) {
	for mode, want := range map[koewire.PermissionMode]string{"": "default", koewire.PermissionModeAcceptEdits: "auto-edit",
		koewire.PermissionModeBypassPermissions: "yolo", koewire.PermissionModeAutoMode: "auto", koewire.PermissionModePlan: "plan"} {
		args := launchArgs(t, provider.SessionConfig{PermissionMode: mode}, "")
		if i := slices.Index(args, "--approval-mode"); i < 0 || args[i+1] != want {
			t.Errorf("%q: %q", mode, args)
		}
	}
	in := tuihooks.LaunchInput{Config: provider.SessionConfig{PermissionMode: "weird"}, New: "N1", HookFile: "/s/" + defaultsFile,
		InputFile: "/s/" + inputFile, StreamFile: "/s/" + streamFile}
	if _, err := launch(in); err == nil {
		t.Error("an unknown mode was launched")
	}
	in.Config.PermissionMode, in.HookFile = "", ""
	if _, err := launch(in); err == nil {
		t.Error("a launch without its defaults file")
	}
	in.HookFile, in.New = "/s/"+defaultsFile, ""
	if _, err := launch(in); err == nil {
		t.Error("a launch with no conversation")
	}
}

// The launch is the one the recordings were made with: the recorded
// options in their order (text's are where every launch starts), with the
// session's files in its folder, and the engine's prompt besides. Without a prompt of the session's, the engine's
// default one goes.
func TestLaunchAsRecorded(t *testing.T) {
	// shape is args with the files by their names, the conversation as
	// {{session}}, the MCP server's JSON and the allowed tools as
	// placeholders, and no prompt.
	shape := func(args []string) []string {
		var out []string
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "--append-system-prompt":
				i++
				continue
			case a == "--mcp-config":
				out = append(out, a, "{{mcp}}")
				i++
				continue
			case a == "--allowed-tools":
				return append(out, a, "{{tools}}")
			case strings.Contains(a, "/events"):
				a = "events"
			case strings.Contains(a, "/input"):
				a = "input"
			case a == "N1":
				a = "{{session}}"
			}
			out = append(out, a)
		}
		return out
	}
	for name, mcp := range map[string]*provider.MCPServer{"text": nil, "mcp_allowed": koecodeMCP} {
		_, rec := recorded(t, name, "launch")
		args := launchArgs(t, provider.SessionConfig{KoeCodeMCP: mcp}, "")
		got, want := shape(args), shape(rec)
		if mcp == nil {
			// text was recorded with nothing after the approval mode.
			got = got[:min(len(got), len(want))]
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, recorded %q", name, got, want)
		}
		i := slices.Index(args, "--append-system-prompt")
		if i < 0 || !strings.Contains(args[i+1], "KoeCode") {
			t.Errorf("%s: no default prompt in %q", name, args)
		}
	}
}

// The event table installs no PermissionRequest and no hook only one
// agent has, and the profile's values are Qwen Code's: idle alone is at
// rest, requests paired by the model's call id and closed on their own
// channel, prompts and answers on the input file, questions with the
// engine's ask_user, the cancel in the terminal, /clear the one in-place
// restart.
func TestProfile(t *testing.T) {
	p := qwenProfile()
	var names []string
	for _, h := range p.Events {
		names = append(names, h.Name)
		if h.Since.Known() {
			t.Errorf("%s: since %s", h.Name, h.Since)
		}
	}
	for _, not := range []string{"PermissionRequest", "Interrupt", "Elicitation", "ElicitationResult", "MessageDisplay"} {
		if slices.Contains(names, not) {
			t.Errorf("%s is installed", not)
		}
	}
	for _, must := range []string{"SessionStart", "SessionEnd", "UserPromptSubmit", "Stop", "StopFailure", "Notification", "PreToolUse", "PostToolUse", "PostToolBatch"} {
		if !slices.Contains(names, must) {
			t.Errorf("%s is not installed", must)
		}
	}
	if p.App != "qwen-code" || !slices.Equal(p.AtRest, []string{"idle"}) || p.WentOnGrants {
		t.Errorf("reports: %q %q %v", p.App, p.AtRest, p.WentOnGrants)
	}
	if p.Requests != tuihooks.PairByCallID || p.Prompt != tuihooks.ChannelInputFile || p.Permission != tuihooks.ChannelInputFile ||
		p.Cancel != tuihooks.ChannelTerminal || p.Questions != tuihooks.QuestionsEngine {
		t.Errorf("channels: %+v", p)
	}
	if p.Hooks.Option != "" || len(p.Hooks.CommandOnly) != 0 || p.Hooks.Timeout != 5 || p.Hooks.File != defaultsFile {
		t.Errorf("install: %+v", p.Hooks)
	}
	if !reflect.DeepEqual(p.Restarts.Ends, []string{"clear"}) || !reflect.DeepEqual(p.Restarts.Starts, map[string]string{"clear": "clear"}) {
		t.Errorf("restarts: %+v", p.Restarts)
	}
	if p.Keys.Permission != nil || p.Keys.Question != nil {
		t.Error("keys typed for an answer")
	}
	if p.Keys.Cancel != "\x03" {
		t.Errorf("cancel key %q, want one Ctrl+C", p.Keys.Cancel)
	}
	if p.Files.Input != inputFile || p.Files.Stream != streamFile || p.Input != inputCommands {
		t.Errorf("the session's files: %+v %+v", p.Files, p.Input)
	}
	// The catalogue's choice: the CLI the recordings were made with, on
	// the systems they and the real CLI passed on (macOS, Linux and
	// Windows).
	if p.MinVersion != "0.29.9" || p.MinVersion != MinVersion || p.MinVersion.String() != recordings.Version() {
		t.Errorf("minimum version %q, recordings of %q", p.MinVersion, recordings.Version())
	}
	if !slices.Equal(p.Systems, []string{"darwin", "linux", "windows"}) || !slices.Equal(Systems(), p.Systems) {
		t.Errorf("systems %q", p.Systems)
	}
}

// The input file's commands are the ones the recordings' CLI read: the
// prompt of text, and the answers of permission and permission_refused.
func TestInputCommands(t *testing.T) {
	var want [][]byte
	for _, c := range []struct {
		name string
		i    int
	}{{"text", 0}, {"permission", 1}, {"permission_refused", 1}} {
		lines, _ := recorded(t, c.name, "input")
		want = append(want, lines[c.i])
	}
	w, err := tuihooks.CreateInputFile(filepath.Join(t.TempDir(), inputFile), inputCommands)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	var prompt struct{ Text string }
	var answer struct {
		RequestID string `json:"request_id"`
	}
	_ = json.Unmarshal(want[0], &prompt)
	_ = json.Unmarshal(want[1], &answer)
	for _, err := range []error{w.Submit(prompt.Text), w.Answer(answer.RequestID, true), w.Answer(answer.RequestID, false)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(w.Path())
	got := bytes.Split(bytes.TrimSuffix(data, []byte{'\n'}), []byte{'\n'})
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range got {
		var g, wv any
		_ = json.Unmarshal(got[i], &g)
		_ = json.Unmarshal(want[i], &wv)
		if !reflect.DeepEqual(g, wv) {
			t.Errorf("wrote %s, recorded %s", got[i], want[i])
		}
	}
}
