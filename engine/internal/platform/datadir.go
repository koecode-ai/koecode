// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package platform holds what differs between macOS, Linux and Windows:
// where the engine keeps its data, file permissions and locks, process and
// session checks, the local socket's peer checks, terminals and cgroups.
// Code outside this package asks it instead of testing runtime.GOOS.
package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Permissions of everything the engine writes.
const (
	DirMode  os.FileMode = 0o700
	FileMode os.FileMode = 0o600
)

// Dirs are the engine's data directories. On macOS and Windows, and when
// overridden with --data-dir, both are the same directory.
type Dirs struct {
	// Config holds settings and keys (Linux: $XDG_CONFIG_HOME/koecode).
	Config string
	// State holds the registry, session files, logs and hook settings
	// (Linux: $XDG_STATE_HOME/koecode).
	State string
}

// DefaultDirs returns the data directories for this system. override, when
// not empty, replaces both (the --data-dir flag; tests always set it).
func DefaultDirs(override string) (Dirs, error) {
	home, err := os.UserHomeDir()
	if err != nil && override == "" {
		return Dirs{}, err
	}
	return resolveDirs(runtime.GOOS, override, home, localAppData(), os.Getenv)
}

// resolveDirs is DefaultDirs on goos, with the user's home, the user's
// local application data folder (Windows' FOLDERID_LocalAppData, "" on
// the other systems) and the environment given.
func resolveDirs(goos, override, home, localData string, getenv func(string) string) (Dirs, error) {
	if override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return Dirs{}, err
		}
		return Dirs{Config: abs, State: abs}, nil
	}
	if home == "" {
		return Dirs{}, errors.New("no home directory")
	}
	switch goos {
	case "darwin":
		d := filepath.Join(home, "Library", "Application Support", "KoeCode", "engine")
		return Dirs{Config: d, State: d}, nil
	case "linux":
		return Dirs{
			Config: filepath.Join(xdg(getenv, "XDG_CONFIG_HOME", home, ".config"), "koecode"),
			State:  filepath.Join(xdg(getenv, "XDG_STATE_HOME", home, ".local/state"), "koecode"),
		}, nil
	case "windows":
		// Local, not Roaming: the keys and the mTLS identity must not
		// travel with the user's profile.
		if localData == "" {
			return Dirs{}, errors.New("no local application data folder")
		}
		d := filepath.Join(localData, "KoeCode", "engine")
		return Dirs{Config: d, State: d}, nil
	default:
		return Dirs{}, fmt.Errorf("unsupported system %s", goos)
	}
}

// EnvAppDir names the KoeCode app's data folder the engine imports from
// (its Tasks, Knowledge and autonomy), replacing AppDir's default: the
// tests and the e2e point it at a copy. Its preferences have their own
// variable (appimport.EnvVar).
const EnvAppDir = "KOECODE_APP_DIR"

// AppDir is the KoeCode app's data folder on this system, whose data the
// engine imports once: EnvAppDir when set; else, on macOS,
// ~/Library/Application Support/KoeCode (the parent of the engine's
// folder), unless override (--data-dir) moved the engine's data
// elsewhere. "" when there is none (Linux): nothing to import.
func AppDir(override string) string {
	home, _ := os.UserHomeDir()
	return resolveAppDir(runtime.GOOS, override, home, os.Getenv)
}

func resolveAppDir(goos, override, home string, getenv func(string) string) string {
	if v := getenv(EnvAppDir); v != "" {
		if abs, err := filepath.Abs(v); err == nil {
			return abs
		}
	}
	if goos != "darwin" || override != "" || home == "" {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "KoeCode")
}

// xdg returns an XDG base directory: the variable when it is an absolute
// path (the spec says relative values are ignored), else home/fallback.
func xdg(getenv func(string) string, name, home, fallback string) string {
	if v := getenv(name); v != "" && filepath.IsAbs(v) {
		return v
	}
	return filepath.Join(home, fallback)
}

// Ensure creates both directories private to the user (Secure), and makes
// them private when they already exist open to others.
func (d Dirs) Ensure() error {
	for _, dir := range []string{d.Config, d.State} {
		if err := EnsureDir(dir); err != nil {
			return err
		}
	}
	return nil
}

// EnsureDir creates dir (and its parents) and makes it private to the user
// (Secure).
func EnsureDir(dir string) error {
	if err := os.MkdirAll(dir, DirMode); err != nil {
		return err
	}
	return Secure(dir)
}
