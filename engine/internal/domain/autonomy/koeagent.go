// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"fmt"
	"time"

	"koecode.ai/engine/internal/jsonfile"
)

// KoeAgent is the catalogue id of Koe's agent (claude_code, codex, an ACP
// agent's id), kept next to «Pause Koe» in delegation.json; "" while none
// is saved.
func (s *Store) KoeAgent() string {
	var out string
	s.policy.View(func(v *policyFormat) { out = v.KoeAgent })
	return out
}

// SetKoeAgent saves id as Koe's agent, keeping the rest of the file; the
// file is not written when it already says so.
func (s *Store) SetKoeAgent(id string) error {
	if err := s.policy.Update(func(v *policyFormat) error {
		if v.KoeAgent == id {
			return jsonfile.ErrUnchanged
		}
		v.KoeAgent = id
		v.Version = fileVersion
		return nil
	}); err != nil {
		return fmt.Errorf("autonomy: save Koe's agent: %w", err)
	}
	return nil
}

// LogKoeAgentChange writes the change of Koe's agent c in the autonomy
// log, Koe's log.
func (s *Store) LogKoeAgentChange(at time.Time, c LogKoeAgentChange) {
	s.appendLog([]LogEntry{{At: at, Kind: LogKoeAgent, KoeAgent: &c}})
}
