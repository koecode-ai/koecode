// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"fmt"
	"strings"
	"testing"

	"koecode.ai/guide"
)

// guideLanguages are the languages app_guide is checked in.
var guideLanguages = []string{"en", "es"}

// appGuideRun calls app_guide as a session does.
func appGuideRun(t *testing.T, args Args) (string, bool) {
	t.Helper()
	return resultText(t, New(Deps{}).Run(Call{Session: sesWeb}, "app_guide", args))
}

// servedIndex is the index of the guide the engine embeds, as the guide's
// package renders it for the engine.
func servedIndex(t *testing.T) *guide.Index {
	t.Helper()
	out, err := guide.Render(guideTarget)
	if err != nil {
		t.Fatal(err)
	}
	ix, err := out.Index()
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

// Without page, the index: the sections in the source's order, each page
// with a body by id and title, in the language asked for (English for any
// other), and how to ask for a page. whats-new, which has no body, is not in it.
func TestAppGuideIndex(t *testing.T) {
	ix := servedIndex(t)
	for _, lang := range guideLanguages {
		text, isErr := appGuideRun(t, Args{"language": lang})
		if isErr {
			t.Fatalf("%s: %s", lang, text)
		}
		var want strings.Builder
		for _, s := range ix.Sections {
			lines := ""
			for _, p := range s.Pages {
				if p.HasBody() {
					lines += fmt.Sprintf("- `%s`: %s\n", p.ID, p.Title[lang])
				}
			}
			if lines != "" {
				fmt.Fprintf(&want, "## %s\n\n%s\n", s.Title[lang], lines)
			}
		}
		if !strings.HasPrefix(text, want.String()) {
			t.Errorf("%s index:\n%s\nwant it to start with:\n%s", lang, text, want.String())
		}
		if !strings.Contains(text, "`page`") || strings.Contains(text, "whats-new") {
			t.Errorf("%s index: %s", lang, text)
		}
	}
	en, _ := appGuideRun(t, Args{})
	for _, lang := range []string{"en", "fr", "", "  "} {
		if got, _ := appGuideRun(t, Args{"language": lang}); got != en {
			t.Errorf("language %q is not English:\n%s", lang, got)
		}
	}
	es, _ := appGuideRun(t, Args{"language": "es"})
	for _, lang := range []string{" ES ", "es-ES", "es_ES"} {
		if got, _ := appGuideRun(t, Args{"language": lang}); got != es {
			t.Errorf("language %q is not Spanish:\n%s", lang, got)
		}
	}
	if en == es || !strings.Contains(es, "## Empezar") {
		t.Errorf("the Spanish index:\n%s", es)
	}
}

// With page, the page: its title and text in the language, plain Markdown
// for an agent, with links as ids it can ask for. The id ignores case and
// the spaces around it.
func TestAppGuidePage(t *testing.T) {
	ix := servedIndex(t)
	plans, _ := ix.Page("plans")
	for _, lang := range guideLanguages {
		text, isErr := appGuideRun(t, Args{"page": "plans", "language": lang})
		if isErr || !strings.HasPrefix(text, "# "+plans.Title[lang]+"\n\n") {
			t.Fatalf("plans (%s): %s", lang, text)
		}
		if loose, _ := appGuideRun(t, Args{"page": " Plans ", "language": lang}); loose != text {
			t.Errorf("\" Plans \" (%s):\n%s", lang, loose)
		}
		if !strings.Contains(text, "(→ `plan-builds`)") {
			t.Errorf("plans (%s) has no link to plan-builds as an id:\n%s", lang, text)
		}
		for _, raw := range []string{"sf:", "koe-guide:", "](", ":::"} {
			if strings.Contains(text, raw) {
				t.Errorf("plans (%s) has the apps' markup %q", lang, raw)
			}
		}
	}
	if fr, _ := appGuideRun(t, Args{"page": "plans", "language": "fr"}); !strings.HasPrefix(fr, "# "+plans.Title["en"]+"\n") {
		t.Errorf("plans (fr) is not English: %s", fr)
	}
	// Every page of the index answers.
	for _, p := range ix.Pages() {
		if !p.HasBody() {
			continue
		}
		for _, lang := range guideLanguages {
			if text, isErr := appGuideRun(t, Args{"page": p.ID, "language": lang}); isErr || !strings.HasPrefix(text, "# "+p.Title[lang]+"\n\n") {
				t.Errorf("%s (%s): %s", p.ID, lang, text)
			}
		}
	}
}

// A page that does not exist fails naming it and listing the valid ids;
// whats-new fails saying it is each app's release notes.
func TestAppGuideFailures(t *testing.T) {
	text, isErr := appGuideRun(t, Args{"page": "foo"})
	if !isErr || !strings.Contains(text, `"foo"`) {
		t.Fatalf("foo: %v %s", isErr, text)
	}
	for _, p := range servedIndex(t).Pages() {
		if p.HasBody() != strings.Contains(text, p.ID) {
			t.Errorf("foo's failure and %s (body %v): %s", p.ID, p.HasBody(), text)
		}
	}
	text, isErr = appGuideRun(t, Args{"page": "whats-new", "language": "es"})
	if !isErr || !strings.Contains(text, "`whats-new`") || !strings.Contains(text, "release notes") || !strings.Contains(text, "What's new") {
		t.Errorf("whats-new: %v %s", isErr, text)
	}
}

// purchaseFound lists what about buying, prices or the trial a served guide
// carries, by the guide's own rule (guide.PurchaseWord, guide.Amount): the
// index and every page of the index, in every language, as answer gives
// them. Each finding names the page and the language.
func purchaseFound(ix *guide.Index, answer func(page, lang string) (string, bool)) []string {
	var found []string
	check := func(page, lang string) {
		text, isErr := answer(page, lang)
		if isErr {
			found = append(found, fmt.Sprintf("%s (%s) failed: %s", page, lang, text))
			return
		}
		for _, line := range strings.Split(text, "\n") {
			word := guide.PurchaseWord(line)
			if word == "" {
				word = guide.Amount.FindString(line)
			}
			if word != "" {
				found = append(found, fmt.Sprintf("%s (%s): «%s» in %q", page, lang, word, line))
			}
		}
	}
	for _, lang := range guideLanguages {
		check("", lang)
		for _, p := range ix.Pages() {
			if p.HasBody() {
				check(p.ID, lang)
			}
		}
	}
	return found
}

// Nothing app_guide serves is about buying, on any page, in either
// language: the engine's target leaves the purchase blocks out.
func TestAppGuideServesNoPurchase(t *testing.T) {
	found := purchaseFound(servedIndex(t), func(page, lang string) (string, bool) {
		return appGuideRun(t, Args{"page": page, "language": lang})
	})
	for _, f := range found {
		t.Error(f)
	}
}

// The check above catches a purchase block that is not filtered: a source
// with one more purchase block in plans, served whole (the `full` target,
// which keeps purchase blocks), fails naming plans in both languages; the
// engine's target of the same source serves nothing of it.
func TestAppGuidePurchaseCheckCatchesAnUnfilteredBlock(t *testing.T) {
	src, err := guide.Load(guide.Embedded())
	if err != nil {
		t.Fatal(err)
	}
	src.Files[guide.FileName("plans", "en")] += "\n::: desktop purchase\nStart the trial from Settings.\n:::\n"
	src.Files[guide.FileName("plans", "es")] += "\n::: desktop purchase\nEmpieza la prueba gratuita desde Ajustes.\n:::\n"
	serve := func(target string) []string {
		out, err := guide.Generate(src, target)
		if err != nil {
			t.Fatal(err)
		}
		g, err := newAppGuide(out)
		if err != nil {
			t.Fatal(err)
		}
		return purchaseFound(g.index, func(page, lang string) (string, bool) {
			text, err := g.answer(page, lang)
			if err != nil {
				return err.Error(), true
			}
			return text, false
		})
	}
	if found := serve(guideTarget); len(found) > 0 {
		t.Errorf("the engine's target serves purchase content: %v", found)
	}
	found := strings.Join(serve("full"), "\n")
	for _, want := range []string{"plans (en): «trial»", "plans (es): «prueba gratuita»"} {
		if !strings.Contains(found, want) {
			t.Errorf("the check misses %s in:\n%s", want, found)
		}
	}
}

// A block only of the desktop app that is not about buying, the shortcuts
// with Ctrl, is served with its label.
func TestAppGuideLabelsADesktopBlock(t *testing.T) {
	for lang, label := range map[string]string{"en": "**Windows and Linux**", "es": "**Windows y Linux**"} {
		text, _ := appGuideRun(t, Args{"page": "shortcuts", "language": lang})
		at := strings.Index(text, "\n"+label+"\n")
		if at < 0 || !strings.Contains(text[at:], "Ctrl") {
			t.Errorf("shortcuts (%s): no %s block with Ctrl:\n%s", lang, label, text)
		}
	}
}
