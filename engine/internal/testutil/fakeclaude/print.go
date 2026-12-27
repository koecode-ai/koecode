// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
)

// isPrint reports whether the CLI was run headless (-p / --print).
func isPrint(args []string) bool {
	for _, a := range args {
		if a == "-p" || a == "--print" {
			return true
		}
	}
	return false
}

// runPrint plays the script's PrintMode as `claude -p --output-format
// stream-json --verbose` writes it: system/init, the steps, result.
func runPrint(args []string) int {
	ps := headless(args).PrintMode
	if ps == nil {
		ps = &script.PrintScript{}
	}
	if hasStreamInput(args) {
		input := json.NewDecoder(os.Stdin)
		sessionID := ids.UUID()
		for {
			var user struct{ Message struct{ Content string } }
			if err := input.Decode(&user); err != nil {
				return 0
			}
			turn := ps.Pick(user.Message.Content)
			if status := printTurn(args, sessionID, user.Message.Content, turn); status != 0 || turn.NoResult {
				return status
			}
		}
	}
	for i, a := range args {
		if (a == "-p" || a == "--print") && i+1 < len(args) {
			return printTurn(args, ids.UUID(), args[i+1], ps.Pick(args[i+1]))
		}
	}
	return printTurn(args, ids.UUID(), "", ps)
}

func printTurn(args []string, sessionID, prompt string, ps *script.PrintScript) int {
	if ps.RejectOption != "" && slices.Contains(args, ps.RejectOption) {
		fmt.Fprintf(os.Stderr, "error: unknown option '%s'\n", ps.RejectOption)
		return 1
	}
	model := ps.Model
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--model" && model == "" {
			model = args[i+1]
		}
	}
	if model == "" {
		model = "claude-fake"
	}
	cwd, _ := os.Getwd()
	f := printFake(args, sessionID, cwd, prompt)
	emit := func(v map[string]any) {
		v["session_id"] = sessionID
		b, _ := json.Marshal(v)
		os.Stdout.Write(append(b, '\n'))
	}
	// An agent that hangs ignores SIGTERM and SIGHUP from its start, not
	// from its Hang step: a test waits for an earlier step (a child's pid
	// file) and then cancels, and a SIGTERM before the Hang step would end
	// the fake early.
	for _, st := range ps.Steps {
		if st.Hang {
			signal.Ignore(syscall.SIGTERM, syscall.SIGHUP)
			break
		}
	}
	if !ps.NoInit {
		emit(map[string]any{"type": "system", "subtype": "init", "model": model, "cwd": cwd, "tools": []string{}})
	}
	start := time.Now()
	for i, st := range ps.Steps {
		switch {
		case st.Text != "":
			emit(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "text", "text": st.Text},
			}}})
		case st.Tool != nil:
			id := st.Tool.ID
			if id == "" {
				id = "toolu_" + strconv.Itoa(i)
			}
			input := st.Tool.Input
			if input == nil {
				input = map[string]any{}
			}
			emit(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "tool_use", "id": id, "name": st.Tool.Name, "input": input},
			}}})
			if !st.Tool.Pending {
				emit(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
					map[string]any{"type": "tool_result", "tool_use_id": id, "content": st.Tool.Result, "is_error": st.Tool.IsError},
				}}})
			}
		case st.SleepMS > 0:
			time.Sleep(time.Duration(st.SleepMS) * time.Millisecond)
		case len(st.Spawn) > 0:
			cmd := exec.Command(st.Spawn[0], st.Spawn[1:]...)
			if _, err := platform.StartTree(cmd, platform.TreeSpec{Outlive: true}, nil); err != nil {
				fmt.Fprintln(os.Stderr, "fakeclaude: spawn:", err)
				return 2
			}
			if st.PIDFile != "" {
				_ = os.WriteFile(st.PIDFile, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
			}
		case st.Raw != "":
			os.Stdout.WriteString(st.Raw + "\n")
		case st.Hang:
			hang()
		case st.Write != nil:
			path := f.expand(st.Write.Path)
			err := os.MkdirAll(dirOf(path), 0o755)
			if err == nil {
				err = os.WriteFile(path, []byte(f.expand(st.Write.Text)), 0o644)
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, "fakeclaude: write:", err)
			}
		case st.MCP != nil:
			f.mcpSession(*st.MCP)
		}
	}
	if ps.Stderr != "" {
		os.Stderr.WriteString(ps.Stderr)
	}
	if !ps.NoResult {
		text := ps.Result
		if text == "" {
			text = "ok"
		}
		usage := map[string]any{}
		for k, v := range ps.Usage {
			usage[k] = v
		}
		res := map[string]any{
			"type": "result", "subtype": "success", "is_error": ps.IsError, "result": text,
			"num_turns": ps.Turns, "usage": usage,
		}
		if ps.IsError {
			res["subtype"] = "error_during_execution"
		}
		if ps.DurationMS > 0 {
			res["duration_ms"] = ps.DurationMS
		} else {
			res["duration_ms"] = time.Since(start).Milliseconds()
		}
		if ps.CostUSD > 0 {
			res["total_cost_usd"] = ps.CostUSD
		}
		for k, v := range ps.ResultFields {
			res[k] = v
		}
		emit(res)
	}
	return ps.Exit
}

// printFake is the fake of a headless run, for its MCP steps and the
// expansion of their arguments: the user prompt, --mcp-config, the cwd,
// its own pid ({{pid}}) and the environment ({{env:NAME}}).
func printFake(args []string, sessionID, cwd, prompt string) *fake {
	f := &fake{sessionID: sessionID, cwd: cwd, vars: map[string]string{"cwd": cwd, "session_id": sessionID, "pid": strconv.Itoa(os.Getpid())}}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--mcp-config" {
			f.mcpConfig = args[i+1]
		}
	}
	f.vars["prompt"] = prompt
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			f.vars["env:"+k] = v
		}
	}
	return f
}

// hang blocks until the fake is killed. A bare select {} is not enough: a
// fake with no other goroutine alive is then ended by the runtime («all
// goroutines are asleep - deadlock!»), as it is on Windows, where nothing
// else may be running; a sleeping goroutine is not a deadlock.
func hang() {
	for {
		time.Sleep(time.Hour)
	}
}
