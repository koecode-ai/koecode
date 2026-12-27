// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import "koecode.ai/engine/internal/wire/koewire"

// ReplaceSession makes s the session's Session as a reopening or a
// replacement does (upsertSession).
func (m *Manager) ReplaceSession(s koewire.Session) { m.upsertSession(s) }
