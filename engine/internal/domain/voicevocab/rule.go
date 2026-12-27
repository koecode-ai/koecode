// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package voicevocab is a session's voice vocabulary: the terms the apps'
// recognizers are biased towards (sherpa-onnx's hotwords on the desktop,
// the contextual strings on Apple), most important first, and the subset
// of them to favour more. The engine computes it once, here, and gives it
// to every app over KoeWire; each app only adds what is its recognizer's own
// (scores, model pieces, capitalized variants, its limits) and the
// localized words of permissions.
//
// It is an explicit list taken from what the project names, never a fuzzy
// correction of what was heard: correcting by sound rewrites ordinary
// speech («para que» → «Parakeet»), while hotwords only favour a term the
// audio supports.
//
// Lengths count code points, and lower-casing for repeats is strings.ToLower.
package voicevocab

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Sources are what a vocabulary is taken from.
type Sources struct {
	// ProjectName is the project's name; empty outside a project.
	ProjectName string
	// SessionNames are the names of the project's sessions (Koe's
	// session: the engine's sessions).
	SessionNames []string
	// ProjectNames are, for Koe's session only, the names of the engine's
	// projects, which it opens and works in («abre KoeCode»).
	ProjectNames []string
	// RepoNames are the folders in the project's root folder.
	RepoNames []string
	// Knowledge is the project's knowledge.
	Knowledge []Knowledge
	// Context is the project's context text.
	Context string
}

// Knowledge is what the vocabulary reads of a knowledge entry.
type Knowledge struct {
	Title       string
	Description string
	Tags        []string
}

// Vocabulary is a session's voice vocabulary.
type Vocabulary struct {
	// Terms, most important first: at most Max, never empty, no repeats
	// with case ignored.
	Terms []string
	// Boosted are the terms to favour more, in Terms' spelling and order.
	Boosted []string
}

// Max is the most terms a vocabulary keeps: the more hotwords, the more
// ordinary speech they pull.
const Max = 150

// genericRepoNames are folder names that say nothing of the project
// (dependencies, build output, the usual parts of a repository): as
// hotwords they are ordinary words that pull ordinary speech («video» made
// «start Vite on port 1420» «Start video»).
var genericRepoNames = map[string]bool{
	"app": true, "apps": true, "assets": true, "bin": true, "build": true, "config": true, "data": true,
	"deployment": true, "dist": true, "doc": true, "docs": true, "examples": true, "lib": true,
	"license": true, "notice": true, "node_modules": true, "obj": true, "out": true, "packages": true,
	"public": true, "review": true, "screenshots": true, "scripts": true, "src": true, "static": true,
	"target": true, "test": true, "tests": true, "tmp": true, "tools": true, "vendor": true, "venv": true,
	"video": true, "web": true,
}

// always are the names said in any project, always in the vocabulary: the
// assistant every session talks to, and the app. Without «KoeCode» a
// project with few terms of its own heard «Codecode».
var always = []string{"Koe", "KoeCode"}

// minTakenChars: below this length a term taken from a folder, the
// knowledge or the context is left out, as short hotwords pull whatever
// sounds like them. The names the user gave stay whatever their length.
const minTakenChars = 4

// maxNameWords is the most capitalized words that make one name (Think Big
// Labs, Claude Code CLI).
const maxNameWords = 3

// maxTermChars: a hotword is a term, not a sentence.
const maxTermChars = 40

var (
	// word is a word as a term may be written: letters and digits, joined
	// by `-`, `.`, `_` or an apostrophe. Paths and the like are not.
	word = regexp.MustCompile(`^[\p{L}\p{N}]+(?:[-._'’][\p{L}\p{N}]+)*$`)
	// lettersOrDigitsInCapitals is an acronym or a number (JSON, AEC, KoeWireX).
	lettersOrDigitsInCapitals = regexp.MustCompile(`^[\p{Lu}\p{N}]+$`)
	// sentenceEnd: a word that ends a sentence, closing quotes or brackets
	// after it included.
	sentenceEnd = regexp.MustCompile(`[.!?:]["'»”)\]]*$`)
)

// isSpace is JavaScript's `\s`: Go's unicode.IsSpace differs on U+0085
// (not a space there) and U+FEFF (a space there).
func isSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', '\u2028', '\u2029', '\ufeff':
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

func isLetterOrNumber(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

func length(s string) int { return utf8.RuneCountInString(s) }

// isAcronymOrNumber: written only with capitals and digits.
func isAcronymOrNumber(s string) bool { return lettersOrDigitsInCapitals.MatchString(s) }

// isTermShape reports whether w is written as a term whatever its place:
// an identifier, letters with digits, inner capitals, an acronym.
func isTermShape(w string) bool {
	if length(w) < 2 || !strings.ContainsFunc(w, unicode.IsLetter) {
		return false
	}
	// An identifier: sherpa-onnx, koe-voice, check.sh.
	if strings.ContainsAny(w, "-._'’") {
		return strings.ContainsAny(w, "-._")
	}
	// Letters with digits: KoeWire, GPLv3.
	if strings.ContainsFunc(w, unicode.IsNumber) {
		return true
	}
	// An acronym: JSON, AEC; not a word in capitals (PRIVADOS).
	if !strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsUpper(r) }) {
		return length(w) <= 5
	}
	// Inner capitals: KoeCode, FluidAudio, iPhone, mTLS.
	_, size := utf8.DecodeRuneInString(w)
	return strings.ContainsFunc(w[size:], unicode.IsUpper)
}

// isCapitalized reports whether w is written as a name: a capital, then
// lower case (Tauri), or an acronym.
func isCapitalized(w string) bool {
	first, size := utf8.DecodeRuneInString(w)
	second, _ := utf8.DecodeRuneInString(w[size:])
	if unicode.IsUpper(first) && unicode.IsLower(second) {
		return true
	}
	n := length(w)
	return n >= 2 && n <= 5 && !strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsUpper(r) })
}

type token struct {
	word string
	// sentenceStart: the first word of a sentence or a line (a list's
	// dash does not count).
	sentenceStart bool
	// closedBefore, closedAfter: punctuation touches it before or after,
	// so it does not join the words beside it into a name.
	closedBefore, closedAfter bool
}

func tokens(text string) []token {
	var found []token
	sentenceStart := true
	for len(text) > 0 {
		// A run of spaces, then a run of anything else.
		if end := strings.IndexFunc(text, func(r rune) bool { return !isSpace(r) }); end != 0 {
			if end < 0 {
				end = len(text)
			}
			if strings.Contains(text[:end], "\n") {
				sentenceStart = true
			}
			text = text[end:]
			continue
		}
		end := strings.IndexFunc(text, isSpace)
		if end < 0 {
			end = len(text)
		}
		raw := text[:end]
		text = text[end:]
		w := strings.TrimFunc(raw, func(r rune) bool { return !isLetterOrNumber(r) })
		// A dash, a bullet or a lone symbol leaves the sentence as it was.
		if w == "" {
			continue
		}
		first, _ := utf8.DecodeRuneInString(raw)
		last, _ := utf8.DecodeLastRuneInString(raw)
		found = append(found, token{
			word:          w,
			sentenceStart: sentenceStart,
			closedBefore:  !isLetterOrNumber(first),
			closedAfter:   !isLetterOrNumber(last),
		})
		sentenceStart = sentenceEnd.MatchString(raw)
	}
	return found
}

// cleanName is a name cleaned of what cannot be said as a term (a
// session's brackets, a path's slashes), or "" when it is not a term: empty,
// longer than maxTermChars or of more than maxNameWords words.
func cleanName(name string) string {
	spaced := strings.Map(func(r rune) rune {
		if strings.ContainsRune("\r\n/()[]{}«»\"", r) {
			return ' '
		}
		return r
	}, name)
	clean := strings.Join(strings.FieldsFunc(spaced, isSpace), " ")
	if clean == "" || length(clean) > maxTermChars || strings.Count(clean, " ")+1 > maxNameWords {
		return ""
	}
	return clean
}

// key is a term's key for repeats: case ignored.
func key(term string) string { return strings.ToLower(term) }

// Of is the vocabulary of s, most important first. In order: the project's
// name, «Koe» and «KoeCode», its sessions' names, the projects' names
// (Koe's session only), its folders, its knowledge (tags, then the terms of
// the titles and descriptions) and the terms of its context. Repeats go
// (case ignored, the first spelling kept), and at most Max terms stay.
func Of(s Sources) []string {
	seen := map[string]bool{}
	terms := []string{}
	add := func(term string) {
		if term == "" || len(terms) >= Max || seen[key(term)] {
			return
		}
		seen[key(term)] = true
		terms = append(terms, term)
	}
	// Terms taken from text, not named by the user: long enough, and not
	// acronyms (said letter by letter, as hotwords they break words into
	// letters: «JSON» came out «J SO N»).
	take := func(term string) {
		if length(term) >= minTakenChars && !isAcronymOrNumber(term) {
			add(term)
		}
	}
	add(cleanName(s.ProjectName))
	for _, name := range always {
		add(name)
	}
	for _, name := range s.SessionNames {
		add(cleanName(name))
	}
	for _, name := range s.ProjectNames {
		add(cleanName(name))
	}
	for _, name := range s.RepoNames {
		if strings.HasPrefix(name, ".") || genericRepoNames[strings.ToLower(name)] {
			continue
		}
		take(cleanName(name))
	}
	for _, entry := range s.Knowledge {
		for _, tag := range entry.Tags {
			take(cleanName(tag))
		}
	}
	texts := make([]string, len(s.Knowledge))
	for i, entry := range s.Knowledge {
		texts[i] = entry.Title + ".\n" + entry.Description
	}
	for _, term := range TermsOf(strings.Join(texts, "\n")) {
		take(term)
	}
	for _, term := range TermsOf(s.Context) {
		take(term)
	}
	return terms
}

// BoostedOf are the terms of vocabulary to favour more: the names the user
// gave (the project's, KoeCode, the sessions', the projects' for Koe) that
// are written as a term, with a word that is an identifier, has digits or
// inner capitals (KoeCode, CodexNew, Web KoeCode). Ordinary speech does not
// say them; a name that is an ordinary word («Motor», «Escritorio») is never
// boosted, as a boost invents it («Motor, Motor, Motor…»), nor is an
// acronym. In vocabulary's spelling and order.
func BoostedOf(s Sources, vocabulary []string) []string {
	names := []string{cleanName(s.ProjectName)}
	names = append(names, always...)
	for _, name := range s.SessionNames {
		names = append(names, cleanName(name))
	}
	for _, name := range s.ProjectNames {
		names = append(names, cleanName(name))
	}
	boosted := map[string]bool{}
	for _, name := range names {
		if name == "" {
			continue
		}
		if slices.ContainsFunc(strings.Split(name, " "), func(w string) bool { return isTermShape(w) && !isAcronymOrNumber(w) }) {
			boosted[key(name)] = true
		}
	}
	out := []string{}
	for _, term := range vocabulary {
		if boosted[key(term)] {
			out = append(out, term)
		}
	}
	return out
}

// Compute is the vocabulary of s with its boosted terms.
func Compute(s Sources) Vocabulary {
	terms := Of(s)
	return Vocabulary{Terms: terms, Boosted: BoostedOf(s, terms)}
}

// TermsOf are the terms of a free text, the most frequent first (ties in
// the order they appear): identifiers, words with digits or inner capitals,
// acronyms, and names. A name is a run of up to three capitalized words
// with no punctuation between them (Think Big Labs); at the start of a
// sentence its first word counts only when the text also writes it
// capitalized elsewhere, as a name does and an ordinary word does not.
// Ordinary words never count.
func TermsOf(text string) []string {
	all := tokens(text)
	names := map[string]bool{}
	for _, t := range all {
		if !t.sentenceStart && isCapitalized(t.word) {
			names[key(t.word)] = true
		}
	}
	type counted struct {
		term  string
		count int
	}
	var found []*counted
	byKey := map[string]*counted{}
	count := func(term string) {
		if length(term) > maxTermChars {
			return
		}
		if known := byKey[key(term)]; known != nil {
			known.count++
			return
		}
		c := &counted{term: term, count: 1}
		byKey[key(term)] = c
		found = append(found, c)
	}
	var run []token
	closeRun := func() {
		// A sentence's first word that is not a name elsewhere is an
		// ordinary word written capitalized.
		if len(run) > 0 && run[0].sentenceStart && !isTermShape(run[0].word) && !names[key(run[0].word)] {
			run = run[1:]
		}
		switch len(run) {
		case 0:
		case 1:
			count(run[0].word)
		default:
			words := make([]string, len(run))
			for i, t := range run {
				words[i] = t.word
			}
			count(strings.Join(words, " "))
		}
		run = nil
	}
	for _, t := range all {
		if !word.MatchString(t.word) {
			closeRun()
			continue
		}
		if isCapitalized(t.word) {
			joins := len(run) > 0 && len(run) < maxNameWords && !run[len(run)-1].closedAfter && !t.closedBefore
			if !joins {
				closeRun()
			}
			run = append(run, t)
			if t.closedAfter {
				closeRun()
			}
			continue
		}
		closeRun()
		if isTermShape(t.word) {
			count(t.word)
		}
	}
	closeRun()
	// Stable: ties keep the order they first appeared in.
	slices.SortStableFunc(found, func(a, b *counted) int { return b.count - a.count })
	terms := make([]string, len(found))
	for i, c := range found {
		terms[i] = c.term
	}
	return terms
}
