// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "strings"

// ReplaceEnv is env with set ("NAME=value" each) in place of every variable
// of those names, as the system compares them (EnvKey: on Windows Path is
// PATH): each name once, set's last value for it.
func ReplaceEnv(env []string, set ...string) []string {
	if len(set) == 0 {
		return env
	}
	key := func(kv string) string {
		k, _, _ := strings.Cut(kv, "=")
		return EnvKey(k)
	}
	last := map[string]string{}
	for _, kv := range set {
		last[key(kv)] = kv
	}
	out := make([]string, 0, len(env)+len(last))
	for _, kv := range env {
		if last[key(kv)] == "" {
			out = append(out, kv)
		}
	}
	for _, kv := range set {
		if k := key(kv); last[k] == kv {
			out = append(out, kv)
			delete(last, k)
		}
	}
	return out
}

// EnvValue is the value of the variable name in env, the names compared as
// the system compares them (EnvKey); "" when it is not there. The last one
// counts.
func EnvValue(env []string, name string) string {
	key := EnvKey(name)
	for i := len(env) - 1; i >= 0; i-- {
		k, v, ok := strings.Cut(env[i], "=")
		// A name may start with "=" on Windows (=C:, a drive's folder).
		if ok && k != "" && EnvKey(k) == key {
			return v
		}
	}
	return ""
}
