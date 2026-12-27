// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"fmt"
	"strings"

	"koecode.ai/engine/internal/provenance"
)

// LogProjectContextChange is a change of a project's context by a session
// (its project's main session, through project_context): the project and
// the session with their names then, and the whole text before and after.
type LogProjectContextChange struct {
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name,omitempty"`
	SessionID   string `json:"session_id"`
	SessionName string `json:"session_name,omitempty"`
	Before      string `json:"before"`
	After       string `json:"after"`
}

// ProjectContextLine is the digest line of c: who changed which context,
// and what Koe is expected to do with it.
func ProjectContextLine(c LogProjectContextChange) string {
	who := "The project's main session"
	if c.SessionName != "" {
		who += " «" + provenance.Label(c.SessionName) + "»"
	}
	what := "changed the project's context"
	switch {
	case c.After == "":
		what = "cleared the project's context"
	case c.Before == "":
		what = "wrote the project's context"
	}
	return fmt.Sprintf("%s %s (%s): review it with list_projects and trim it with update_project if it bloats.",
		who, what, contextSize(c.Before, c.After))
}

// contextSize is the change in lines, «3 → 5 lines».
func contextSize(before, after string) string {
	return fmt.Sprintf("%d → %d lines", lines(before), lines(after))
}

func lines(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

// ProjectContextChanged writes c in the autonomy log. It does not reach
// Koe: a project's context is no event of a session's.
func (s *Service) ProjectContextChanged(c LogProjectContextChange) {
	if s.deps.Journal == nil {
		return
	}
	if err := s.deps.Journal.Append(LogEntry{At: s.deps.Now(), Kind: LogProjectContext, ProjectContext: &c}); err != nil {
		s.deps.Log.Warn("project context change not logged", "project", c.ProjectID, "err", err)
	}
}
