// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// An agent the canary records is installed in a folder of its own, never
// globally and never in the account's home: an npm package with npm's
// --prefix, Grok with xAI's installer, with that folder as its home.

// latestRecorded is the latest release of a recorded agent where it is
// installed from: its npm package's latest dist-tag, or the stable
// channel of xAI's installer for Grok.
func (n *network) latestRecorded(ctx context.Context, a recordedAgent) (string, error) {
	if a.npm != "" {
		p, err := n.npmLatest(ctx, a.npm)
		return p.Version, err
	}
	b, err := n.get(ctx, n.grok+"/stable")
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(b))
	if !versionRE.MatchString(v) {
		return "", fmt.Errorf("%s/stable: no version: %q", n.grok, truncate(v, 100))
	}
	return v, nil
}

// runner runs a program in dir with env (nil: this process's) and is its
// output, stdout and stderr together (execRun; a fake in the tests).
type runner func(ctx context.Context, dir string, env []string, name string, args ...string) (string, error)

// execRun is the runner of the programs of the machine.
func execRun(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env = dir, env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

// install installs version of the agent in dir, a folder of the caller's
// that it removes, and returns the agent's binary there.
func install(ctx context.Context, n *network, run runner, a recordedAgent, version, dir string) (string, error) {
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", err
	}
	// Whatever the installer writes for the user (npm's cache, Grok's
	// settings and its shell's files) goes in this home.
	env := append(withoutEnv(os.Environ(), "HOME", "SHELL", "npm_config_cache", "npm_config_userconfig", "npm_config_prefix", "GROK_BIN_DIR"),
		"HOME="+home, "SHELL=/bin/sh")
	if a.npm != "" {
		_, err := run(ctx, dir, env, "npm", "install", "--prefix", dir, "--no-save", "--no-audit", "--no-fund", "--loglevel=error",
			"--cache", filepath.Join(dir, "npm-cache"), a.npm+"@"+version)
		if err != nil {
			return "", fmt.Errorf("npm install %s@%s: %w", a.npm, version, err)
		}
		return filepath.Join(dir, "node_modules", ".bin", a.command()), nil
	}
	script, err := n.get(ctx, n.grok+"/install.sh")
	if err != nil {
		return "", fmt.Errorf("xAI's installer: %w", err)
	}
	path := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(path, script, 0o600); err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "bin")
	// Only the system's folders on the PATH: the installer links grok into
	// a folder of the PATH it can write to, and there is none of ours.
	env = append(withoutEnv(env, "PATH"), "GROK_BIN_DIR="+bin, "PATH=/usr/bin:/bin")
	if _, err := run(ctx, dir, env, "bash", path, version); err != nil {
		return "", fmt.Errorf("xAI's installer %s: %w", version, err)
	}
	return filepath.Join(bin, a.command()), nil
}

// command is the agent's command, as its package or installer names it.
func (a recordedAgent) command() string { return a.id }

// withoutEnv is env without the variables names.
func withoutEnv(env []string, names ...string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		keep := true
		for _, n := range names {
			if name == n {
				keep = false
			}
		}
		if keep {
			out = append(out, kv)
		}
	}
	return out
}

// errNoVersion is a version the canary was given that is no version.
var errNoVersion = errors.New("no version")

// versionRE is a release's version: numbers, maybe a prerelease.
var versionRE = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)
