// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

// OnLaunchHandled makes fn called with the session's id each time an
// EvLaunchChanged has been acted on, started or not: the tests know when
// «nothing started» is final.
func (m *Manager) OnLaunchHandled(fn func(id string)) {
	m.launchHandled.Store(&fn)
}
