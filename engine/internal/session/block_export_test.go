// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import "koecode.ai/engine/internal/provider"

// SetBlock makes b the session's saved block (setBlock): the tests put the
// block the engine leaves for a failed turn, the agent's end, a message not
// delivered or a denial, to check its exit rules.
func (m *Manager) SetBlock(id string, b Block) error { return m.setBlock(id, b) }

// RetryBlock is retryBlock: the block of the agent's own retry, or none.
func RetryBlock(ev provider.Event, since int64) (Block, bool) { return retryBlock(ev, since) }
