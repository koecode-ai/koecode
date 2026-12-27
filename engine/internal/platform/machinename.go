// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"strings"
)

// MachineName is the machine's friendly name, the one its owner sees:
// macOS's Computer Name («MacBook Pro 16»), Linux's pretty hostname, else
// the host name, and Windows' computer name; without «.local» nor a
// domain. "" when none can be read.
func MachineName() string {
	if n := CleanMachineName(friendlyName()); n != "" {
		return n
	}
	h, _ := os.Hostname()
	return CleanMachineName(h)
}

// CleanMachineName is name without «.local» nor a domain
// («MacBook-Pro-16.local» → «MacBook-Pro-16», «build.example.com» →
// «build»): a name with spaces is a friendly one, whose dots are its own
// («Mac 2.0»), so only «.local» goes.
func CleanMachineName(name string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	if len(name) >= len(".local") && strings.EqualFold(name[len(name)-len(".local"):], ".local") {
		name = name[:len(name)-len(".local")]
	}
	if !strings.ContainsAny(name, " \t") {
		if i := strings.IndexByte(name, '.'); i > 0 {
			name = name[:i]
		}
	}
	return strings.TrimSpace(name)
}

// prettyHostname is PRETTY_HOSTNAME of a machine-info file (systemd's
// /etc/machine-info, which hostnamectl --pretty reads): its value
// unquoted, "" when it has none.
func prettyHostname(machineInfo string) string {
	for _, line := range strings.Split(machineInfo, "\n") {
		v, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_HOSTNAME=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		return strings.ReplaceAll(v, `\"`, `"`)
	}
	return ""
}
