// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package discovery

import (
	"context"
	"log/slog"
)

// NewBackend selects the system implementation. Tests inject their own backend.
func NewBackend() Backend { return newBackend() }

type unsupportedBackend struct{}

func (unsupportedBackend) Run(context.Context, Request, <-chan struct{}, func(string)) State {
	return Unavailable
}

// NewBackendWithLogger routes platform diagnostics to the engine log.
func NewBackendWithLogger(log *slog.Logger) Backend {
	b := newBackend()
	if l, ok := b.(interface{ setLogger(*slog.Logger) }); ok && log != nil {
		l.setLogger(log)
	}
	return b
}
