// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The programs the tests' terminals run are the test binary itself, the
// same on every system (no sh, printf or sleep on Windows): envProgram set
// in its environment makes it the program its first argument names
// (runProgram), and programRequest is a terminal/create that runs one.
const envProgram = "KOECODE_ACP_TEST_PROGRAM"

// runProgram runs the program args[0] with the rest of args and returns
// its exit status:
//   - "pwd": prints $KC_X, ":", its working folder and a newline, and
//     exits 3;
//   - "flood": prints abcdefgh and waits to be killed;
//   - "sleep": waits to be killed;
//   - "printf": prints its arguments after the first formatted by the
//     first;
//   - "env": prints $KC_LOGIN, ":" and $KC_REQ;
//   - "made": writes "grok" and a newline to made.txt.
func runProgram(args []string) int {
	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "pwd":
		wd, err := os.Getwd()
		if err != nil {
			return 2
		}
		fmt.Printf("%s:%s\n", os.Getenv("KC_X"), wd)
		return 3
	case "flood":
		fmt.Print("abcdefgh")
		time.Sleep(time.Hour)
	case "sleep":
		time.Sleep(time.Hour)
	case "printf":
		if len(args) < 2 {
			return 2
		}
		rest := make([]any, len(args)-2)
		for i, a := range args[2:] {
			rest[i] = a
		}
		fmt.Printf(args[1], rest...)
		return 0
	case "env":
		fmt.Print(os.Getenv("KC_LOGIN") + ":" + os.Getenv("KC_REQ"))
		return 0
	case "made":
		if os.WriteFile("made.txt", []byte("grok\n"), 0o600) != nil {
			return 2
		}
		return 0
	}
	return 2
}

// testProgram is the test binary's path, with / as the separator: a word
// that Git Bash and PowerShell read alike on Windows.
func testProgram(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(exe)
}

// programRequest is the params of a terminal/create that runs the program
// args names (runProgram), with env, more variables ("NAME=value" each),
// and outputLimit when above 0.
func programRequest(t *testing.T, args []string, outputLimit int, env ...string) json.RawMessage {
	t.Helper()
	type variable struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	vars := []variable{{envProgram, "1"}}
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		vars = append(vars, variable{name, value})
	}
	params := map[string]any{"command": testProgram(t), "args": args, "env": vars}
	if outputLimit > 0 {
		params["outputByteLimit"] = outputLimit
	}
	b, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
