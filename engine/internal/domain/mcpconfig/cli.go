// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// DefaultExecutable is the CLI run when CLI.Executable is empty; the login
// shell finds it, as it does for the sessions.
const DefaultExecutable = "claude"

// cliTimeout bounds one `claude mcp` command and the login shell's lookup.
const cliTimeout = time.Minute

// CLI runs `claude mcp add-json` and `claude mcp remove`, so the definitions
// are written exactly as from a terminal: with HOME set to Home and the
// folder as working directory (local scope is keyed by it, project scope
// writes its .mcp.json).
//
// Neither the arguments (they hold the definition) nor the CLI's output (it
// may echo one) are ever logged. A CLI that cannot be run or that fails is
// an *rpc.Error unavailable with the CLI's English text.
type CLI struct {
	// Executable is the CLI's path; empty is DefaultExecutable. A name
	// without "/" is looked up in the login shell's PATH.
	Executable string
	// Home is HOME for the CLI: where it finds ~/.claude.json.
	Home string
	// Shell is the login shell for the lookup; empty is the user's.
	Shell string

	mu       sync.Mutex
	resolved string
}

// cliFailure is a CLI that ran and exited with an error; text is what it
// printed.
type cliFailure struct {
	args []string
	text string
}

func (e *cliFailure) rpcError() *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeUnavailable, e.message(), texts.McpClaudeFailed())
}

func (e *cliFailure) message() string {
	cmd := "claude " + strings.Join(e.args[:min(2, len(e.args))], " ")
	if e.text == "" {
		return cmd + " failed"
	}
	return cmd + " failed: " + e.text
}

// Add writes name with def in scope (claude mcp add-json -s <scope>), run in
// folder. The CLI refuses a name the scope already has.
func (c *CLI) Add(ctx context.Context, name string, def koewire.McpServerDefinition, scope koewire.McpServerOrigin, folder string) error {
	data, err := DefinitionJSON(def)
	if err != nil {
		return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "definition of %s cannot be written as JSON: %v", name, err)
	}
	return c.run(ctx, folder, "mcp", "add-json", "-s", string(scope), name, string(data))
}

// Remove deletes name from scope (claude mcp remove -s <scope>), run in
// folder; removed is false when the scope had no server of that name.
func (c *CLI) Remove(ctx context.Context, name string, scope koewire.McpServerOrigin, folder string) (removed bool, err error) {
	failure, err := c.exec(ctx, folder, "mcp", "remove", "-s", string(scope), name)
	switch {
	case err != nil:
		return false, err
	case failure == nil:
		return true, nil
	case strings.Contains(failure.text, "No MCP server named"):
		return false, nil
	}
	return false, failure.rpcError()
}

// Replace writes def as name in scope over old, the definition that was
// named oldName (nil when there is none): the CLI refuses to add over an
// existing name, so it is remove and add. When the add fails, old is put
// back.
func (c *CLI) Replace(ctx context.Context, name string, old *koewire.McpServerDefinition, oldName string, def koewire.McpServerDefinition, scope koewire.McpServerOrigin, folder string) error {
	if oldName == "" {
		oldName = name
	}
	if old != nil {
		if _, err := c.Remove(ctx, oldName, scope, folder); err != nil {
			return err
		}
	}
	if err := c.Add(ctx, name, def, scope, folder); err != nil {
		if old != nil {
			_ = c.Add(ctx, oldName, *old, scope, folder)
		}
		return err
	}
	return nil
}

// run runs the CLI with args in folder; a failure is unavailable with the
// CLI's text.
func (c *CLI) run(ctx context.Context, folder string, args ...string) error {
	failure, err := c.exec(ctx, folder, args...)
	if err != nil {
		return err
	}
	if failure != nil {
		return failure.rpcError()
	}
	return nil
}

// exec runs the CLI with args in folder: failure when it ran and exited with
// an error, err (unavailable) when it could not be run or did not finish.
func (c *CLI) exec(ctx context.Context, folder string, args ...string) (failure *cliFailure, err error) {
	exe, err := c.executable(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, cliTimeout)
	defer cancel()
	// As the engine runs a program it found (term.Run): on Windows an npm
	// shim is the program it stands for, never cmd.exe, which would parse
	// the definition's quotes, & and % again. Its environment is the one
	// rule of such a CLI (term.CLIEnv), the shell started as for the lookup.
	var out bytes.Buffer
	env := term.CLIEnv(ctx, c.shell(), exe, c.baseEnv(), c.home()...)
	// In the folder as the engine names it (folderkey.Resolved), whose
	// entry the CLI writes: on Windows it keys a folder by the spelling it
	// was started in.
	err = term.Run(ctx, term.Spec{Path: exe, Args: args, Dir: folderkey.Resolved(folder), Env: env}, &out, &out)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil, nil
	case errors.As(err, &exit) && ctx.Err() == nil:
		return &cliFailure{args: args, text: strings.TrimSpace(out.String())}, nil
	case ctx.Err() != nil:
		return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, "claude command timed out", texts.McpClaudeFailed())
	}
	return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, "claude command could not be run", texts.McpClaudeMissing())
}

// home is HOME set to Home, nothing when Home is empty.
func (c *CLI) home() []string {
	if c.Home == "" {
		return nil
	}
	return []string{"HOME=" + c.Home}
}

// baseEnv is what the login shell starts with: the engine's environment
// with HOME set to Home, so the shell reads that home's profile.
func (c *CLI) baseEnv() []string {
	return platform.ReplaceEnv(os.Environ(), c.home()...)
}

// shell is the login shell: Shell, else the user's.
func (c *CLI) shell() string {
	if c.Shell != "" {
		return c.Shell
	}
	return platform.UserShell()
}

// executable is the CLI's path. A path (platform.HasDir) is used as is; a
// bare name is looked up in the login shell (term.LookPath), kept only when
// found there, so installing the CLI later works.
func (c *CLI) executable(ctx context.Context) (string, error) {
	name := c.Executable
	if name == "" {
		name = DefaultExecutable
	}
	if platform.HasDir(name) {
		return name, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.resolved != "" {
		return c.resolved, nil
	}
	ctx, cancel := context.WithTimeout(ctx, cliTimeout)
	defer cancel()
	found, loginPath := term.LookPath(ctx, c.shell(), name, c.baseEnv())
	if loginPath != "" {
		c.resolved = found
	}
	if found != "" {
		return found, nil
	}
	return "", rpc.Fail(koewire.RPCErrorCodeUnavailable, "claude command not found", texts.McpClaudeMissing())
}

// DefinitionJSON is def as `claude mcp add-json` takes it: the keys of Extra,
// type, then command and args (and env when it has any) for stdio, or url
// (and headers when it has any) for http and sse. Compact, keys sorted.
func DefinitionJSON(def koewire.McpServerDefinition) ([]byte, error) {
	obj := map[string]any{}
	for k, v := range def.Extra {
		obj[k] = v
	}
	obj["type"] = string(def.Type)
	switch def.Type {
	case koewire.McpTransportHTTP, koewire.McpTransportSse:
		url := ""
		if def.URL != nil {
			url = *def.URL
		}
		obj["url"] = url
		if headers := nonEmptyKeys(def.Headers); len(headers) > 0 {
			obj["headers"] = headers
		}
	default:
		command := ""
		if def.Command != nil {
			command = *def.Command
		}
		obj["command"] = command
		args := def.Args
		if args == nil {
			args = []string{}
		}
		obj["args"] = args
		if env := nonEmptyKeys(def.Env); len(env) > 0 {
			obj["env"] = env
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(obj); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func nonEmptyKeys(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if k != "" {
			out[k] = v
		}
	}
	return out
}
