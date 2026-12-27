// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package guide

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// edit changes a copy of the source to break one rule.
type edit func(t *testing.T, src *Source)

func appendTo(file, text string) edit {
	return func(t *testing.T, src *Source) {
		if _, ok := src.Files[file]; !ok {
			t.Fatalf("no %s in the source", file)
		}
		src.Files[file] += text + "\n"
	}
}

func replaceIn(file, old, new string) edit {
	return func(t *testing.T, src *Source) {
		if strings.Count(src.Files[file], old) == 0 {
			t.Fatalf("%s has no %q", file, old)
		}
		src.Files[file] = strings.Replace(src.Files[file], old, new, 1)
	}
}

// both applies an edit to the English and the Spanish file, so only the rule under test breaks.
func both(page string, change func(lang string) edit) edit {
	return func(t *testing.T, src *Source) {
		change("en")(t, src)
		change("es")(t, src)
	}
}

func editIndex(change func(ix *Index)) edit {
	return func(t *testing.T, src *Source) { change(&src.Index) }
}

// purchaseBlock is a desktop purchase block, as the source would hold one, added at the end of the
// troubleshooting page in both languages: the source has none, and the rules must still catch one.
const purchaseBlock = "\n::: desktop purchase\n## Buying\n\nOpen the checkout from Settings.\n:::\n"

// withPurchase adds purchaseBlock to the troubleshooting page, then applies change to it.
func withPurchase(change func(lang string) edit) edit {
	return both("troubleshooting", func(lang string) edit {
		return func(t *testing.T, src *Source) {
			appendTo("troubleshooting."+lang+".md", purchaseBlock)(t, src)
			if change != nil {
				change(lang)(t, src)
			}
		}
	})
}

func TestEachRuleCatchesItsBreak(t *testing.T) {
	breaks := []struct {
		name string
		edit edit
		want string
	}{
		// Amounts, web addresses and purchase content: the source carries none of them.
		{"an amount in euros", appendTo("overview.es.md", "Cuesta 3,99 € al mes."), "an amount with a currency"},
		{"an amount in dollars", appendTo("overview.en.md", "It costs $4 a month."), "an amount with a currency"},
		{"an amount in EUR", appendTo("koe.en.md", "34.99 EUR a year."), "an amount with a currency"},
		{"an amount inside a purchase block", withPurchase(func(lang string) edit {
			return replaceIn("troubleshooting."+lang+".md", "Open the checkout", "For 3 € open the checkout")
		}), "an amount with a currency"},
		{"a web address", appendTo("voice.es.md", "Más en https://example.com."), "a web address"},
		{"the trial outside a purchase block", appendTo("koe.en.md", "Start the free trial."), "«trial» speaks of buying"},
		{"a purchase word in Spanish", appendTo("koe.es.md", "Manager, cómpralo: compra."), "«compra» speaks of buying"},
		{"a purchase word in a desktop block that is not purchase", replaceIn("shortcuts.en.md", "::: desktop\n", "::: desktop\nBuy it now.\n"),
			"«Buy» speaks of buying"},
		{"a price in a page title", editIndex(func(ix *Index) { ix.Sections[0].Pages[1].Title["en"] = "Prices" }),
			"«Prices» speaks of buying"},
		{"purchase without desktop", withPurchase(func(lang string) edit {
			return replaceIn("troubleshooting."+lang+".md", "::: desktop purchase\n", "::: mac purchase\n")
		}), "goes only with `desktop`"},
		{"purchase with desktop and another platform", withPurchase(func(lang string) edit {
			return replaceIn("troubleshooting."+lang+".md", "::: desktop purchase\n", "::: desktop android purchase\n")
		}), "goes only with `desktop`"},

		// Blocks.
		{"a block never closed", both("overview", func(lang string) edit { return appendTo("overview."+lang+".md", "::: mac\nText.") }),
			"never closed"},
		{"a close without an open", both("overview", func(lang string) edit { return appendTo("overview."+lang+".md", ":::") }),
			"never opened"},
		{"a block inside a block", withPurchase(func(lang string) edit {
			return replaceIn("troubleshooting."+lang+".md", "::: desktop purchase\n", "::: desktop purchase\n::: desktop\n")
		}), "do not nest"},
		{"an unknown token", both("overview", func(lang string) edit {
			return appendTo("overview."+lang+".md", "::: iphone\nText.\n:::")
		}), "unknown block token `iphone`"},

		// The same outline in English and Spanish.
		{"a heading more in one language", appendTo("tasks.es.md", "## Otra"), "differ in their headings"},
		{"other blocks in one language", replaceIn("shortcuts.es.md", "::: desktop\n", "::: android\n"), "differ in their headings"},

		// Files.
		{"a page without Spanish", func(t *testing.T, src *Source) { delete(src.Files, "plans.es.md") },
			"plans.es.md: missing: the page plans has no `es` text"},
		{"a stray file", func(t *testing.T, src *Source) { src.Files["foo.en.md"] = "Hello.\n" }, "foo.en.md: not a page of index.json"},
		{"a page in a third language", func(t *testing.T, src *Source) { src.Files["koe.fr.md"] = "Bonjour.\n" }, "koe.fr.md: not a page"},
		{"a body for the version history", func(t *testing.T, src *Source) { src.Files["whats-new.en.md"] = "x\n" }, "whats-new.en.md: not a page"},

		// The index.
		{"a title without Spanish", editIndex(func(ix *Index) { delete(ix.Sections[1].Pages[0].Title, "es") }),
			"page projects title has no `es` text"},
		{"a page id other code opens is gone", editIndex(func(ix *Index) {
			s := ix.Sections[1]
			var pages []Page
			for _, p := range s.Pages {
				if p.ID != "mcp" {
					pages = append(pages, p)
				}
			}
			ix.Sections[1].Pages = pages
		}), "the page mcp is missing"},
		{"an unknown platform on a page", editIndex(func(ix *Index) { ix.Sections[0].Pages[0].Platforms = []string{"tv"} }),
			"unknown platform tv"},

		// Links, after filtering for each target.
		{"a link to no page", appendTo("tasks.en.md", "See [x](koe-guide:nowhere)."), "koe-guide:nowhere goes to a page"},
		{"a link to a page the target lacks", editIndex(func(ix *Index) {
			for i, p := range ix.Sections[2].Pages {
				if p.ID == "messaging" {
					ix.Sections[2].Pages[i].Platforms = []string{"desktop"}
				}
			}
		}), "target apple: the link koe-guide:messaging"},
	}
	for _, b := range breaks {
		t.Run(b.name, func(t *testing.T) {
			src := loadSource(t)
			b.edit(t, src)
			problems := Validate(src, Options{Assets: catalog})
			var msgs []string
			for _, p := range problems {
				msgs = append(msgs, p.String())
			}
			all := strings.Join(msgs, "\n")
			if !strings.Contains(all, b.want) {
				t.Errorf("want a problem with %q, got:\n%s", b.want, all)
			}
			if _, err := Generate(src, "full"); err == nil {
				t.Error("Generate rendered a source that breaks a rule")
			}
		})
	}
}

func TestAnIllustrationMustBeInTheCatalog(t *testing.T) {
	src := loadSource(t)
	both("session", func(lang string) edit { return appendTo("session."+lang+".md", "\n![](guide-nowhere)") })(t, src)
	problems := Validate(src, Options{Assets: catalog})
	if len(problems) != 2 || !strings.Contains(problems[0].String(), "the illustration guide-nowhere is not in the asset catalog") {
		t.Fatalf("want the missing illustration in both languages, got %v", problems)
	}

	// An illustration of the catalog passes, reaches Apple and the full guide, and no other target.
	src = loadSource(t)
	both("session", func(lang string) edit { return appendTo("session."+lang+".md", "\n![](guide-tasks)") })(t, src)
	if problems := Validate(src, Options{Assets: catalog}); len(problems) > 0 {
		t.Fatalf("an illustration of the catalog fails: %v", problems)
	}
	if _, err := os.Stat(filepath.Join(catalog, "guide-tasks.imageset")); err != nil {
		t.Fatal(err)
	}
	for target, keeps := range map[string]bool{"apple": true, "full": true, "motor": false, "android": false, "desktop": false} {
		got := strings.Contains(string(generate(t, src, target)["guide-session.en.md"]), "![](guide-tasks)")
		if got != keeps {
			t.Errorf("%s: illustration kept = %v, want %v", target, got, keeps)
		}
	}
}

func TestAPageForSomePlatformsReachesOnlyTheirTargets(t *testing.T) {
	src := loadSource(t)
	// shortcuts is linked from no page, so limiting it breaks no link.
	for si, s := range src.Index.Sections {
		for pi, p := range s.Pages {
			if p.ID == "shortcuts" {
				src.Index.Sections[si].Pages[pi].Platforms = []string{"mac", "desktop"}
			}
		}
	}
	for target, want := range map[string]bool{"apple": true, "desktop": true, "full": true, "android": false} {
		out := generate(t, src, target)
		_, has := out["guide-shortcuts.es.md"]
		ix, _ := out.Index()
		p, inIndex := ix.Page("shortcuts")
		if has != want || inIndex != want {
			t.Errorf("%s: shortcuts in files %v, in index %v, want %v", target, has, inIndex, want)
		}
		if target == "apple" && !(len(p.Platforms) == 1 && p.Platforms[0] == "mac") {
			t.Errorf("apple: the page's platforms are %v, want only mac", p.Platforms)
		}
	}
}

// A purchase block reaches only the targets with purchase content: the desktop app and the whole guide.
func TestAPurchaseBlockReachesOnlyPurchaseTargets(t *testing.T) {
	src := loadSource(t)
	withPurchase(nil)(t, src)
	if problems := Validate(src, Options{Assets: catalog}); len(problems) > 0 {
		t.Fatalf("a purchase block fails: %v", problems)
	}
	for target, want := range map[string]bool{"apple": false, "android": false, "motor": false, "desktop": true, "full": true} {
		page := string(generate(t, src, target)["guide-troubleshooting.en.md"])
		if got := strings.Contains(page, "Open the checkout"); got != want {
			t.Errorf("%s: purchase content kept = %v, want %v", target, got, want)
		}
	}
}
