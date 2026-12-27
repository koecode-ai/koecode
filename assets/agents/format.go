// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package agenticons reads the common source of the agents' icons (icons/: one SVG per catalog id, the generic one
// and attributions.json), validates it against the one common format, and generates from it the resources of every
// platform: the Apple asset catalog, the Android drawables and the desktop images. The apps draw those resources as
// they are, without a clip or a corner radius of their own, so the format below is the only place where the shape
// of an agent icon is defined.
package agenticons

import (
	"strconv"
	"strings"
)

// The common format of every icon. Each variant is a rounded square tile that fills the whole canvas, followed by
// the brand, which stays inside the safe zone.
const (
	// Canvas is the side of the square canvas: every SVG has viewBox="0 0 Canvas Canvas".
	Canvas = 64
	// TileRadius is the corner radius of the tile (about 0.22 of the side).
	TileRadius = 14
	// SafeMin and SafeMax bound the safe zone of the brand on both axes: a margin of 10 on every side.
	SafeMin = 10
	SafeMax = Canvas - 10
)

// GenericID is the reserved id of the generic icon, the one of every id without an icon of its own. No catalog
// agent may use it as its id.
const GenericID = "generic"

// AttributionsFile is the name of the attributions file inside the source folder.
const AttributionsFile = "attributions.json"

// Platform is one of the platforms the generator writes resources for.
type Platform string

const (
	Apple   Platform = "apple"
	Android Platform = "android"
	Desktop Platform = "desktop"
)

// Platforms lists every platform, in a fixed order.
var Platforms = []Platform{Apple, Android, Desktop}

// ParsePlatform returns the platform with that name.
func ParsePlatform(name string) (Platform, bool) {
	for _, p := range Platforms {
		if string(p) == name {
			return p, true
		}
	}
	return "", false
}

// AndroidResourceName is the deterministic translation of an id to an Android resource name, which only admits
// [a-z0-9_]: lower case, and every other character replaced by an underscore, after the agent_icon_ prefix. The
// app looks the drawable up through the generated table, so it never repeats this translation.
func AndroidResourceName(id string) string {
	var b strings.Builder
	b.WriteString("agent_icon_")
	for _, r := range strings.ToLower(id) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// tilePathData is the outline of the tile as path data, for the platforms that have no rounded rectangle element.
func tilePathData() string {
	c, r := num(Canvas), num(TileRadius)
	in := num(Canvas - TileRadius)
	return "M" + r + " 0H" + in + "A" + r + " " + r + " 0 0 1 " + c + " " + r +
		"V" + in + "A" + r + " " + r + " 0 0 1 " + in + " " + c +
		"H" + r + "A" + r + " " + r + " 0 0 1 0 " + in +
		"V" + r + "A" + r + " " + r + " 0 0 1 " + r + " 0Z"
}

// num formats a number with the shortest exact representation, so the output is deterministic.
func num(v float64) string {
	if v == 0 {
		return "0" // also -0
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}
