// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
)

// InputCommands are the names an agent gives the two commands of its
// input file (ChannelInputFile), the only ones the engine writes there:
// a prompt, {"type":Submit,"text":…}, and the answer to a request the
// agent showed, {"type":Answer,"request_id":…,"allowed":…}.
type InputCommands struct {
	Submit, Answer string
}

// ErrInputFileClosed is the error of a write after the input file was
// closed.
var ErrInputFileClosed = errors.New("tuihooks: the agent's input file is closed")

// InputFile is an agent's input file, which the agent reads as it runs.
// What it holds is as strong as keys typed in the agent's terminal (a
// prompt, an approval), so it is the session's own: made new by the
// engine, 0600 in the session's folder, only ever appended to, one whole
// JSON line per command, and never truncated or written again. This is
// its only writer.
type InputFile struct {
	cmds InputCommands
	path string

	mu sync.Mutex
	f  *os.File
}

// CreateInputFile makes the input file at path, which must not exist
// (a file already there, or a link, is refused), for the agent's command
// names cmds.
func CreateInputFile(path string, cmds InputCommands) (*InputFile, error) {
	if cmds.Submit == "" || cmds.Answer == "" {
		return nil, errors.New("tuihooks: the input file's commands are not named")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("tuihooks: the input file: %w", err)
	}
	// The umask may only take bits away; 0600 is what the file must be.
	// Windows has no POSIX modes: the file takes its folder's access list.
	if runtime.GOOS != "windows" {
		if err := f.Chmod(0o600); err != nil {
			_ = f.Close()
			_ = os.Remove(path)
			return nil, fmt.Errorf("tuihooks: the input file: %w", err)
		}
	}
	return &InputFile{cmds: cmds, path: path, f: f}, nil
}

// Path is the input file's path, which the agent is told.
func (w *InputFile) Path() string { return w.path }

// Submit sends the agent a prompt, which it runs once it is idle.
func (w *InputFile) Submit(text string) error {
	if text == "" {
		return errors.New("tuihooks: an empty prompt")
	}
	return w.write(struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{w.cmds.Submit, text})
}

// Answer answers the agent's request requestID: allowed or refused.
func (w *InputFile) Answer(requestID string, allowed bool) error {
	if requestID == "" {
		return errors.New("tuihooks: an answer to no request")
	}
	return w.write(struct {
		Type      string `json:"type"`
		RequestID string `json:"request_id"`
		Allowed   bool   `json:"allowed"`
	}{w.cmds.Answer, requestID, allowed})
}

// write appends one command as a whole line, in a single write.
func (w *InputFile) write(cmd any) error {
	b, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return ErrInputFileClosed
	}
	if _, err := w.f.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("tuihooks: the input file: %w", err)
	}
	return nil
}

// Close closes the file; a later command fails (ErrInputFileClosed). The
// file goes with the session's folder.
func (w *InputFile) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}
