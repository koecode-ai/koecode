// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command fakeqwen is the test double of the Qwen Code CLI. It replays a
// recording of the real CLI (package recordings, named in
// $FAKEQWEN_RECORDING) as the CLI did it: in its terminal (tui.go), its
// reports of its state (OSC 7501) on the PTY, its hooks posted to the URLs
// of the system defaults file ($QWEN_CODE_SYSTEM_DEFAULTS_PATH), its dual
// output written to --json-file and its input file (--input-file) polled
// and read; with --acp, the recording's ACP connection (acp.go). A launch
// whose arguments the recording could not have played is refused.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/testguard"
	"koecode.ai/engine/internal/testutil/fakekit"
	"koecode.ai/engine/internal/testutil/fakeqwen/recordings"
	"koecode.ai/engine/internal/testutil/fakeqwen/script"
)

// Exit codes of the fake besides the recording's own.
const (
	// errUsage: an argument the CLI does not take (as the CLI's own
	// parser refuses it).
	errUsage = 1
	// errSetup: no recording, or a launch it holds no part for.
	errSetup = 2
	// errReplay: what the engine wrote or typed is not what the
	// recording holds, or never came.
	errReplay = 3
)

// defaultsVar is the variable that names the system defaults file, where
// the engine puts its hooks.
const defaultsVar = "QWEN_CODE_SYSTEM_DEFAULTS_PATH"

func main() {
	testguard.Fake()
	rec, err := fakekit.FromEnv(script.EnvRecording, recordings.Load)
	if err != nil {
		fakekit.Exit(errSetup, "fakeqwen:", err)
	}
	args, err := dropArgs(os.Args[1:])
	if err != nil {
		fakekit.Exit(errSetup, "fakeqwen:", err)
	}
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println(version(rec))
		return
	}
	fakekit.RecordArgs(script.EnvArgs, args)
	l, err := parseArgs(args)
	if err != nil {
		fakekit.Exit(errUsage, err)
	}
	if rec == nil {
		fakekit.Exit(errSetup, "fakeqwen: no recording in", script.EnvRecording)
	}
	log := newLogger()
	if l.acp {
		os.Exit(replayACP(rec, log))
	}
	os.Exit(replayTUI(rec, l, log))
}

// version is what `qwen --version` prints.
func version(rec *recordings.Recording) string {
	if v := os.Getenv(script.EnvVersion); v != "" {
		return v
	}
	if rec != nil {
		return rec.Meta.Version
	}
	return recordings.Version()
}

// launch is a command line of the CLI.
type launch struct {
	acp                  bool
	jsonFile, inputFile  string
	session              string
	resume               bool
	approval             string
	model, systemPrompt  string
	mcpConfig            string
	excluded, allowed    []string
	hasExclude, hasAllow bool
}

// valueFlags are the options that take one value.
var valueFlags = []string{"--json-file", "--input-file", "--session-id", "--resume", "--approval-mode", "--model", "--append-system-prompt", "--mcp-config"}

// parseArgs reads args as the CLI does, for the options a recording or
// the engine uses; any other argument is refused, as the CLI refuses an
// option it does not know. --exclude-tools and --allowed-tools take every
// value up to the next option.
func parseArgs(args []string) (launch, error) {
	var l launch
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--acp":
			l.acp = true
		case slices.Contains(valueFlags, a):
			if i+1 >= len(args) {
				return l, fmt.Errorf("not enough arguments following: %s", strings.TrimPrefix(a, "--"))
			}
			i++
			v := args[i]
			switch a {
			case "--json-file":
				l.jsonFile = v
			case "--input-file":
				l.inputFile = v
			case "--session-id":
				l.session = v
			case "--resume":
				l.session, l.resume = v, true
			case "--approval-mode":
				l.approval = v
			case "--model":
				l.model = v
			case "--append-system-prompt":
				l.systemPrompt = v
			case "--mcp-config":
				l.mcpConfig = mcpConfig(v)
			}
		case a == "--exclude-tools" || a == "--allowed-tools":
			var vs []string
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				i++
				vs = append(vs, args[i])
			}
			if a == "--exclude-tools" {
				l.excluded, l.hasExclude = append(l.excluded, vs...), true
			} else {
				l.allowed, l.hasAllow = append(l.allowed, vs...), true
			}
		default:
			return l, fmt.Errorf("unknown argument: %s", a)
		}
	}
	return l, nil
}

// mcpConfig is the JSON of --mcp-config, as Qwen Code reads it: the file
// the value names, when there is one, else the value itself.
func mcpConfig(v string) string {
	if b, err := os.ReadFile(v); err == nil {
		return string(b)
	}
	return v
}

// mcpServers are the names of the servers of an --mcp-config.
func mcpServers(config string) []string {
	var c struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	_ = json.Unmarshal([]byte(config), &c)
	var out []string
	for name := range c.MCPServers {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// logger appends what the fake did to $FAKEQWEN_LOG, if set.
type logger struct {
	mu sync.Mutex
	f  *os.File
}

func newLogger() *logger {
	l := &logger{}
	if p := os.Getenv(script.EnvLog); p != "" {
		l.f, _ = os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	}
	return l
}

func (l *logger) printf(format string, args ...any) {
	if l.f == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.f, "%s "+format+"\n", append([]any{time.Now().Format("15:04:05.000")}, args...)...)
}

// dropArgs is args without those script.EnvDropArgs names.
func dropArgs(args []string) ([]string, error) {
	v := os.Getenv(script.EnvDropArgs)
	if v == "" {
		return args, nil
	}
	var drop []string
	if err := json.Unmarshal([]byte(v), &drop); err != nil {
		return nil, fmt.Errorf("%s: %w", script.EnvDropArgs, err)
	}
	return slices.DeleteFunc(args, func(a string) bool { return slices.Contains(drop, a) }), nil
}
