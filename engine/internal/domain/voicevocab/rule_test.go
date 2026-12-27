// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package voicevocab

import (
	"fmt"
	"slices"
	"testing"
)

// The rule, case by case: the terms and the boosted terms, in order.

func check(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestOfInOrderAndOnceEach(t *testing.T) {
	terms := Of(Sources{
		ProjectName:  "KoeCode",
		SessionNames: []string{"Escritorio", "App Mac", "koecode", "build task one of the engine cleanup"},
		RepoNames:    []string{"daemon", "desktop", ".github", "node_modules", "target", "android"},
		Knowledge:    []Knowledge{{Title: "Prompts largos en la PTY de Claude Code", Description: "Útil al tocar PTYManager.", Tags: []string{"pty", "claude-code"}}},
		Context:      "La app de escritorio usa Tauri en Linux. Tauri empaqueta el motor; sherpa-onnx reconoce la voz.",
	})
	check(t, "terms", terms, []string{
		"KoeCode", "Koe", "Escritorio", "App Mac", "daemon", "desktop", "android",
		// The tag «pty» and the title's «PTY» are too short and an acronym: left out.
		"claude-code", "Claude Code", "PTYManager", "Tauri", "Linux", "sherpa-onnx",
	})
}

func TestTermsOfMostFrequentFirst(t *testing.T) {
	check(t, "terms", TermsOf(
		"Cada proyecto se abre como sesión. El motor habla KoeWire con la app de iPhone, en JSON. FluidAudio corre en el Mac; "+
			"el Mac usa FluidAudio y check.sh valida GPLv3.\n«Orca» es otro.",
	), []string{"FluidAudio", "Mac", "KoeWire", "iPhone", "JSON", "check.sh", "GPLv3"})
}

func TestTermsOfCapitalizedWordsMakeOneName(t *testing.T) {
	check(t, "terms", TermsOf("Es de Think Big Labs, con Claude Code CLI y App Store. Usa Stripe, Linux y Mac e iOS."),
		[]string{"Think Big Labs", "Claude Code CLI", "App Store", "Stripe", "Linux", "Mac", "iOS"})
}

func TestTermsOfSentenceStartIsANameOnlyIfCapitalizedElsewhere(t *testing.T) {
	check(t, "Tauri", TermsOf("Tauri empaqueta el motor.\n- Cobro con Stripe.\nEl escritorio usa Tauri."), []string{"Tauri", "Stripe"})
	check(t, "Orbit Docs", TermsOf("Orbit Docs es la marca.\nLa web de Orbit Docs vive aparte."), []string{"Orbit Docs"})
}

func TestTermsOfNoPathsCapitalsOrScraps(t *testing.T) {
	check(t, "terms", TermsOf("Ver engine/docs/remote.md y ~/KoeCode/Revisiones, repos PRIVADOS, Apple 3.1.3(f)."), []string{"Apple"})
}

func TestTermsOfOrdinaryWordsNeverCount(t *testing.T) {
	check(t, "terms", TermsOf("Abre el proyecto. Compila todo.\nRevisa los cambios: Hecho"), []string{})
}

func TestOfAtMostMax(t *testing.T) {
	var names []string
	for n := range 200 {
		names = append(names, fmt.Sprintf("sesion%d", n))
	}
	terms := Of(Sources{SessionNames: names})
	if len(terms) != Max {
		t.Fatalf("len = %d, want %d", len(terms), Max)
	}
	if last := terms[len(terms)-1]; last != fmt.Sprintf("sesion%d", Max-3) {
		t.Errorf("last = %q", last)
	}
}

func TestBoostedUsersNamesWrittenAsATerm(t *testing.T) {
	src := Sources{
		ProjectName:  "opencode",
		SessionNames: []string{"Motor", "Escritorio", "CodexNew", "Web KoeCode", "API", "koe-voice", "Revisión Codex"},
		RepoNames:    []string{"FluidAudio"},
	}
	check(t, "boosted", BoostedOf(src, Of(src)), []string{"KoeCode", "CodexNew", "Web KoeCode", "koe-voice"})
	// Only what the vocabulary kept, in its spelling.
	check(t, "kept", BoostedOf(src, []string{"Tauri", "koecode"}), []string{"koecode"})
}

func TestOfKoeProjectsFollowSessions(t *testing.T) {
	src := Sources{SessionNames: []string{"Motor", "Escritorio"}, ProjectNames: []string{"KoeCode", "Orbit Docs", "CodexNew", "motor"}}
	terms := Of(src)
	check(t, "terms", terms, []string{"Koe", "KoeCode", "Motor", "Escritorio", "Orbit Docs", "CodexNew"})
	check(t, "boosted", BoostedOf(src, terms), []string{"KoeCode", "CodexNew"})
}

func TestOfWithoutSources(t *testing.T) {
	check(t, "terms", Of(Sources{}), []string{"Koe", "KoeCode"})
}

func TestOfKoeCodeOnceAfterKoe(t *testing.T) {
	check(t, "Prueba", Of(Sources{ProjectName: "Prueba", SessionNames: []string{"Principal"}}), []string{"Prueba", "Koe", "KoeCode", "Principal"})
	check(t, "koecode", Of(Sources{ProjectName: "koecode", SessionNames: []string{"KoeCode"}}), []string{"koecode", "Koe"})
}

func TestOfTakenTermsNeedFourLettersAndNoAcronyms(t *testing.T) {
	terms := Of(Sources{
		ProjectName:  "Ulu",
		SessionNames: []string{"Web", "API"},
		RepoNames:    []string{"docs", "video", "web", "src", "app", "ios", "firmware"},
		Knowledge:    []Knowledge{{Title: "Go y gRPC", Tags: []string{"go", "esp32", "mqtt"}}},
		Context:      "El servidor habla TCP, MQTT y gRPC con Apple y Go.",
	})
	check(t, "terms", terms, []string{"Ulu", "Koe", "KoeCode", "Web", "API", "firmware", "esp32", "mqtt", "gRPC", "Apple"})
}

// What the desktop's tests did not cover and the engine must keep.

func TestCleanName(t *testing.T) {
	for name, want := range map[string]string{
		"[Plan] (Motor)":      "Plan Motor",
		"«Web»  \"KoeCode\"":  "Web KoeCode",
		"engine/docs":         "engine docs",
		"una\nlínea\r":        "una línea",
		"uno dos tres cuatro": "",
		"una-palabra-muy-larga-de-mas-de-40-caracteres": "",
		"   ":                      "",
		"Think\u00a0Big\u3000Labs": "Think Big Labs",
	} {
		if got := cleanName(name); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSpacesAreJavaScripts(t *testing.T) {
	for _, r := range []rune{' ', '\t', '\n', '\u00a0', '\u2003', '\u2028', '\u3000', '\ufeff'} {
		if !isSpace(r) {
			t.Errorf("%U is a space in JavaScript", r)
		}
	}
	for _, r := range []rune{'\u0085', 'a', '-', '\u200b'} {
		if isSpace(r) {
			t.Errorf("%U is not a space in JavaScript", r)
		}
	}
	check(t, "no-break space", TermsOf("Es de Think\u00a0Big\u00a0Labs y nada más."), []string{"Think Big Labs"})
}

func TestTypographicApostrophe(t *testing.T) {
	// An identifier with an apostrophe is a term; a word with only an
	// apostrophe is not (O’Reilly is neither a name nor an identifier).
	check(t, "terms", TermsOf("Lo dice O’Reilly y lo usa koe-voice’s core."), []string{"koe-voice’s"})
}

func TestAcronymsAndShortTakenTermsStayOut(t *testing.T) {
	src := Sources{
		ProjectName:  "AEC",
		SessionNames: []string{"JSON", "ab"},
		RepoNames:    []string{"AEC", "JSON", "abc", "Tauri"},
		Knowledge:    []Knowledge{{Title: "MQTT", Tags: []string{"aws", "gpu2"}}},
	}
	terms := Of(src)
	// The user's names stay, acronyms and short ones included; taken
	// acronyms and taken terms under four characters do not.
	check(t, "terms", terms, []string{"AEC", "Koe", "KoeCode", "JSON", "ab", "Tauri", "gpu2"})
	// Ordinary words and acronyms are never boosted.
	check(t, "boosted", BoostedOf(src, terms), []string{"KoeCode"})
}
