// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
)

// The models offered in the plans' model pickers, asked to the installed
// Claude Code itself so new models show up without updating the engine. There
// is no `claude model list`: the list comes in the answer to the control
// protocol's `initialize` request (what the Agent SDK uses; the protocol is
// marked alpha), so the last answer is kept in the engine's data folder and
// the main aliases are the fallback.

// ModelOption is a model the user's Claude Code accepts for --model.
type ModelOption struct {
	Value         string  `json:"value"`
	DisplayName   string  `json:"displayName"`
	Description   *string `json:"description,omitempty"`
	ResolvedModel *string `json:"resolvedModel,omitempty"`
}

// FallbackModels are the models offered while Claude Code never listed
// its own.
func FallbackModels() []ModelOption {
	return []ModelOption{
		{Value: "fable", DisplayName: "Fable"},
		{Value: "opus", DisplayName: "Opus"},
		{Value: "sonnet", DisplayName: "Sonnet"},
		{Value: "haiku", DisplayName: "Haiku"},
	}
}

// DefaultModelQueryTimeout is how long the CLI has to answer initialize.
const DefaultModelQueryTimeout = 30 * time.Second

// modelsRequestID is the request_id of the initialize request.
const modelsRequestID = "koecode-models"

// ModelCatalogOptions configure a ModelCatalog.
type ModelCatalogOptions struct {
	// Executable is the CLI; empty is DefaultExecutable, found by the
	// login shell. Tests point it at fakeclaude.
	Executable string
	// Shell is the login shell; empty is the user's.
	Shell string
	// Env is added to the CLI's environment.
	Env []string
	// File keeps the last list Claude Code gave (<data>/plans/models.json);
	// "" keeps nothing.
	File string
	// Timeout bounds one query; DefaultModelQueryTimeout when zero.
	Timeout time.Duration
	// OnChange is called, on the catalog's goroutine, when a query changed
	// the list.
	OnChange func()
	// Logger (discarded when nil).
	Logger *slog.Logger
}

// ModelCatalog is the list of models of the plans' pickers. It is safe for
// concurrent use.
type ModelCatalog struct {
	opts ModelCatalogOptions
	log  *slog.Logger

	mu        sync.Mutex
	models    []ModelOption
	refreshed bool // a query was started since the engine started
	running   bool // a query is running
	again     bool // Refresh was called while one ran
	idle      *sync.Cond
}

// NewModelCatalog is the catalog with the list kept in opts.File, or the
// fallback when there is none.
func NewModelCatalog(opts ModelCatalogOptions) *ModelCatalog {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultModelQueryTimeout
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	c := &ModelCatalog{opts: opts, log: log, models: FallbackModels()}
	c.idle = sync.NewCond(&c.mu)
	if opts.File != "" {
		if b, err := os.ReadFile(opts.File); err == nil {
			var kept []ModelOption
			if json.Unmarshal(b, &kept) == nil && len(kept) > 0 {
				c.models = kept
			} else {
				log.Warn("model catalog unreadable; the fallback applies", "path", opts.File)
			}
		}
	}
	return c
}

// Models is the list to offer: the last Claude Code gave, else the
// fallback.
func (c *ModelCatalog) Models() []ModelOption {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]ModelOption(nil), c.models...)
}

// RefreshIfNeeded asks Claude Code for its models once per engine start
// (the first Plan tab subscription): the CLI updates itself.
func (c *ModelCatalog) RefreshIfNeeded() {
	c.mu.Lock()
	done := c.refreshed
	c.mu.Unlock()
	if !done {
		c.Refresh()
	}
}

// Refresh asks Claude Code for its models again, in the background. A
// call while a query runs makes one more query after it.
func (c *ModelCatalog) Refresh() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshed = true
	if c.running {
		c.again = true
		return
	}
	c.running = true
	go c.loop()
}

// Wait returns once no query runs (tests).
func (c *ModelCatalog) Wait() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.running {
		c.idle.Wait()
	}
}

func (c *ModelCatalog) loop() {
	for {
		c.refresh()
		c.mu.Lock()
		if !c.again {
			c.running = false
			c.idle.Broadcast()
			c.mu.Unlock()
			return
		}
		c.again = false
		c.mu.Unlock()
	}
}

// refresh runs one query and keeps its answer.
func (c *ModelCatalog) refresh() {
	ctx, cancel := context.WithTimeout(context.Background(), c.opts.Timeout)
	defer cancel()
	fresh, err := QueryModels(ctx, c.opts.Executable, c.opts.Shell, c.opts.Env)
	if err != nil {
		c.mu.Lock()
		n := len(c.models)
		c.mu.Unlock()
		c.log.Warn("Claude Code did not list its models; keeping the known ones", "known", n, "err", err)
		return
	}
	c.mu.Lock()
	changed := !equalModels(c.models, fresh)
	c.models = fresh
	c.mu.Unlock()
	if c.opts.File != "" {
		if b, err := json.Marshal(fresh); err == nil {
			err = os.MkdirAll(filepath.Dir(c.opts.File), 0o700)
			if err == nil {
				err = platform.WriteFileAtomic(c.opts.File, b)
			}
			if err != nil {
				c.log.Warn("model catalog not saved", "path", c.opts.File, "err", err)
			}
		}
	}
	if changed && c.opts.OnChange != nil {
		c.opts.OnChange()
	}
}

func equalModels(a, b []ModelOption) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// QueryModels starts the CLI in stream-json mode through the login shell,
// sends `initialize` (no prompt, no tokens spent) and stops it as soon as
// the answer arrives. An answer with no model is an error.
func QueryModels(ctx context.Context, executable, shell string, env []string) ([]ModelOption, error) {
	args := []string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--no-session-persistence",
		"--strict-mcp-config",
		// The engine's hook server routes events by session.
		"--settings", `{"disableAllHooks":true}`,
	}
	spec := cliCommand(shell, cliArgv(shell, executable, args), term.AfterProfile{}, os.TempDir(), env)
	cmd, err := spec.Cmd()
	if err != nil {
		return nil, fmt.Errorf("start claude: %w", err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	// Its own tree, with no terminal: the login shell can never prompt,
	// and the whole group dies with it.
	tree, err := platform.StartTree(cmd, platform.TreeSpec{}, nil)
	if err != nil {
		return nil, fmt.Errorf("start claude: %w", err)
	}
	// A stuck CLI is killed, which ends the read below with EOF.
	stop := context.AfterFunc(ctx, tree.Kill)
	defer func() {
		stop()
		_ = stdin.Close()
		tree.Kill()
		_ = cmd.Wait()
	}()

	req := `{"type":"control_request","request_id":"` + modelsRequestID + `","request":{"subtype":"initialize"}}` + "\n"
	if _, err := io.WriteString(stdin, req); err != nil {
		return nil, fmt.Errorf("write initialize: %w", err)
	}
	in := bufio.NewScanner(stdout)
	in.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for in.Scan() {
		if models, ok := parseInitialize(in.Bytes()); ok {
			if len(models) == 0 {
				return nil, errors.New("initialize listed no models")
			}
			return models, nil
		}
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("no initialize answer: %w", ctx.Err())
	}
	if err := in.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("claude ended without answering initialize")
}

// parseInitialize reads the models of a control_response line; ok is false
// for any other line (the login shell may print noise). "default" is left
// out: it is what an unset role already means.
func parseInitialize(line []byte) (models []ModelOption, ok bool) {
	var msg struct {
		Type     string `json:"type"`
		Response struct {
			RequestID string `json:"request_id"`
			Response  struct {
				Models []struct {
					Value         string  `json:"value"`
					DisplayName   string  `json:"displayName"`
					Description   *string `json:"description"`
					ResolvedModel *string `json:"resolvedModel"`
				} `json:"models"`
			} `json:"response"`
		} `json:"response"`
	}
	if json.Unmarshal(bytes.TrimSpace(line), &msg) != nil || msg.Type != "control_response" {
		return nil, false
	}
	if id := msg.Response.RequestID; id != "" && id != modelsRequestID {
		return nil, false
	}
	models = []ModelOption{}
	for _, m := range msg.Response.Response.Models {
		if m.Value == "" || m.Value == "default" {
			continue
		}
		name := m.DisplayName
		if name == "" {
			name = m.Value
		}
		models = append(models, ModelOption{Value: m.Value, DisplayName: name, Description: m.Description, ResolvedModel: m.ResolvedModel})
	}
	return models, true
}
