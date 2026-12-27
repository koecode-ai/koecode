// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/session"
)

// koeAgentSetting is Koe's agent for the session manager
// (session.KoeAgentSetting), kept in the autonomy store next to Koe's
// mode. The store opens before the manager (openHost).
type koeAgentSetting struct {
	store *autonomy.Store
}

func (k *koeAgentSetting) KoeAgent() string { return k.store.KoeAgent() }

func (k *koeAgentSetting) SetKoeAgent(id string) error { return k.store.SetKoeAgent(id) }

// LogKoeAgentChange writes the change in Koe's log, the autonomy log
// (session.KoeAgentLog).
func (k *koeAgentSetting) LogKoeAgentChange(c session.KoeAgentChange) {
	k.store.LogKoeAgentChange(c.At, autonomy.LogKoeAgentChange{From: c.From, FromConversation: c.FromConversation, To: c.To})
}
