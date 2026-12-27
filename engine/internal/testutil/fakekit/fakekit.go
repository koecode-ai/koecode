// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package fakekit is what the fake agents (fakeclaude, fakecodex,
// fakeopencode, fakeacp, fakeqwen) share: the JSON-lines files the tests
// read what they did from, their command lines, the scripts or recordings
// they load from the environment, the MCP client that starts the `koecode
// mcp` an agent was handed and calls its tools (RunMCP), and what a replay
// of a terminal agent does (replay.go).
package fakekit

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

// appendMu serializes the appends of a process.
var appendMu sync.Mutex

// AppendJSON appends v to the file at path as one JSON line, creating the
// file when it is missing.
func AppendJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	appendMu.Lock()
	defer appendMu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// RecordArgs writes args, a JSON array on one line, to the file the
// environment variable env names; nothing when it is unset.
func RecordArgs(env string, args []string) {
	if path := os.Getenv(env); path != "" {
		b, _ := json.Marshal(args)
		_ = os.WriteFile(path, append(b, '\n'), 0o600)
	}
}

// FromEnv loads with load what the environment variable env names (a
// script's path, a recording's name): the zero T, and no error, when it is
// unset.
func FromEnv[T any](env string, load func(string) (T, error)) (T, error) {
	if name := os.Getenv(env); name != "" {
		return load(name)
	}
	var zero T
	return zero, nil
}

// Exit writes a, as fmt.Println does, to stderr and exits with code.
func Exit(code int, a ...any) {
	fmt.Fprintln(os.Stderr, a...)
	os.Exit(code)
}
