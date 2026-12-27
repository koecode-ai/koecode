// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package mcp is `koecode mcp`: the `koecode` MCP server a session's agent
// (Claude Code) starts over stdio. It lists the catalogue
// (internal/mcp/catalog) its role sees and hands each tool call to the engine
// with mcp.call, over the engine's local Unix socket and nothing else.
//
// It says nothing of who calls: the engine finds the session or the plan
// agent by the ancestry of this process and checks the tool against the role it finds. The role this
// server is given (KOECODE_SESSION_ROLE) only filters what it lists and lets
// through; it grants nothing. A process that belongs to no session is
// refused, and the tool answers so.
//
// A tool's failure is always an MCP result with isError; the server never
// stops for one. When the engine is not there the call fails and the next one
// connects again.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/wire/koewire"
)

// Engine runs a tool of the catalogue in the engine (mcp.call).
type Engine interface {
	Call(ctx context.Context, tool string, args map[string]any) (*koewire.McpCallResult, error)
}

// Options configure Serve.
type Options struct {
	// Engine runs the tools.
	Engine Engine
	// Version goes in serverInfo.
	Version string
	// Role filters tools/list and tools/call (catalog.ForRole). The zero
	// value is standard.
	Role catalog.Role
	// AskUser lists and lets through catalog.AskUserTool (the engine set
	// catalog.AskUserEnv for the session).
	AskUser bool
	// Log gets what the server does (discarded when nil). Standard output is
	// the protocol: never log there.
	Log *slog.Logger
}

// The MCP protocol versions this server speaks, the newest last. A client
// asking for another gets the newest.
var protocolVersions = []string{"2024-11-05", "2025-03-26", "2025-06-18"}

// JSON-RPC 2.0 error codes.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// content is one block of a tools/call result.
type content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type callResult struct {
	Content []content `json:"content"`
	IsError bool      `json:"isError,omitempty"`
}

// server is one Serve: the writer and the calls in flight.
type server struct {
	o   Options
	log *slog.Logger

	wmu sync.Mutex
	enc *json.Encoder

	mu       sync.Mutex
	inflight map[string]context.CancelFunc
	wg       sync.WaitGroup
}

// Serve speaks MCP (JSON-RPC 2.0, one message per line) on in and out until
// in ends or ctx is done. Tool calls run concurrently; their answers go out
// as they finish.
func Serve(ctx context.Context, in io.Reader, out io.Writer, o Options) error {
	s := &server{o: o, log: o.Log, enc: json.NewEncoder(out), inflight: map[string]context.CancelFunc{}}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.enc.SetEscapeHTML(false)
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		s.wg.Wait()
	}()

	lines := make(chan []byte)
	readErr := make(chan error, 1)
	go func() {
		r := bufio.NewReaderSize(in, 64*1024)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
				select {
				case lines <- line:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				readErr <- err
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-readErr:
			// The client stopped writing: the calls in flight still answer.
			s.wg.Wait()
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		case line := <-lines:
			s.message(ctx, line)
		}
	}
}

// message handles one line of the client.
func (s *server) message(ctx context.Context, line []byte) {
	if len(bytes.TrimSpace(line)) == 0 {
		return
	}
	var r request
	if err := json.Unmarshal(line, &r); err != nil {
		s.reply(json.RawMessage("null"), nil, &rpcError{Code: codeParseError, Message: "parse error"})
		return
	}
	notification := len(r.ID) == 0 || string(r.ID) == "null"
	switch r.Method {
	case "initialize":
		s.reply(r.ID, s.initialize(r.Params), nil)
	case "ping":
		s.reply(r.ID, struct{}{}, nil)
	case "tools/list":
		tools := catalog.ForCaller(s.o.Role, s.o.AskUser)
		if tools == nil {
			tools = []catalog.Tool{} // an unknown role lists nothing, not null
		}
		s.reply(r.ID, map[string]any{"tools": tools}, nil)
	case "tools/call":
		s.toolsCall(ctx, r)
	case "notifications/cancelled":
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(r.Params, &p) == nil {
			s.mu.Lock()
			if stop, ok := s.inflight[string(p.RequestID)]; ok {
				stop()
			}
			s.mu.Unlock()
		}
	default:
		if !notification {
			s.reply(r.ID, nil, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + r.Method})
		}
	}
}

func (s *server) initialize(params json.RawMessage) any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	v := protocolVersions[len(protocolVersions)-1]
	if slices.Contains(protocolVersions, p.ProtocolVersion) {
		v = p.ProtocolVersion
	}
	version := s.o.Version
	if version == "" {
		version = "dev"
	}
	return map[string]any{
		"protocolVersion": v,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": catalog.ServerName, "version": version},
		"instructions":    catalog.Instructions,
	}
}

// toolsCall checks the call and runs it in its own goroutine.
func (s *server) toolsCall(ctx context.Context, r request) {
	if len(r.ID) == 0 || string(r.ID) == "null" {
		return // a call without an id cannot be answered
	}
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(r.Params, &p); err != nil || p.Name == "" {
		s.reply(r.ID, nil, &rpcError{Code: codeInvalidParams, Message: "tools/call needs a tool name"})
		return
	}
	tool, ok := catalog.LookupForRole(s.o.Role, p.Name)
	if !ok || p.Name == catalog.AskUserTool && !s.o.AskUser {
		s.reply(r.ID, failure(catalog.NotAvailable(p.Name)), nil)
		return
	}
	if p.Arguments == nil {
		p.Arguments = map[string]any{}
	}
	if err := tool.CheckArguments(p.Arguments); err != nil {
		s.reply(r.ID, failure(err.Error()), nil)
		return
	}
	callCtx, stop := context.WithCancel(ctx)
	key := string(r.ID)
	s.mu.Lock()
	s.inflight[key] = stop
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.inflight, key)
			s.mu.Unlock()
			stop()
		}()
		s.reply(r.ID, s.run(callCtx, tool.Name, p.Arguments), nil)
	}()
}

// run calls the engine and turns its answer, or its failure, into a
// tools/call result.
func (s *server) run(ctx context.Context, tool string, args map[string]any) callResult {
	res, err := s.o.Engine.Call(ctx, tool, args)
	if err != nil {
		s.log.Info("koecode tool failed", "tool", tool, "err", err)
		return failure(ErrorText(tool, err))
	}
	out := callResult{IsError: res.IsError != nil && *res.IsError}
	for _, c := range res.Content {
		switch c.Type {
		case koewire.McpContentTypeImage:
			out.Content = append(out.Content, content{Type: "image", Data: deref(c.Data), MimeType: deref(c.MimeType)})
		default:
			out.Content = append(out.Content, content{Type: "text", Text: deref(c.Text)})
		}
	}
	if out.Content == nil {
		out.Content = []content{}
	}
	return out
}

func (s *server) reply(id json.RawMessage, result any, e *rpcError) {
	resp := response{JSONRPC: "2.0", ID: id, Result: result, Error: e}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if err := s.enc.Encode(resp); err != nil {
		s.log.Info("cannot write to the MCP client", "err", err)
	}
}

func failure(text string) callResult {
	return callResult{Content: []content{{Type: "text", Text: text}}, IsError: true}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ErrorText is what the agent reads when a call did not get a result from
// the engine.
func ErrorText(tool string, err error) string {
	var re *koewire.RPCError
	switch {
	case errors.As(err, &re) && re.Code == koewire.RPCErrorCodeUnauthorized:
		return NotInSession
	case errors.As(err, &re) && re.Code == koewire.RPCErrorCodeInvalidParams:
		return re.Message
	case errors.As(err, &re):
		return fmt.Sprintf("Tool '%s' failed: %s", tool, re.Message)
	}
	var de *DialError
	switch {
	case errors.As(err, &de):
		return fmt.Sprintf("Tool '%s' failed: the KoeCode engine is not running or cannot be reached (%v). Try again once it is running.", tool, de.Err)
	case errors.Is(err, context.Canceled):
		return fmt.Sprintf("Tool '%s' was cancelled.", tool)
	}
	return fmt.Sprintf("Tool '%s' failed: the connection to the KoeCode engine ended before it answered (%v).", tool, err)
}

// NotInSession is what a process outside every session of the engine reads.
const NotInSession = "The koecode tools can only be used inside a KoeCode session: this process does not belong to any session of the KoeCode engine, so nothing was done."
