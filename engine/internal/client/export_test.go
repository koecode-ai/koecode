// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import "koecode.ai/engine/internal/wire/koewire"

// What the external tests (package client_test) read of a Stream.

// BootID is the boot of the engine the stream follows.
func (s *Stream) BootID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bootID
}

// Reconnects is how many times the stream connected again.
func (s *Stream) Reconnects() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reconnects
}

// LastResync is the resync_complete of the last reconnection (nil before
// any).
func (s *Stream) LastResync() *koewire.ResyncComplete {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastResync
}
