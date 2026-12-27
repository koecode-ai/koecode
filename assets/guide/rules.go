// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package guide

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Options of Validate.
type Options struct {
	// Assets is the illustrations' asset catalog folder (apple/Shared/Assets.xcassets/Guide): every
	// `![](asset)` line must name one of its imagesets. Empty skips that rule.
	Assets string
}

// Page ids other code depends on: the «?» of the project screens (plans, knowledge, mcp), the first-steps
// page and the version history the apps build.
var requiredPages = []string{"quickstart", "plans", "knowledge", "mcp", "whats-new"}

var (
	// Amount matches an amount with a currency: no target may carry one.
	Amount = regexp.MustCompile(`(?:[€$]|\b(?:EUR|USD))\s?\d|\d\s?(?:[€$]|(?:EUR|USD)\b)`)
	// URL matches a web address with a scheme: no target may carry one.
	URL = regexp.MustCompile(`(?i)https?://`)
	// Purchase matches words about buying, prices, subscribing or a trial. Outside a
	// `purchase` block they would reach the Apple and Android apps (App Store 3.1.3(f), Google Play).
	Purchase = regexp.MustCompile(`(?i)\b(?:trials?|buy\w*|purchas\w*|subscrib\w*|pric(?:e|es|ing)|prueba de` +
		`|pruebas? gratu\w*|prueba gratis|periodo de prueba|compra|comprar|compras|suscr[ií]b\w*|precios?)\b`)
)

// purchaseAllowed are phrases that match Purchase but are not about buying: the voice check of the
// settings is «Prueba de voz» in Spanish.
var purchaseAllowed = []string{"prueba de voz"}

// PurchaseWord returns the first word of a line about buying, prices or the trial, or "".
func PurchaseWord(line string) string {
	lower := strings.ToLower(line)
	for _, m := range Purchase.FindAllStringIndex(line, -1) {
		allowed := false
		for _, a := range purchaseAllowed {
			if strings.HasPrefix(lower[m[0]:], a) {
				allowed = true
			}
		}
		if !allowed {
			return line[m[0]:m[1]]
		}
	}
	return ""
}

// Validate checks every rule of the source and returns what breaks them, in a stable order.
func Validate(src *Source, opt Options) []Problem {
	var problems []Problem
	add := func(p ...Problem) { problems = append(problems, p...) }
	add(checkIndex(&src.Index)...)
	add(checkFiles(src)...)
	pages, probs := parseAll(src)
	add(probs...)
	langs := src.Index.Languages
	for _, p := range src.Index.Pages() {
		if !p.HasBody() {
			continue
		}
		for _, lang := range langs {
			if page := pages[FileName(p.ID, lang)]; page != nil {
				add(checkText(page)...)
				if opt.Assets != "" {
					add(checkAssets(page, opt.Assets)...)
				}
			}
		}
		add(checkParity(p.ID, langs, pages)...)
	}
	// The links are checked on what each target gets, which only makes sense on a source that parses.
	if len(problems) == 0 {
		for _, t := range targets {
			linked := t
			linked.PageIDs = false // a target that writes links as page ids has its links checked too
			add(checkLinks(render(src, pages, linked), t)...)
		}
	}
	return problems
}

// checkIndex checks the index: schema, languages, platforms, sections and pages.
func checkIndex(ix *Index) []Problem {
	var problems []Problem
	bad := func(format string, args ...any) {
		problems = append(problems, Problem{File: IndexFile, Msg: fmt.Sprintf(format, args...)})
	}
	if ix.Schema != Schema {
		bad("schema is %d; this generator reads schema %d", ix.Schema, Schema)
	}
	if len(ix.Languages) == 0 || ix.Languages[0] != "en" {
		bad("languages must start with `en`, the fallback language")
	}
	texts := func(what string, t Text) {
		for _, lang := range ix.Languages {
			if strings.TrimSpace(t[lang]) == "" {
				bad("%s has no `%s` text", what, lang)
			}
		}
		for lang, s := range t {
			if !contains(ix.Languages, lang) {
				bad("%s has a text in `%s`, which is not one of the languages", what, lang)
			}
			if Amount.MatchString(s) || URL.MatchString(s) {
				bad("%s: an amount with a currency or a web address: %s", what, s)
			}
			if w := PurchaseWord(s); w != "" {
				bad("%s: «%s» speaks of buying, prices or the trial: %s", what, w, s)
			}
		}
	}
	platforms := map[string]bool{}
	for _, p := range ix.Platforms {
		if p.ID == "" || p.ID == PurchaseToken || platforms[p.ID] {
			bad("platform id %q is empty, repeated or reserved", p.ID)
		}
		platforms[p.ID] = true
		texts("platform "+p.ID+" label", p.Label)
	}
	for _, t := range targets {
		for _, id := range t.Platforms {
			if !platforms[id] {
				bad("the target %s serves the platform %s, which is not in the index", t.ID, id)
			}
		}
	}
	sections, pages := map[string]bool{}, map[string]bool{}
	for _, s := range ix.Sections {
		if s.ID == "" || sections[s.ID] {
			bad("section id %q is empty or repeated", s.ID)
		}
		sections[s.ID] = true
		texts("section "+s.ID+" title", s.Title)
		if len(s.Pages) == 0 {
			bad("section %s has no pages", s.ID)
		}
		for _, p := range s.Pages {
			if p.ID == "" || pages[p.ID] || strings.ContainsAny(p.ID, "./ ") {
				bad("page id %q is empty, repeated or not a plain id", p.ID)
			}
			pages[p.ID] = true
			texts("page "+p.ID+" title", p.Title)
			if p.Symbol == "" {
				bad("page %s has no symbol", p.ID)
			}
			if p.Platforms != nil && len(p.Platforms) == 0 {
				bad("page %s has an empty platforms list: leave it out to send the page everywhere", p.ID)
			}
			for _, id := range p.Platforms {
				if !platforms[id] {
					bad("page %s: unknown platform %s", p.ID, id)
				}
			}
		}
	}
	for _, id := range requiredPages {
		if !pages[id] {
			bad("the page %s is missing: other code opens it", id)
		}
	}
	return problems
}

// checkFiles checks that every page with a body has a file in each language, and that there is no other
// file in the source.
func checkFiles(src *Source) []Problem {
	var problems []Problem
	expected := map[string]bool{}
	for _, p := range src.Index.Pages() {
		if !p.HasBody() {
			continue
		}
		for _, lang := range src.Index.Languages {
			name := FileName(p.ID, lang)
			expected[name] = true
			if _, ok := src.Files[name]; !ok {
				problems = append(problems, Problem{File: name, Msg: fmt.Sprintf(
					"missing: the page %s has no `%s` text, so no target can build it", p.ID, lang)})
			}
		}
	}
	var stray []string
	for name := range src.Files {
		if !expected[name] {
			stray = append(stray, name)
		}
	}
	sort.Strings(stray)
	for _, name := range stray {
		problems = append(problems, Problem{File: name, Msg: "not a page of index.json in one of its languages: " +
			"add the page to the index or remove the file"})
	}
	return problems
}

// checkText checks amounts, web addresses, and purchase words outside `purchase` blocks.
func checkText(page *parsedPage) []Problem {
	var problems []Problem
	for _, l := range page.lines {
		if l.fence {
			continue
		}
		at := func(msg string) {
			problems = append(problems, Problem{File: page.file, Line: l.n, Msg: msg + ": " + strings.TrimSpace(l.text)})
		}
		if Amount.MatchString(l.text) {
			at("an amount with a currency")
		}
		if URL.MatchString(l.text) {
			at("a web address")
		}
		if l.block == nil || !l.block.purchase {
			if w := PurchaseWord(l.text); w != "" {
				at(fmt.Sprintf("«%s» speaks of buying, prices or the trial outside a `::: desktop %s` block",
					w, PurchaseToken))
			}
		}
	}
	return problems
}

// structure is the outline of a page that must be the same in every language: its `##` headings and its
// block fences with their tokens, in order.
func structure(page *parsedPage) []pageLine {
	var out []pageLine
	for _, l := range page.lines {
		if l.fence || strings.HasPrefix(l.text, "## ") {
			out = append(out, l)
		}
	}
	return out
}

func structureKey(l pageLine) string {
	if l.fence {
		return strings.Join(strings.Fields(l.text), " ")
	}
	return "## heading"
}

// checkParity checks that every language of a page has the same headings and blocks, in the
// same order, as the first language.
func checkParity(id string, langs []string, pages map[string]*parsedPage) []Problem {
	base := pages[FileName(id, langs[0])]
	if base == nil {
		return nil
	}
	want := structure(base)
	var problems []Problem
	for _, lang := range langs[1:] {
		page := pages[FileName(id, lang)]
		if page == nil {
			continue
		}
		got := structure(page)
		for i := 0; i < len(want) || i < len(got); i++ {
			if i < len(want) && i < len(got) && structureKey(want[i]) == structureKey(got[i]) {
				continue
			}
			msg := fmt.Sprintf("the %s and %s files differ in their headings or blocks: ", langs[0], lang)
			switch {
			case i >= len(got):
				msg += fmt.Sprintf("%s:%d has «%s» and %s has nothing more", base.file, want[i].n,
					strings.TrimSpace(want[i].text), page.file)
				problems = append(problems, Problem{File: page.file, Msg: msg})
			case i >= len(want):
				msg += fmt.Sprintf("«%s» has nothing matching in %s", strings.TrimSpace(got[i].text), base.file)
				problems = append(problems, Problem{File: page.file, Line: got[i].n, Msg: msg})
			default:
				msg += fmt.Sprintf("«%s» here, «%s» at %s:%d", strings.TrimSpace(got[i].text),
					strings.TrimSpace(want[i].text), base.file, want[i].n)
				problems = append(problems, Problem{File: page.file, Line: got[i].n, Msg: msg})
			}
			break
		}
	}
	return problems
}

// checkAssets checks that every illustration line names an imageset of the asset catalog.
func checkAssets(page *parsedPage, catalog string) []Problem {
	var problems []Problem
	for _, l := range page.lines {
		name := assetOf(l.text)
		if name == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(catalog, name+".imageset")); err != nil || !info.IsDir() {
			problems = append(problems, Problem{File: page.file, Line: l.n, Msg: fmt.Sprintf(
				"the illustration %s is not in the asset catalog %s", name, catalog)})
		}
	}
	return problems
}

// guideLink matches a link to a page of the guide.
var guideLink = regexp.MustCompile(`\(koe-guide:([^)\s]*)\)`)

// checkLinks checks that every `koe-guide:` link of a target's pages goes to a page the target has.
func checkLinks(out Output, t Target) []Problem {
	has := map[string]bool{}
	for name := range out {
		if strings.HasPrefix(name, "guide-") && strings.HasSuffix(name, ".md") {
			id := strings.TrimPrefix(name, "guide-")
			has[id[:strings.Index(id, ".")]] = true
		}
	}
	// Pages without a body (the version history) can be linked too: they are in the target's index.
	if ix, err := outputIndex(out); err == nil {
		for _, p := range ix.Pages() {
			has[p.ID] = true
		}
	}
	var problems []Problem
	for _, name := range out.Names() {
		if name == OutputIndexFile {
			continue
		}
		for i, line := range strings.Split(string(out[name]), "\n") {
			for _, m := range guideLink.FindAllStringSubmatch(line, -1) {
				if !has[m[1]] {
					problems = append(problems, Problem{File: name, Line: i + 1, Msg: fmt.Sprintf(
						"target %s: the link koe-guide:%s goes to a page this target does not have", t.ID, m[1])})
				}
			}
		}
	}
	return problems
}
