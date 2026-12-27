// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"

	"koecode.ai/engine/internal/provider"
)

// The knowledge base's procedures reach Codex as skills of its own
// (provider.SkillsBare): the skills folder of each knowledge folder that
// exists (provider.SkillRoots) is an extra root of skills, set on the
// session's own server before its thread opens. Nothing is written in the
// project nor in the user's Codex home. Codex names each skill by its
// SKILL.md's `name`, the procedure's slug.

// The skills methods of the stable API. The generated protocol leaves them
// out (no turn needs them), so their names and params are here.
const (
	methodSkillsExtraRootsSet = "skills/extraRoots/set"
	methodSkillsList          = "skills/list"
)

type skillsExtraRootsSetParams struct {
	ExtraRoots []string `json:"extraRoots"`
}

type skillsListParams struct {
	Cwds        []string `json:"cwds,omitempty"`
	ForceReload bool     `json:"forceReload"`
}

var _ provider.KnowledgeReloader = (*session)(nil)

// setSkillRoots gives the server the skills folders that exist now; none
// sends nothing. The server's roots are replaced, so a folder that
// appeared since the last call is added. A server that refuses it only
// leaves a line in the log: the procedures stay within reach of the
// `knowledge` tool.
func (s *session) setSkillRoots(ctx context.Context) {
	roots := provider.SkillRoots(s.Cfg.KnowledgeDirs)
	if len(roots) == 0 {
		return
	}
	if err := s.srv.Conn.Call(ctx, methodSkillsExtraRootsSet, skillsExtraRootsSetParams{ExtraRoots: roots}, nil); err != nil {
		s.log.Warn("codex: skills roots not set", "roots", roots, "err", err)
	}
}

// ReloadKnowledge implements provider.KnowledgeReloader: the roots again
// (a scope's folder may exist only now) and skills/list with forceReload,
// so Codex reads them from disk before the next turn.
func (s *session) ReloadKnowledge(ctx context.Context) error {
	s.setSkillRoots(ctx)
	return s.srv.Conn.Call(ctx, methodSkillsList, skillsListParams{Cwds: []string{s.Cfg.Cwd}, ForceReload: true}, nil)
}
