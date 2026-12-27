// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"errors"
	"fmt"
)

// Kind classifies why an update did not happen, so the command and the RPC
// can say why in words of their own. Every failure leaves
// the installed binary as it was.
type Kind int

const (
	// ErrNotConfigured: the binary has no release key yet (UNSET).
	ErrNotConfigured Kind = iota + 1
	// ErrDevBuild: the installed version is not a semantic version ("dev").
	ErrDevBuild
	// ErrFetch: the manifest or its signature could not be downloaded
	// (network, HTTP status, too large).
	ErrFetch
	// ErrBadSignature: the manifest's signature does not verify with the
	// embedded key.
	ErrBadSignature
	// ErrBadManifest: the signed manifest cannot be used (not JSON, schema,
	// bad artifact, bad URL).
	ErrBadManifest
	// ErrWrongChannel: the signed manifest declares another channel.
	ErrWrongChannel
	// ErrNoPlatform: the manifest has no binary for this system.
	ErrNoPlatform
	// ErrNotWritable: the binary's directory cannot be written.
	ErrNotWritable
	// ErrDownload: the binary could not be downloaded or written (network,
	// disk full, cut).
	ErrDownload
	// ErrSize: the downloaded binary's size is not the manifest's.
	ErrSize
	// ErrHash: the downloaded binary's SHA-256 is not the manifest's.
	ErrHash
	// ErrPreflight: the downloaded binary does not run, or does not say the
	// announced version.
	ErrPreflight
	// ErrInstall: the binary could not be swapped in.
	ErrInstall
	// ErrManagedByApp: the engine a desktop app carries (a binary in the
	// Mac app's .app, or serve --embedded), which the desktop app updates:
	// Sparkle on the Mac, the app's own updater on Linux.
	ErrManagedByApp
	// ErrPending: the installed binary is already another version, swapped
	// in by an update that has not started yet; this process is the old
	// one.
	ErrPending
)

var kindNames = map[Kind]string{
	ErrNotConfigured: "not_configured",
	ErrDevBuild:      "dev_build",
	ErrFetch:         "fetch",
	ErrBadSignature:  "bad_signature",
	ErrBadManifest:   "bad_manifest",
	ErrWrongChannel:  "wrong_channel",
	ErrNoPlatform:    "no_platform",
	ErrNotWritable:   "not_writable",
	ErrDownload:      "download",
	ErrSize:          "size",
	ErrHash:          "hash",
	ErrPreflight:     "preflight",
	ErrInstall:       "install",
	ErrManagedByApp:  "managed_by_app",
	ErrPending:       "pending",
}

// String is the kind's stable name, for logs and the RPC.
func (k Kind) String() string {
	if s, ok := kindNames[k]; ok {
		return s
	}
	return fmt.Sprintf("kind(%d)", int(k))
}

// Error is an update failure of a Kind; Err is the detail, for the log.
type Error struct {
	Kind Kind
	Err  error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return "updater: " + e.Kind.String()
	}
	return "updater: " + e.Kind.String() + ": " + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// KindOf returns the Kind of err, or 0 when it is not an *Error.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return 0
}

func fail(kind Kind, format string, args ...any) error {
	return &Error{Kind: kind, Err: fmt.Errorf(format, args...)}
}

func wrap(kind Kind, err error) error {
	return &Error{Kind: kind, Err: err}
}
