// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// releaseQuestion is the dialog of the 7.5.4 release, as Weather asked it.
func releaseQuestion() *koewire.Question {
	return &koewire.Question{
		Questions: []koewire.QuestionItem{
			{Question: "¿Aceptas estos cambios?", Options: []koewire.QuestionOption{{Label: "Sí, acepto (Recomendado)"}, {Label: "No, quitar el commit"}}},
			{Question: "¿Fusiono el PR 97 en develop?", Options: []koewire.QuestionOption{{Label: "Sí, fusionar en develop (Recomendado)"}, {Label: "Todavía no"}}},
		},
		Answers: []int64{},
	}
}

// The answers to a question said by voice.

// Number, ordinal, «la recomendada», «sí» and «no» pick one option;
// anything that does not pick exactly one is refused, never guessed.
func TestResolveSpokenAnswers(t *testing.T) {
	labels := []string{"Sí, súbelo (Recomendado)", "No, déjalo en local", "Espera a mañana"}
	for _, c := range []struct {
		answer string
		want   int
	}{
		{"la primera", 0}, {"La segunda opción", 1}, {"2", 1}, {"opción 3", 2}, {"the first option", 0},
		{"la última", 2}, {"la recomendada", 0}, {"sí", 0}, {"no", 1}, {"No, déjalo en local", 1}, {"la 2ª", 1},
	} {
		if got, ok := ResolveQuestionAnswer(c.answer, labels); !ok || got != c.want {
			t.Errorf("%q → %d %v, want %d", c.answer, got, ok, c.want)
		}
	}
	for _, c := range []struct {
		answer string
		labels []string
	}{
		{"la cuarta", labels}, {"quizá", labels}, {"0", labels},
		{"sí", []string{"Sí, ahora", "Sí, mañana"}},
		{"la recomendada", []string{"A", "B"}},
		{"igual", []string{"Igual", "igual"}},
	} {
		if got, ok := ResolveQuestionAnswer(c.answer, c.labels); ok {
			t.Errorf("%q on %q picked %d", c.answer, c.labels, got)
		}
	}
	yesNo := []string{"Sí (Recomendado)", "No"}
	for _, a := range []string{"la primera", "1", "la recomendada", "sí"} {
		if got, ok := ResolveQuestionAnswer(a, yesNo); !ok || got != 0 {
			t.Errorf("«Sí (Recomendado)» / «No» with %q → %d %v", a, got, ok)
		}
	}
	if got, r := MatchQuestionAnswers([]string{"la primera", "2"}, *releaseQuestion()); r != "" || !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("match %v %q", got, r)
	}
	_, r := MatchQuestionAnswers([]string{"quizá", "2"}, *releaseQuestion())
	if r != "«quizá» does not pick one option of «¿Aceptas estos cambios?». Its options are: 1. «Sí, acepto (Recomendado)», 2. «No, quitar el commit». Free text is not supported: let the user answer it" {
		t.Fatalf("refusal %q", r)
	}
}
