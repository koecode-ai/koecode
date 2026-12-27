// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package loopback is the engine's way to the user's servers on this
// computer's loopback: which host names a loopback literal, which ports a
// paired device may reach (one admission rule, on one shared read of the
// listening sockets), and the tunnels that carry bytes to them. Nothing in
// it is about one use: a web preview, a port forward or any other viewer
// asks the same things.
package loopback

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// IsLiteral reports whether host (without a port, brackets allowed) is one
// of the four loopback literals: "localhost" in any case, "127.0.0.1",
// "::1" or "0.0.0.0". It is a decision on the text, never on DNS: no other
// spelling of loopback (127.0.0.2, ::ffff:127.0.0.1, "localhost.", 127.1)
// counts, so every side that asks gets the same answer.
func IsLiteral(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	switch host {
	case "127.0.0.1", "0.0.0.0", "::1", "[::1]":
		return true
	}
	return false
}

// IsLiteralURL reports whether raw is a URL whose host is a loopback
// literal.
func IsLiteralURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	return IsLiteral(u.Hostname())
}

// The ways a tunnel's target can be refused before any port is looked at.
var (
	// ErrMalformed is a target that is not host:port with a port from 1
	// to 65535 (a path, an absolute URL, no port, port 0).
	ErrMalformed = errors.New("malformed target")
	// ErrNotLoopback is a well-formed target whose host is not a loopback
	// literal.
	ErrNotLoopback = errors.New("target is not a loopback literal")
)

// ParseTarget reads a CONNECT target ("localhost:5173", "[::1]:5173") and
// returns its port. The host only has to be a loopback literal: the
// engine chooses itself which of ::1 and 127.0.0.1 it dials.
func ParseTarget(target string) (int, error) {
	if target == "" || strings.ContainsAny(target, "/?#@ \t") {
		return 0, ErrMalformed
	}
	host, portText, err := net.SplitHostPort(target)
	if err != nil || host == "" {
		return 0, ErrMalformed
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 || portText != strconv.Itoa(port) {
		return 0, ErrMalformed
	}
	// SplitHostPort took the brackets off: only "::1" may have worn them,
	// and "[::1]" without a port is not a target.
	if strings.HasPrefix(target, "[") != strings.Contains(host, ":") {
		return 0, ErrNotLoopback
	}
	if !IsLiteral(host) {
		return 0, ErrNotLoopback
	}
	return port, nil
}
