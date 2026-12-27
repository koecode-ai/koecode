// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package host

import "koecode.ai/engine/internal/term"

// Bound is the host bound to one owner: what a provider session gets as its
// provider.Spawner, so the processes it starts (an API server) are tracked
// and end with the session.
type Bound struct {
	h     *Host
	owner Owner
}

// For is the host bound to owner. The owner must be open to start anything.
func (h *Host) For(owner Owner) *Bound { return &Bound{h: h, owner: owner} }

// Owner is who the bound processes belong to.
func (b *Bound) Owner() Owner { return b.owner }

// Start runs spec in slot (Host.Start).
func (b *Bound) Start(slot string, spec term.Spec) (*term.Terminal, error) {
	return b.h.Start(b.owner, slot, spec)
}

// StartPiped runs spec without a terminal in slot (Host.StartPiped).
func (b *Bound) StartPiped(slot string, spec term.Spec) (*term.Piped, error) {
	return b.h.StartPiped(b.owner, slot, spec)
}

// Get is the terminal in slot, nil when none (Host.Get).
func (b *Bound) Get(slot string) *term.Terminal { return b.h.Get(b.owner, slot) }

// Close ends the terminal and the program without a terminal in slot, if
// any (Host.Close).
func (b *Bound) Close(slot string) error { return b.h.Close(b.owner, slot) }
