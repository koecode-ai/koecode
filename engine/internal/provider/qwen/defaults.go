// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"koecode.ai/engine/internal/provider/agentkit"
)

// settingsVar names Qwen Code's System settings file, whose folder holds
// the machine's system defaults file when defaultsVar names none.
const settingsVar = "QWEN_CODE_SYSTEM_SETTINGS_PATH"

// platformDefaults is the machine's system defaults file when neither
// variable names one: system-defaults.json beside the platform's System
// settings file (Qwen Code 0.29.9's getSystemDefaultsPath).
var platformDefaults = map[string]string{
	"darwin":  "/Library/Application Support/QwenCode/" + defaultsFile,
	"windows": `C:\ProgramData\qwen-code\` + defaultsFile,
}

// otherDefaults is platformDefaults on every other system.
const otherDefaults = "/etc/qwen-code/" + defaultsFile

// ErrMachineDefaults is the error of a session whose machine has a system
// defaults file the engine cannot read: its launch fails rather than drop
// what the administrator set, and the session goes through ACP.
var ErrMachineDefaults = errors.New("qwen: the machine's system defaults file cannot be read")

// machineDefaultsPath is the system defaults file Qwen Code reads on this
// machine without the engine, as getenv and goos tell: the one
// defaultsVar names, else system-defaults.json beside the System settings
// file settingsVar names, else beside the platform's.
func machineDefaultsPath(getenv func(string) string, goos string) string {
	if p := getenv(defaultsVar); p != "" {
		return p
	}
	if p := getenv(settingsVar); p != "" {
		return filepath.Join(filepath.Dir(p), defaultsFile)
	}
	if p, ok := platformDefaults[goos]; ok {
		return p
	}
	return otherDefaults
}

// sessionGetenv reads a variable as the CLI would get it: the session's
// own (env, a later value winning), else the engine's (engineGetenv).
func sessionGetenv(env []string) func(string) string {
	return func(name string) string {
		for i := len(env) - 1; i >= 0; i-- {
			if k, v, ok := strings.Cut(env[i], "="); ok && k == name {
				return v
			}
		}
		return engineGetenv(name)
	}
}

// engineGetenv is the engine's own value of the two variables that place
// the machine's defaults file, defaultsVar and settingsVar, and "" for any
// other: each is read by its constant name, so the agent token rule can
// tell neither is a token.
func engineGetenv(name string) string {
	switch name {
	case defaultsVar:
		return os.Getenv(defaultsVar)
	case settingsVar:
		return os.Getenv(settingsVar)
	}
	return ""
}

// readMachineDefaults is the machine's system defaults file at path: nil
// when there is none, ErrMachineDefaults when it cannot be read.
func readMachineDefaults(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrMachineDefaults, path, err)
	}
	return data, nil
}

// SystemDefaultsJSON is the system defaults file of a session whose hooks
// POST to url, whose environment adds env to the engine's: the machine's
// own (machineDefaultsPath) with the engine's hooks added (defaultsJSON).
// A machine file that cannot be read, or is not a settings object, fails
// it (ErrMachineDefaults). The System settings file is never touched: it
// stays above the defaults.
func SystemDefaultsJSON(url string, env []string) ([]byte, error) {
	path := machineDefaultsPath(sessionGetenv(env), runtime.GOOS)
	machine, err := readMachineDefaults(path)
	if err != nil {
		return nil, err
	}
	out, err := defaultsJSON(url, machine)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrMachineDefaults, path, err)
	}
	return out, nil
}

// defaultsJSON is machine (nil: none) with the engine's hooks for url: an
// HTTP hook per event of the profile's table, 5 s each, added after the
// machine's own hooks of that event. Every other setting of the machine's,
// and its hooks' own settings (enabled, disabled…), are kept as they are.
func defaultsJSON(url string, machine []byte) ([]byte, error) {
	hooks, err := qwenProfile().HookSettings(url, agentkit.Version(""))
	if err != nil {
		return nil, err
	}
	settings := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(machine)) > 0 {
		if err := json.Unmarshal(machine, &settings); err != nil || settings == nil {
			return nil, fmt.Errorf("not a settings object: %v", err)
		}
	}
	own := map[string]json.RawMessage{}
	if raw, ok := settings["hooks"]; ok && string(raw) != "null" {
		if err := json.Unmarshal(raw, &own); err != nil || own == nil {
			return nil, fmt.Errorf("its hooks are not an object: %v", err)
		}
	}
	for name, matchers := range hooks {
		var list []json.RawMessage
		if raw, ok := own[name]; ok && string(raw) != "null" {
			if err := json.Unmarshal(raw, &list); err != nil {
				return nil, fmt.Errorf("its %s hooks are not a list: %w", name, err)
			}
		}
		for _, m := range matchers {
			b, err := json.Marshal(m)
			if err != nil {
				return nil, err
			}
			list = append(list, b)
		}
		if own[name], err = json.Marshal(list); err != nil {
			return nil, err
		}
	}
	if settings["hooks"], err = json.Marshal(own); err != nil {
		return nil, err
	}
	return json.MarshalIndent(settings, "", "  ")
}
