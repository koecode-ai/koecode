// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/testguard"
	"koecode.ai/engine/internal/wire/koewire"
)

// Error codes of the client's fs and terminal answers.
const (
	// codeResourceNotFound is ACP's "resource not found": a file or
	// terminal that is not there.
	codeResourceNotFound = -32002
	// codeInternal is JSON-RPC's internal error: the engine could not do
	// it.
	codeInternal = -32603
)

// maxReadFile bounds the file fs/read_text_file reads: it is answered
// whole, in one message.
const maxReadFile = 16 << 20

// errNotRegular is a read of what is not a plain file (a device such as
// /dev/zero, a FIFO, a folder).
var errNotRegular = errors.New("not a regular file")

// readTextFile is fs/read_text_file: the file (an absolute path), from
// line (1 is the first) and at most limit lines when they are given. A
// file that is not there is codeResourceNotFound; the session goes on.
// Only a regular file of at most maxReadFile is read, and off the
// connection's goroutine: a slow disk never holds the agent's other
// messages.
func (s *session) readTextFile(req *jsonrpc.Request) {
	var r protocol.ReadTextFileRequest
	if err := json.Unmarshal(req.Params, &r); err != nil {
		_ = req.Fail(jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	if !filepath.IsAbs(r.Path) {
		_ = req.Fail(jsonrpc.CodeInvalidParams, "path must be absolute: "+r.Path)
		return
	}
	if p := s.Cfg.PlanAgent; p != nil && !p.AllowPath(r.Path, false) {
		s.log.Info("acp: plan agent's read outside its folders turned down", "path", r.Path)
		_ = req.Fail(codeInternal, "not available: outside the plan agent's folders")
		return
	}
	go func() {
		data, err := readRegular(r.Path, maxReadFile)
		if err != nil {
			failFile(req, err)
			return
		}
		_ = req.Reply(protocol.ReadTextFileResponse{Content: lines(string(data), r.Line, r.Limit)})
	}()
}

// readRegular reads path when it is a regular file of at most limit
// bytes. It is checked before it is opened, so a FIFO is never opened
// (that would wait for a writer), and again once open.
func readRegular(path string, limit int64) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", path, errNotRegular)
	}
	f, err := os.Open(path) //nolint:gosec // G304: the agent's own read, checked by the session's rules
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if open, err := f.Stat(); err != nil || !open.Mode().IsRegular() || !os.SameFile(fi, open) {
		return nil, fmt.Errorf("%s: %w", path, errNotRegular)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: larger than %d bytes", path, limit)
	}
	return data, nil
}

// lines is text from line (1-based; nil or below 1 is the first) and at
// most limit lines (nil: to the end), each with its line ending.
func lines(text string, line, limit *int64) string {
	from := int64(1)
	if line != nil && *line > 1 {
		from = *line
	}
	if from == 1 && limit == nil {
		return text
	}
	all := strings.SplitAfter(text, "\n")
	if all[len(all)-1] == "" {
		all = all[:len(all)-1]
	}
	if from > int64(len(all)) {
		return ""
	}
	all = all[from-1:]
	if limit != nil && *limit >= 0 && *limit < int64(len(all)) {
		all = all[:*limit]
	}
	return strings.Join(all, "")
}

// writeTextFile is fs/write_text_file: the file (an absolute path) is
// written, its folder made when missing, and the chat shows it changed
// (EvFilesModified). Plan mode turns it down.
func (s *session) writeTextFile(req *jsonrpc.Request) {
	var r protocol.WriteTextFileRequest
	if err := json.Unmarshal(req.Params, &r); err != nil {
		_ = req.Fail(jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	if !filepath.IsAbs(r.Path) {
		_ = req.Fail(jsonrpc.CodeInvalidParams, "path must be absolute: "+r.Path)
		return
	}
	if s.PermissionMode() == koewire.PermissionModePlan {
		s.log.Info("acp: write turned down in plan mode", "path", r.Path)
		_ = req.Fail(codeInternal, "plan mode: files cannot be written")
		return
	}
	if p := s.Cfg.PlanAgent; p != nil && !p.AllowPath(r.Path, true) {
		s.log.Info("acp: plan agent's write outside its worktree turned down", "path", r.Path)
		_ = req.Fail(codeInternal, "not available: outside the plan agent's worktree")
		return
	}
	status := "modified"
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(r.Path); err == nil {
		mode = fi.Mode().Perm()
	} else {
		status = "added"
	}
	testguard.Write(r.Path)
	if err := os.MkdirAll(filepath.Dir(r.Path), 0o755); err != nil { //nolint:gosec // G301: a folder of the user's project, made as the agent's own tools would (the umask applies)
		failFile(req, err)
		return
	}
	if err := os.WriteFile(r.Path, []byte(r.Content), mode); err != nil {
		failFile(req, err)
		return
	}
	_ = req.Reply(protocol.WriteTextFileResponse{})
	s.Emit(provider.Event{Kind: provider.EvFilesModified, AgentSessionID: s.AgentSessionID(),
		Files: []koewire.FileChange{{Path: provider.RelPath(s.Cfg.Cwd, r.Path), Status: status}}})
}

// failFile answers a file request that failed with err.
func failFile(req *jsonrpc.Request, err error) {
	code := int64(codeInternal)
	if errors.Is(err, fs.ErrNotExist) {
		code = codeResourceNotFound
	}
	_ = req.Fail(code, err.Error())
}
