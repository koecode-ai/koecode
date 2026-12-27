// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages

import "koecode.ai/engine/internal/session"

// The recipient of a message is resolved by the engine's one resolver
// (session.ResolveRecipient), which Koe's following uses too.
type (
	// Projects gives a project by id (session.RecipientProjects).
	Projects = session.RecipientProjects
	// Candidate is one of the sessions an ambiguous recipient names.
	Candidate = session.RecipientCandidate
	// Resolution is what a recipient names among the engine's sessions.
	Resolution = session.RecipientResolution
)
