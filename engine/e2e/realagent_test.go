// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && (opencode || codex)

package e2e

// What the real-agent e2e of OpenCode (opencode_real_test.go) and of Codex
// (codex_real_test.go) share: turns through `koecode client`, the session's
// state and chat, prompts and the measures at rest.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// Timeouts of a real model.
const (
	agentTurnTimeout   = 5 * time.Minute
	agentPromptTimeout = 3 * time.Minute
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// show is `session show --json`.
func (e *engine) show(t *testing.T, id string) koewire.Session {
	t.Helper()
	return clientJSON[koewire.Session](t, e, "session", "show", id)
}

// waitShow polls `session show` until cond holds.
func (e *engine) waitShow(t *testing.T, id, what string, timeout time.Duration, cond func(koewire.Session) bool) koewire.Session {
	t.Helper()
	var s koewire.Session
	testutil.EventuallyEvery(t, "session "+id+": "+what, timeout, 200*time.Millisecond, func() bool {
		code, out, _ := e.client(t, "session", "show", id, "--json")
		return code == 0 && json.Unmarshal([]byte(out), &s) == nil && cond(s)
	})
	return s
}

// history is the session's whole chat (`history --json`, one page).
func (e *engine) history(t *testing.T, id string) []koewire.ChatItem {
	t.Helper()
	return clientJSON[koewire.ChatHistoryResult](t, e, "history", id, "--limit", "500").Items
}

// answerUnderWay is how long a test waits, once the session works, for a
// long answer to be under way: the engine hands a reply to the chat only
// once it is complete (or cut short), so its text cannot be watched grow.
const answerUnderWay = 10 * time.Second

// assistantOnce is the text of items' assistant items, each with its own
// id: a reply is never shown twice.
func assistantOnce(t *testing.T, items []koewire.ChatItem) string {
	t.Helper()
	seen := map[string]bool{}
	reply := ""
	for _, it := range items {
		if it.Assistant == nil {
			continue
		}
		if seen[it.ID] {
			t.Errorf("the reply %s is shown twice", it.ID)
		}
		seen[it.ID] = true
		reply += it.Assistant.Text
	}
	return reply
}

func hasAssistantText(items []koewire.ChatItem) bool {
	return slices.ContainsFunc(items, func(it koewire.ChatItem) bool {
		return it.Assistant != nil && strings.TrimSpace(it.Assistant.Text) != ""
	})
}

func toolNames(tools []koewire.ChatTool) []string {
	var names []string
	for _, tl := range tools {
		names = append(names, fmt.Sprintf("%s(%s)", tl.Name, tl.State))
	}
	return names
}

// checkFile checks that the agent wrote the file in the project.
func checkFile(t *testing.T, e *engine, name, content string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.cwd, name))
	if err != nil {
		t.Fatalf("the agent did not write %s: %v\n%s", name, err, e.logs())
	}
	if !strings.Contains(string(b), content) {
		t.Errorf("%s holds %q, want %q", name, b, content)
	}
}

// longPrompt is a prompt of more than 2 KB with line breaks, accents and
// symbols, whose last line asks for a one-word reply.
func longPrompt() string {
	var b strings.Builder
	b.WriteString("This is a test of a long prompt. Do nothing with these lines:\n\n")
	for i := 1; b.Len() < 2600; i++ {
		fmt.Fprintf(&b, "Line %02d: «el veloz murciélago hindú comía feliz cardillo y kiwi» — {\"n\": %d} `tab\there` $HOME 'q' \"qq\"\n", i, i)
	}
	b.WriteString("\nReply only with the word: received")
	return b.String()
}

// marker is a word the model has never seen, for finding a turn again.
func marker(prefix string) string {
	return fmt.Sprintf("%s%06d", prefix, time.Now().UnixMicro()%1000000)
}

// userTexts are the user items' texts of a history.
func userTexts(items []koewire.ChatItem) []string {
	var texts []string
	for _, it := range items {
		if it.User != nil {
			texts = append(texts, it.User.Text)
		}
	}
	return texts
}

// restMeasure is the engine at rest with its sessions: the engine's own
// figures (engine.info --debug, three samples) and each process below it.
type restMeasure struct {
	Sessions  string                    `json:"sessions"`
	Samples   []koewire.EngineDebugInfo `json:"samples"`
	EngineKiB int                       `json:"engine_rss_kib"`
	// Processes are the engine's descendants: pid, ppid, RSS (KiB) and
	// the executable's name.
	Processes []restProcess `json:"processes"`
	// ChildrenKiB is the RSS of all of them together.
	ChildrenKiB int `json:"children_rss_kib"`
}

type restProcess struct {
	PID    int    `json:"pid"`
	PPID   int    `json:"ppid"`
	RSSKiB int    `json:"rss_kib"`
	Name   string `json:"name"`
}

// measureAtRest samples the engine at rest: three engine.info --debug
// spaced by 5 s, then ps over the engine and its descendants.
func (e *engine) measureAtRest(t *testing.T, what string, settle time.Duration) restMeasure {
	t.Helper()
	time.Sleep(settle)
	m := restMeasure{Sessions: what}
	for i := range 3 {
		if i > 0 {
			time.Sleep(5 * time.Second)
		}
		info := clientJSON[koewire.EngineInfoResult](t, e, "info", "--debug")
		if info.Debug == nil {
			t.Fatalf("info --debug without debug figures: %+v", info)
		}
		m.Samples = append(m.Samples, *info.Debug)
	}
	pid := e.cmd.Process.Pid
	list := append([]int{pid}, descendants(t, pid)...)
	strs := make([]string, len(list))
	for i, p := range list {
		strs[i] = strconv.Itoa(p)
	}
	out, err := exec.Command("ps", "-o", "pid=,ppid=,rss=,comm=", "-p", strings.Join(strs, ",")).Output()
	if err != nil {
		t.Fatalf("ps: %v", err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		var p restProcess
		p.PID, _ = strconv.Atoi(f[0])
		p.PPID, _ = strconv.Atoi(f[1])
		p.RSSKiB, _ = strconv.Atoi(f[2])
		p.Name = filepath.Base(strings.Join(f[3:], " "))
		if p.PID == pid {
			m.EngineKiB = p.RSSKiB
			continue
		}
		m.Processes = append(m.Processes, p)
		m.ChildrenKiB += p.RSSKiB
	}
	b, _ := json.Marshal(m)
	t.Logf("MEASURE %s", b)
	var table strings.Builder
	fmt.Fprintf(&table, "%s — engine %d KiB, its processes %d KiB:\n", what, m.EngineKiB, m.ChildrenKiB)
	for _, p := range m.Processes {
		fmt.Fprintf(&table, "  %d %d %d %s\n", p.PID, p.PPID, p.RSSKiB, p.Name)
	}
	t.Log(table.String())
	return m
}

// envVars parses the output of env (a value with line breaks keeps its
// first line).
func envVars(out string) map[string]string {
	vars := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(l, "="); ok && k != "" && !strings.ContainsAny(k, " \t") {
			vars[k] = v
		}
	}
	return vars
}

// processEnvText is what the system shows of another process's
// environment, "" when it shows nothing, and the separator of its
// variables: /proc/<pid>/environ on Linux (NUL), `ps -E` on macOS (the
// command line followed by the variables, separated by spaces).
func processEnvText(pid int) (text, sep string) {
	if runtime.GOOS == "linux" {
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
		return string(b), "\x00"
	}
	out, _ := exec.Command("ps", "-E", "-ww", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	return string(out), " "
}

// projectTasks is the project's tasks as a paired KoeWire client sees them.
func (e *engine) projectTasks(t *testing.T, projectID string) []koewire.Task {
	t.Helper()
	dev := newKoeWireDevice(t, "android de prueba")
	c4 := dev.dial(t, dev.pairPIN(t, e))
	return call(t, c4, koewire.RPCTaskList,
		&koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: projectID}).Tasks
}
