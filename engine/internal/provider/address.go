// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"strings"
	"unicode"
)

// AddressSeparator joins a session's name and its engine's tag in a native
// address (NativeAddress).
const AddressSeparator = "@"

// EngineTag is the tag that qualifies the native addresses of an engine's
// sessions (NativeAddress): its name made safe for an address (lower case,
// letters, digits and hyphens), «macbook-pro-16». Two engines of a machine
// get different names by default (a dev or test engine's names its data
// folder), so the tag carries no id. "" when the name has nothing safe.
func EngineTag(engineName string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(engineName)) {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}

// legacyTagIDLen is how much of the engine id went in a tag before.
const legacyTagIDLen = 4

// LegacyEngineTag is the tag an engine named engineName with the id
// engineID gave its sessions before the tag lost the id
// («macbook-pro-16-local-9a45»): a session launched then, or a
// conversation that kept its address, still names it so. "" when both are
// empty.
func LegacyEngineTag(engineName, engineID string) string {
	slug := EngineTag(engineName)
	id := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(engineID), "-", ""))
	if len(id) > legacyTagIDLen {
		id = id[:legacyTagIDLen]
	}
	switch {
	case slug == "":
		return id
	case id == "":
		return slug
	}
	return slug + "-" + id
}

// NativeAddress is the address a session goes by in its agent's own
// messaging between sessions (Claude Code's --name, which its SendMessage
// and ListAgents use): the session's name qualified with the engine's tag,
// so a name never reaches a session of another engine of the machine. It
// starts with the name, so it reads well in the agent's own list. The name
// alone when tag is empty.
func NativeAddress(name, tag string) string {
	name = strings.TrimSpace(name)
	if tag == "" || name == "" {
		return name
	}
	return name + AddressSeparator + tag
}
