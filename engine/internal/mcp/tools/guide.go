// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/guide"
)

// The app_guide tool: KoeCode's guide for the agents, from the guide's single
// source (the koecode.ai/guide package, which embeds it). The engine renders
// the package's `motor` target, the whole guide with every platform's blocks
// labelled, without purchase content and in plain Markdown, once, from the
// source built into the binary: it reads no file of the user's or of a
// checkout. The texts the tool adds around the guide's (the index's hint,
// its failures) are for the agent, in English like every tool's.

// guideTarget is the guide's target app_guide serves.
const guideTarget = "motor"

// guideDefaultLanguage is the language of a call without `language`, or with
// one the guide does not have, as the apps fall back.
const guideDefaultLanguage = "en"

// loadGuide renders the served guide the first time a call needs it. The
// source is the package's own, checked by its tests and the engine's, so a
// failure here is a broken build, which the call reports.
var loadGuide = sync.OnceValues(func() (*appGuide, error) {
	out, err := guide.Render(guideTarget)
	if err != nil {
		return nil, err
	}
	return newAppGuide(out)
})

// appGuide is a rendered guide as app_guide serves it.
type appGuide struct {
	index *guide.Index
	out   guide.Output
}

// newAppGuide serves a rendered target of the guide.
func newAppGuide(out guide.Output) (*appGuide, error) {
	ix, err := out.Index()
	if err != nil {
		return nil, fmt.Errorf("the guide's index: %w", err)
	}
	return &appGuide{index: ix, out: out}, nil
}

func (t *Tools) addGuideTools() {
	t.funcs["app_guide"] = tool("app_guide", toolSpec{}, func(_ Call, args Args) (*koewire.McpCallResult, error) {
		g, err := loadGuide()
		if err != nil {
			return nil, err
		}
		text, err := g.answer(args.str("page"), args.str("language"))
		if err != nil {
			return nil, err
		}
		return Text(text), nil
	})
}

// answer is app_guide's text: the index without page, else the page.
func (g *appGuide) answer(page, language string) (string, error) {
	lang := g.language(language)
	id := strings.ToLower(strings.TrimSpace(page))
	if id == "" {
		return g.indexText(lang), nil
	}
	return g.pageText(id, lang)
}

// language is the guide's language for a `language` argument: the guide's
// language its primary subtag names ("es", "es-ES"), else the default.
func (g *appGuide) language(arg string) string {
	tag := strings.ToLower(strings.TrimSpace(arg))
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		tag = tag[:i]
	}
	if tag != "" && slices.Contains(g.index.Languages, tag) {
		return tag
	}
	return guideDefaultLanguage
}

// body is a page's text in a language, or in the default language when the
// output lacks it; "" when the page has no text left (only purchase
// content, which the target drops).
func (g *appGuide) body(id, lang string) string {
	data, ok := g.out[guide.OutputName(id, lang)]
	if !ok {
		data = g.out[guide.OutputName(id, guideDefaultLanguage)]
	}
	return strings.TrimSpace(string(data))
}

// title is a page's or a section's title in a language, or in the default
// language when it lacks one.
func title(t guide.Text, lang string) string {
	if s := t[lang]; s != "" {
		return s
	}
	return t[guideDefaultLanguage]
}

// served are the pages the tool serves, in the index's order: those with
// text in the language.
func (g *appGuide) served(s guide.Section, lang string) []guide.Page {
	var out []guide.Page
	for _, p := range s.Pages {
		if p.HasBody() && g.body(p.ID, lang) != "" {
			out = append(out, p)
		}
	}
	return out
}

// ids are the ids of every page served, in order.
func (g *appGuide) ids(lang string) []string {
	var out []string
	for _, s := range g.index.Sections {
		for _, p := range g.served(s, lang) {
			out = append(out, p.ID)
		}
	}
	return out
}

// indexText is the index: each section with pages, in order, with the id
// and title of each page, then how to ask for one.
func (g *appGuide) indexText(lang string) string {
	var b strings.Builder
	for _, s := range g.index.Sections {
		pages := g.served(s, lang)
		if len(pages) == 0 {
			continue
		}
		fmt.Fprintf(&b, "## %s\n\n", title(s.Title, lang))
		for _, p := range pages {
			fmt.Fprintf(&b, "- `%s`: %s\n", p.ID, title(p.Title, lang))
		}
		b.WriteString("\n")
	}
	b.WriteString("Ask for a page with `page` set to its id, and the same `language`.")
	return b.String()
}

// pageText is a page: its title, then its text.
func (g *appGuide) pageText(id, lang string) (string, error) {
	p, ok := g.index.Page(id)
	if ok && !p.HasBody() {
		return "", toolFailure(fmt.Sprintf("`%s` (%s) is not a page of the guide: it is each app's release notes, "+
			"which the app builds itself. Tell the user to look at What's new in their app.", id, title(p.Title, lang)))
	}
	body := ""
	if ok {
		body = g.body(id, lang)
	}
	if body == "" {
		return "", toolFailure(fmt.Sprintf("the guide has no page %q. Its pages: %s.", id, strings.Join(g.ids(lang), ", ")))
	}
	return "# " + title(p.Title, lang) + "\n\n" + body + "\n", nil
}
