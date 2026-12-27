// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package guide

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Target is what a guide is rendered for. Its rules are packaging, so they live here and not in the index.
type Target struct {
	ID string
	// Platforms the target serves; nil means every platform of the index.
	Platforms []string
	// Purchase tells whether the target gets the `purchase` blocks.
	Purchase bool
	// Symbols keeps the inline `![](sf:…)` icons; without it they go away without a trace.
	Symbols bool
	// Assets keeps the `![](asset)` lines of extra illustrations; without it they are dropped.
	Assets bool
	// PageIDs writes a link to another page, `[text](koe-guide:<page>)`, as its text and the page's id,
	// «text (→ `<page>`)», for a reader that asks for pages by id instead of following links.
	PageIDs bool
}

// The targets. Apple (Mac, iPhone, iPad, with the Apple Watch's blocks) and Android never get purchase
// content (App Store 3.1.3(f), Google Play); the desktop app (Windows and Linux) does. The desktop app does
// not draw SF Symbols nor extra illustrations, and Android draws neither. `full` is the whole guide with
// every platform's blocks labelled, and `motor` is `full` without purchase content and in plain Markdown,
// for the engine's app_guide tool: its readers are agents, which draw no icon and ask for pages by id.
var targets = []Target{
	{ID: "apple", Platforms: []string{"mac", "ios", "watch"}, Symbols: true, Assets: true},
	{ID: "android", Platforms: []string{"android"}},
	{ID: "desktop", Platforms: []string{"desktop"}, Purchase: true},
	{ID: "full", Purchase: true, Symbols: true, Assets: true},
	{ID: "motor", PageIDs: true},
}

// Targets lists the ids of every target.
func Targets() []string {
	ids := make([]string, len(targets))
	for i, t := range targets {
		ids[i] = t.ID
	}
	return ids
}

// LookupTarget finds a target by id.
func LookupTarget(id string) (Target, bool) {
	for _, t := range targets {
		if t.ID == id {
			return t, true
		}
	}
	return Target{}, false
}

// platformsOf resolves the platforms a target serves, in the index's order.
func (t Target) platformsOf(ix *Index) []string {
	var out []string
	for _, p := range ix.Platforms {
		if t.Platforms == nil || contains(t.Platforms, p.ID) {
			out = append(out, p.ID)
		}
	}
	return out
}

// pagePlatforms are the platforms of the target a page reaches; none means the page is not in the target.
func pagePlatforms(p Page, served []string) []string {
	if p.Platforms == nil {
		return served
	}
	return intersect(served, p.Platforms)
}

// Generate checks the source (every rule but the illustrations, which need the asset catalog: see Validate)
// and renders a target.
func Generate(src *Source, target string) (Output, error) {
	t, ok := LookupTarget(target)
	if !ok {
		return nil, fmt.Errorf("guide: unknown target %q (targets: %s)", target, strings.Join(Targets(), ", "))
	}
	if problems := Validate(src, Options{}); len(problems) > 0 {
		return nil, problemsError(problems)
	}
	pages, _ := parseAll(src)
	return render(src, pages, t), nil
}

// problemsError joins problems into one error, one per line.
func problemsError(problems []Problem) error {
	msgs := make([]string, len(problems))
	for i, p := range problems {
		msgs[i] = p.String()
	}
	return errors.New(strings.Join(msgs, "\n"))
}

// parseAll parses every page file of the index that exists, by file name.
func parseAll(src *Source) (map[string]*parsedPage, []Problem) {
	platforms := map[string]bool{}
	for _, p := range src.Index.Platforms {
		platforms[p.ID] = true
	}
	out := map[string]*parsedPage{}
	var problems []Problem
	for _, p := range src.Index.Pages() {
		if !p.HasBody() {
			continue
		}
		for _, lang := range src.Index.Languages {
			name := FileName(p.ID, lang)
			text, ok := src.Files[name]
			if !ok {
				continue
			}
			page, probs := parsePage(name, text, platforms)
			out[name] = page
			problems = append(problems, probs...)
		}
	}
	return out, problems
}

// render writes a target's output from parsed pages. It assumes the source passed the checks.
func render(src *Source, pages map[string]*parsedPage, t Target) Output {
	served := t.platformsOf(&src.Index)
	out := Output{}
	index := Index{
		Schema:    src.Index.Schema,
		Target:    t.ID,
		Languages: src.Index.Languages,
	}
	for _, p := range src.Index.Platforms {
		if contains(served, p.ID) {
			index.Platforms = append(index.Platforms, p)
		}
	}
	for _, s := range src.Index.Sections {
		section := Section{ID: s.ID, Title: s.Title}
		for _, p := range s.Pages {
			reach := pagePlatforms(p, served)
			if len(reach) == 0 {
				continue
			}
			if p.Platforms != nil {
				p.Platforms = reach
			}
			section.Pages = append(section.Pages, p)
			if !p.HasBody() {
				continue
			}
			for _, lang := range src.Index.Languages {
				page := pages[FileName(p.ID, lang)]
				out[OutputName(p.ID, lang)] = []byte(renderPage(page, &src.Index, t, reach, lang))
			}
		}
		if len(section.Pages) > 0 {
			index.Sections = append(index.Sections, section)
		}
	}
	data, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		panic(err) // the index is plain data: it always marshals
	}
	out[OutputIndexFile] = append(data, '\n')
	return out
}

var (
	// An inline SF Symbol, with the spaces around it so that removing it leaves one, or with the
	// parentheses around it when it is alone in them («**Close session** (![](sf:xmark.circle))»).
	inlineSymbol = regexp.MustCompile(` ?\(!\[[^\]]*\]\(sf:[^)\s]*\)\)|( ?)!\[[^\]]*\]\(sf:[^)\s]*\)( ?)`)
	// A line that is only an extra illustration, `![](asset-name)`.
	assetLine = regexp.MustCompile(`^\s*!\[[^\]]*\]\(([^)\s]+)\)\s*$`)
	// A whole link to a page of the guide, with its text and the page's id.
	pageLink = regexp.MustCompile(`\[([^\]]*)\]\(koe-guide:([^)\s]*)\)`)
)

// pageIDLink is how a target with PageIDs writes the target of a link to a page.
func pageIDLink(page string) string { return " (→ `" + page + "`)" }

// stripSymbols removes the inline SF Symbols of a line without leaving double spaces.
func stripSymbols(line string) string {
	if !inlineSymbol.MatchString(line) {
		return line
	}
	return strings.TrimRight(inlineSymbol.ReplaceAllStringFunc(line, func(m string) string {
		if strings.HasPrefix(m, " ") && strings.HasSuffix(m, " ") {
			return " "
		}
		return ""
	}), " \t")
}

// assetOf returns the asset an illustration line shows, or "" when the line is not one.
func assetOf(line string) string {
	m := assetLine.FindStringSubmatch(line)
	if m == nil || strings.HasPrefix(m[1], "sf:") {
		return ""
	}
	return m[1]
}

// blockReaches tells whether a block goes to a target that serves these platforms.
func blockReaches(b *block, t Target, served []string) bool {
	if b.purchase && !t.Purchase {
		return false
	}
	return len(intersect(served, b.platforms)) > 0
}

// blockLabel is the line naming the platforms of a block, in a target that serves more platforms than the
// block covers; "" when the target needs no label.
func blockLabel(b *block, ix *Index, served []string, lang string) string {
	in := intersect(served, b.platforms)
	if len(in) == len(served) {
		return ""
	}
	labels := make([]string, len(in))
	for i, id := range in {
		p, _ := ix.platform(id)
		labels[i] = p.Label[lang]
	}
	return "**" + strings.Join(labels, ", ") + "**"
}

// renderPage renders a page for a target: the blocks the target does not get are dropped, the others lose
// their fences and, in a target serving several platforms, get the label of their platforms. A label goes
// on its own paragraph at the start of the block, or after the block's `##` heading when the block starts
// with one.
func renderPage(page *parsedPage, ix *Index, t Target, served []string, lang string) string {
	var out []string
	emit := func(lines ...string) { out = append(out, lines...) }
	label := ""           // label waiting to be written
	afterHeading := false // the label goes after the block's heading
	headingDone := false  // the heading of the block was written: the next non-blank line decides
	for i, l := range page.lines {
		if l.block != nil && !blockReaches(l.block, t, served) {
			continue
		}
		if l.fence {
			if l.block.open == l.n {
				label = blockLabel(l.block, ix, served, lang)
				afterHeading, headingDone = false, false
				if label != "" && strings.HasPrefix(firstText(page.lines[i+1:], l.block), "## ") {
					afterHeading = true
				} else if label != "" {
					emit("", label, "")
					label = ""
				}
			} else if label != "" { // a block that was only its heading
				emit("", label, "")
				label = ""
			}
			continue
		}
		text := l.text
		if !t.Symbols {
			text = stripSymbols(text)
		}
		if !t.Assets && assetOf(text) != "" {
			continue
		}
		if t.PageIDs {
			text = pageLink.ReplaceAllString(text, "$1"+pageIDLink("$2"))
		}
		if label != "" && afterHeading {
			switch {
			case !headingDone && strings.HasPrefix(text, "## "):
				emit(text)
				headingDone = true
				continue
			case strings.TrimSpace(text) == "":
				emit(text)
				continue
			default:
				emit("", label, "")
				label = ""
			}
		}
		emit(text)
	}
	return tidy(out)
}

// firstText is the first non-blank line of a block after its opening fence.
func firstText(lines []pageLine, b *block) string {
	for _, l := range lines {
		if l.block != b || l.fence {
			return ""
		}
		if strings.TrimSpace(l.text) != "" {
			return l.text
		}
	}
	return ""
}

// tidy joins lines with no blank line at the start or end, no run of blank lines, and a final newline.
func tidy(lines []string) string {
	var b strings.Builder
	blank := true
	pending := false
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			pending = !blank
			continue
		}
		if pending {
			b.WriteString("\n")
			pending = false
		}
		b.WriteString(l)
		b.WriteString("\n")
		blank = false
	}
	return b.String()
}

// WriteDir replaces a folder with a target's output: the folder is removed first, so a page taken out of
// the source does not stay behind.
func WriteDir(dir string, out Output) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range out.Names() {
		if err := os.WriteFile(filepath.Join(dir, name), out[name], 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Equal tells whether two outputs have the same files with the same bytes.
func (o Output) Equal(other Output) bool {
	if len(o) != len(other) {
		return false
	}
	for name, data := range o {
		if !bytes.Equal(data, other[name]) {
			return false
		}
	}
	return true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// intersect keeps the items of a that are in b, in a's order.
func intersect(a, b []string) []string {
	var out []string
	for _, x := range a {
		if contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}
