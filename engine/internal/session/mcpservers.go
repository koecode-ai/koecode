// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"crypto/sha256"
	"encoding/json"
	"slices"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// Only definitions that can reach this agent matter. Disabled, shadowed
// or incompatible servers must not prompt the user to restart.
func userMCPDigest(kind koewire.AgentProvider, servers []provider.SessionMCPServer) [32]byte {
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, s := range servers {
		if s.Origin != koewire.McpServerOriginUser || !s.Enabled || s.Name == provider.KoeCodeMCPName {
			continue
		}
		if !slices.Contains(provider.MCPAgentsSkipping(s.Name, s.Transport, s.ReadsItself), kind) {
			_ = enc.Encode(s)
		}
	}
	var digest [32]byte
	h.Sum(digest[:0])
	return digest
}

func (m *Manager) sessionServers(rec Record) []provider.SessionMCPServer {
	project := ""
	if rec.Session.ProjectID != nil {
		project = ids.Norm(*rec.Session.ProjectID)
	}
	return m.cfg.MCPServers(project, rec.Session.FullPath)
}

// PendingMCPSessions compares with launch, even for busy sessions. Reads
// the files outside the manager lock and never waits on a starting agent.
func (m *Manager) PendingMCPSessions() []string {
	if m.cfg.MCPServers == nil {
		return nil
	}
	m.mu.Lock()
	var active []*liveSession
	for _, l := range m.live {
		select {
		case <-l.ready:
			if !l.orchestrator && l.startErr == nil {
				active = append(active, l)
			}
		default:
		}
	}
	m.mu.Unlock()
	var pending []string
	for _, l := range active {
		rec, ok := m.store.Session(l.id)
		if !ok {
			continue
		}
		servers := m.sessionServers(rec)
		if userMCPDigest(m.kindOf(rec), servers) != l.userMCP {
			pending = append(pending, l.id)
		}
	}
	slices.Sort(pending)
	return pending
}
