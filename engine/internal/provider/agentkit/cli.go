// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testguard"
)

// LookupTimeout bounds the login shell that finds a CLI.
const LookupTimeout = 10 * time.Second

// CLI finds an agent's CLI: Name is a path, or a name looked up in the
// login shell's PATH (as the user's terminal would), else in the engine's,
// else where its installer puts it (term.Find); Shell is the login shell,
// empty the user's. What is found on a PATH is kept for the CLI's life. A
// miss is not, so a CLI installed later is found, nor is one in its
// installer's folder, which gives way to one that appears on the PATH.
type CLI struct {
	Name  string
	Shell string
	// NotFound is the error of a CLI that cannot be found.
	NotFound error

	mu       sync.Mutex
	resolved string
}

// Path is the CLI's absolute path, or NotFound.
func (c *CLI) Path(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.resolved != "" {
		return c.resolved, nil
	}
	if platform.HasDir(c.Name) {
		testguard.Program(c.Name)
		if !platform.IsExecutable(c.Name) {
			return "", c.NotFound
		}
		c.resolved = c.Name
		return c.Name, nil
	}
	shell := c.Shell
	if shell == "" {
		shell = platform.UserShell()
	}
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	found := term.Find(ctx, shell, c.Name, nil)
	if found.Exe == "" {
		return "", c.NotFound
	}
	if !found.Installer {
		c.resolved = found.Exe
	}
	return found.Exe, nil
}
