// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
)

// MaxProjectContext is the most characters a project's context keeps.
const MaxProjectContext = 8000

// ContextAuthorUser is who a client's change of a project's context is by
// (Project.context_updated_by).
const ContextAuthorUser = "user"

// SanitizeProjectContext is a project's context as it is stored: control
// characters (Unicode Cc and Cf, as Foundation's controlCharacters) are
// dropped but new line and tab, a NUL would cut a session's argv; the text
// is trimmed at both ends and keeps its first MaxProjectContext characters.
// The app counts grapheme clusters; the engine counts runes, the same for
// any text without combining sequences. nil when nothing is left: the
// project has no context.
func SanitizeProjectContext(text string) *string {
	cleaned := cleanProjectContext(text)
	if utf8.RuneCountInString(cleaned) > MaxProjectContext {
		n := 0
		for i := range cleaned {
			if n == MaxProjectContext {
				cleaned = cleaned[:i]
				break
			}
			n++
		}
	}
	if cleaned == "" {
		return nil
	}
	return &cleaned
}

// cleanProjectContext is text without its control characters but new line
// and tab, trimmed at both ends: SanitizeProjectContext before it keeps the
// first MaxProjectContext characters.
func cleanProjectContext(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.In(r, unicode.Cc, unicode.Cf) {
			return r
		}
		return -1
	}, text))
}

// SetProjectContext replaces a project's context with text, sanitized
// (SanitizeProjectContext), through UpdateProject. Only a real change is
// saved, with its time and author (by: ContextAuthorUser, or a session's
// name with its id in bySession), and published as project.upsert with a
// higher rev; the same text again changes nothing. It returns the project as
// stored. ErrNotFound for an unknown project.
func (m *Manager) SetProjectContext(id, text, by, bySession string) (koewire.Project, error) {
	return m.changeProjectContext(id, func(*string) (string, error) { return text, nil }, by, bySession)
}

// maxEditedContext is the most bytes a context may have after
// EditProjectContext, before its characters are counted: MaxProjectContext
// characters of at most four bytes each.
const maxEditedContext = MaxProjectContext * utf8.UTFMax

// ErrContextTooLong is an edit of a project's context whose result has more
// than MaxProjectContext characters: a whole write keeps the first ones, an
// edit is refused instead, since it would lose the end of a text the agent
// did not send.
var ErrContextTooLong = fmt.Errorf("%w: the context would have more than %d characters", textedit.ErrTooLarge, MaxProjectContext)

// EditProjectContext changes parts of a project's context (textedit.Edit,
// in order, all or nothing) and saves the result as SetProjectContext does,
// with the same author and event. The edits are made on the context as
// stored, under the registry's lock, so they never work on a stale copy; a
// refused edit (textedit.IsInputError) changes nothing.
func (m *Manager) EditProjectContext(id string, edits []textedit.Edit, by, bySession string) (koewire.Project, error) {
	return m.changeProjectContext(id, func(current *string) (string, error) {
		text := ""
		if current != nil {
			text = *current
		}
		edited, err := textedit.ApplyAll(text, edits, maxEditedContext)
		if err != nil {
			return "", err
		}
		if utf8.RuneCountInString(cleanProjectContext(edited)) > MaxProjectContext {
			return "", ErrContextTooLong
		}
		return edited, nil
	}, by, bySession)
}

// changeProjectContext sets a project's context to what next makes of the
// stored one, sanitized. next runs under the registry's lock; when it fails
// nothing changes and its error is returned.
func (m *Manager) changeProjectContext(id string, next func(current *string) (string, error), by, bySession string) (koewire.Project, error) {
	var failed error
	err := m.UpdateProject(id, func(p *koewire.Project) {
		text, err := next(p.Context)
		if err != nil {
			failed = err
			return
		}
		sanitized := SanitizeProjectContext(text)
		if sameText(p.Context, sanitized) {
			return
		}
		at := m.cfg.Now().UnixMilli()
		p.Context = sanitized
		p.ContextUpdatedAt = &at
		p.ContextUpdatedBy = &by
		p.ContextUpdatedBySession = nil
		if bySession != "" {
			sid := ids.Norm(bySession)
			p.ContextUpdatedBySession = &sid
		}
	})
	if err == nil {
		err = failed
	}
	if err != nil {
		return koewire.Project{}, err
	}
	p, ok := m.Project(id)
	if !ok {
		return koewire.Project{}, ErrNotFound
	}
	return p, nil
}

// sameText compares two optional texts; absent and empty are the same.
func sameText(a, b *string) bool {
	deref := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	return deref(a) == deref(b)
}
