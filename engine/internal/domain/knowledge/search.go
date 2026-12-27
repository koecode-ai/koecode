// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package knowledge

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// MaxSlugLength is the longest slug (KnowledgeEntry.maxSlugLength).
const MaxSlugLength = 64

// DefaultSearchLimit is how many hits Search gives at most by default.
const DefaultSearchLimit = 10

// snippetLength is the longest snippet, in characters.
const snippetLength = 160

// fold is text without diacritics, in lower case: Foundation's folding
// with .diacriticInsensitive and .caseInsensitive, then lowercased.
func fold(text string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, text)
	if err != nil {
		out = text
	}
	return strings.ToLower(out)
}

// slugFrom makes a slug of text (KnowledgeEntry.slug(from:)): folded (also
// in width), a-z and 0-9 kept, every other run a single hyphen, no hyphen
// at the ends, at most MaxSlugLength. "Publicar una versión" →
// "publicar-una-version".
func slugFrom(text string) string {
	folded := fold(width.Fold.String(text))
	var b strings.Builder
	lastWasHyphen := true
	for _, r := range folded {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			lastWasHyphen = false
		} else if !lastWasHyphen {
			b.WriteByte('-')
			lastWasHyphen = true
		}
	}
	slug := strings.TrimRight(b.String(), "-")
	if len(slug) > MaxSlugLength {
		slug = strings.TrimRight(slug[:MaxSlugLength], "-")
	}
	return slug
}

// Tokens are the words of a query: folded, split on anything that is not a
// letter or a digit, without one-letter words.
func Tokens(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(fold(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		if len([]rune(w)) > 1 {
			out = append(out, w)
		}
	}
	return out
}

// scored is a hit before it becomes a koewire.KnowledgeHit.
type scored struct {
	scope   Scope
	entry   koewire.KnowledgeEntry
	score   int
	snippet *string
}

// searchLocked ranks the entries of scopes that contain every token: per
// token, the weights of the fields it appears in (title 6, slug 5, tags 4,
// description 3, body 1); best first, the most recently changed first on a
// tie. s.mu is held.
func (s *Store) searchLocked(tokens []string, scopes []Scope) []scored {
	var hits []scored
	for _, sc := range scopes {
		for _, e := range s.index[sc] {
			body := s.readBody(sc, e)
			fields := []struct {
				text   string
				weight int
			}{
				{fold(e.Title), 6},
				{e.Slug, 5},
				{fold(strings.Join(e.Tags, " ")), 4},
				{fold(e.Description), 3},
				{fold(body), 1},
			}
			score := 0
			all := true
			for _, tok := range tokens {
				ts := 0
				for _, f := range fields {
					if strings.Contains(f.text, tok) {
						ts += f.weight
					}
				}
				if ts == 0 {
					all = false
					break
				}
				score += ts
			}
			if !all {
				continue
			}
			hits = append(hits, scored{scope: sc, entry: e, score: score, snippet: snippet(body, tokens)})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].entry.UpdatedAt > hits[j].entry.UpdatedAt
	})
	return hits
}

// snippet is the first non-empty body line that mentions a token, trimmed
// of spaces and tabs and cut to snippetLength characters (157 and "…").
func snippet(body string, tokens []string) *string {
	for _, line := range strings.Split(body, "\n") {
		if line == "" {
			continue
		}
		folded := fold(line)
		found := false
		for _, tok := range tokens {
			if strings.Contains(folded, tok) {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		text := strings.TrimFunc(line, func(r rune) bool { return r == '\t' || unicode.Is(unicode.Zs, r) })
		if utf8.RuneCountInString(text) > snippetLength {
			text = ids.ClipEllipsis(text, snippetLength-3)
		}
		return &text
	}
	return nil
}
