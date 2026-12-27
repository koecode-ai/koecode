// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"koecode.ai/engine/internal/wire/koewire"
)

// The user's choices for an open AskUserQuestion. Each is an option's label,
// or how the user says it by voice, in English or Spanish: its number, «the
// first», «the last», «the recommended», «yes» / «no» (or «la primera», «la
// recomendada», «sí»…). Anything ambiguous is refused, never guessed.

// MatchQuestionAnswers matches the choices to one option index per
// question still unanswered, in order (QuestionAnswers.match). The refusal
// is "" on success.
func MatchQuestionAnswers(answers []string, q koewire.Question) ([]int, string) {
	done := min(len(q.Answers), len(q.Questions))
	remaining := q.Questions[done:]
	if len(answers) != len(remaining) {
		return nil, fmt.Sprintf("the dialog has %d question(s) left and you gave %d answer(s): one per question, in order", len(remaining), len(answers))
	}
	out := make([]int, 0, len(answers))
	for i, item := range remaining {
		labels := make([]string, len(item.Options))
		for j, o := range item.Options {
			labels[j] = o.Label
		}
		answer := answers[i] //nolint:gosec // len(answers) == len(remaining), checked above
		index, ok := ResolveQuestionAnswer(answer, labels)
		if !ok {
			numbered := make([]string, len(labels))
			for j, l := range labels {
				numbered[j] = fmt.Sprintf("%d. «%s»", j+1, l)
			}
			return nil, fmt.Sprintf("«%s» does not pick one option of «%s». Its options are: %s. Free text is not supported: let the user answer it", answer, item.Question, strings.Join(numbered, ", "))
		}
		out = append(out, index)
	}
	return out, ""
}

// ResolveQuestionAnswer is the option index an answer picks; false when it
// picks none or several (QuestionAnswers.resolve).
func ResolveQuestionAnswer(answer string, labels []string) (int, bool) {
	wanted := NormalizeOptionLabel(answer)
	byLabel := matching(labels, func(l string) bool { return NormalizeOptionLabel(l) == wanted })
	if len(byLabel) == 1 {
		return byLabel[0], true
	}
	if len(byLabel) > 0 {
		return 0, false
	}
	spoken := withoutLeadingFillers(wanted)
	number, err := strconv.Atoi(spoken)
	if err != nil {
		number = spokenOrdinals[spoken]
	}
	if number >= 1 && number <= len(labels) {
		return number - 1, true
	}
	if lastWords[spoken] && len(labels) > 0 {
		return len(labels) - 1, true
	}
	if recommendedWords[spoken] {
		return single(matching(labels, isRecommended))
	}
	if polarity, ok := polarities[spoken]; ok {
		return single(matching(labels, func(l string) bool {
			p, ok := polarities[firstWord(NormalizeOptionLabel(l))]
			return ok && p == polarity
		}))
	}
	return 0, false
}

func matching(labels []string, f func(string) bool) []int {
	var out []int
	for i, l := range labels {
		if f(l) {
			out = append(out, i)
		}
	}
	return out
}

func single(indices []int) (int, bool) {
	if len(indices) != 1 {
		return 0, false
	}
	return indices[0], true
}

var spokenOrdinals = map[string]int{
	"primera": 1, "primero": 1, "1a": 1, "1o": 1, "first": 1, "1st": 1, "uno": 1, "one": 1,
	"segunda": 2, "segundo": 2, "2a": 2, "2o": 2, "second": 2, "2nd": 2, "dos": 2, "two": 2,
	"tercera": 3, "tercero": 3, "3a": 3, "3o": 3, "third": 3, "3rd": 3, "tres": 3, "three": 3,
	"cuarta": 4, "cuarto": 4, "4a": 4, "4o": 4, "fourth": 4, "4th": 4, "cuatro": 4, "four": 4,
	"quinta": 5, "quinto": 5, "5a": 5, "5o": 5, "fifth": 5, "5th": 5, "cinco": 5, "five": 5,
}

var (
	lastWords        = map[string]bool{"ultima": true, "ultimo": true, "last": true}
	recommendedWords = map[string]bool{"recomendada": true, "recomendado": true, "recommended": true}
	polarities       = map[string]bool{"si": true, "yes": true, "vale": true, "ok": true, "adelante": true, "no": false}
	answerFillers    = map[string]bool{"la": true, "el": true, "lo": true, "de": true, "opcion": true, "option": true, "the": true, "numero": true, "number": true, "n": true}
)

// withoutLeadingFillers drops «la», «la opción», «option», «the»… before
// what the user picked, and a trailing «opción» («la segunda opción»).
func withoutLeadingFillers(text string) string {
	text = strings.NewReplacer("ª", "a", "º", "o").Replace(text)
	words := strings.FieldsFunc(text, func(r rune) bool { return r == ' ' || r == '.' || r == ',' })
	for len(words) > 1 && answerFillers[words[0]] {
		words = words[1:]
	}
	for len(words) > 1 && (words[len(words)-1] == "opcion" || words[len(words)-1] == "option") {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

func firstWord(text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) })
	if len(words) == 0 {
		return ""
	}
	return words[0]
}

func isRecommended(label string) bool {
	folded := strings.TrimSpace(foldLabel(label))
	return strings.HasSuffix(folded, "(recomendado)") || strings.HasSuffix(folded, "(recommended)")
}

// foldLabel removes case and accents.
func foldLabel(label string) string {
	folded, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), label)
	if err != nil {
		folded = label
	}
	return strings.ToLower(folded)
}

// NormalizeOptionLabel folds an option label for matching: case, accents,
// surrounding spaces and a «(Recomendado)» / «(Recommended)» mark do not
// count.
func NormalizeOptionLabel(label string) string {
	text := strings.TrimSpace(foldLabel(label))
	for _, mark := range []string{"(recomendado)", "(recommended)"} {
		if strings.HasSuffix(text, mark) {
			text = strings.TrimSpace(strings.TrimSuffix(text, mark))
		}
	}
	return text
}
