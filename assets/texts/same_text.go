// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// SameTextGroup is a set of interface keys whose English is the same text once normalized (SameText): a
// piece of interface that may have two names. A key that stays apart says why in its x-same-text-reason.
type SameTextGroup struct {
	// Text is the normalized English the keys share.
	Text string
	// Entries are the keys, in key order.
	Entries []*Entry
}

// Reasoned tells whether every key of the group says why it stays apart.
func (g SameTextGroup) Reasoned() bool {
	for _, e := range g.Entries {
		if e.SameTextReason == "" {
			return false
		}
	}
	return true
}

// SameText is the normalized English of a key, which SameTextGroups compares: lowercase, every run of
// characters that are neither letters nor digits (spaces, punctuation, «…» and "...", quotes, a final
// colon) as one space, each argument as {} without its name, and a plural as {plural …} with its forms in
// CLDR order. ok is false for a format with no letter outside its arguments ("{count}/{total}"), which the
// report leaves out.
func SameText(nodes []Node) (text string, ok bool) {
	var b strings.Builder
	letters := sameText(nodes, &b)
	return strings.TrimSpace(b.String()), letters
}

// sameText writes the normalized words of nodes into b, each followed by a space, and tells whether a
// literal text has a letter.
func sameText(nodes []Node, b *strings.Builder) bool {
	letters := false
	for _, n := range nodes {
		switch n.Kind {
		case TextNode:
			word := false
			for _, r := range strings.ToLower(n.Text) {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					if unicode.IsLetter(r) {
						letters = true
					}
					b.WriteRune(r)
					word = true
					continue
				}
				if word {
					b.WriteByte(' ')
					word = false
				}
			}
			if word {
				b.WriteByte(' ')
			}
		case ArgNode, PoundNode:
			b.WriteString("{} ")
		case PluralNode:
			b.WriteString("{plural ")
			forms := map[string][]Node{}
			for _, f := range n.Forms {
				forms[f.Category] = f.Nodes
			}
			for _, c := range PluralCategories {
				if f, ok := forms[c]; ok {
					b.WriteString(c + ": ")
					if sameText(f, b) {
						letters = true
					}
				}
			}
			b.WriteString("} ")
		}
	}
	return letters
}

// SameTextGroups lists every group of two or more interface keys with the same normalized English
// (SameText), in the order of each group's first key. Engine codes are not in it: their English is the
// engine's.
func SameTextGroups(cat *Catalog) []SameTextGroup {
	byText := map[string][]*Entry{}
	var order []string
	for _, e := range cat.AllEntries() {
		nodes, ok := e.Nodes[Template]
		if !ok {
			continue
		}
		text, ok := SameText(nodes)
		if !ok {
			continue
		}
		if byText[text] == nil {
			order = append(order, text)
		}
		byText[text] = append(byText[text], e)
	}
	var out []SameTextGroup
	for _, text := range order {
		if es := byText[text]; len(es) > 1 {
			out = append(out, SameTextGroup{Text: text, Entries: es})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Entries[0].Key < out[j].Entries[0].Key })
	return out
}

// checkSameTextReasons fails on a reason that no longer explains anything: x-same-text-reason on a key
// that is in no group.
func checkSameTextReasons(cat *Catalog) Problems {
	grouped := map[string]bool{}
	for _, g := range SameTextGroups(cat) {
		for _, e := range g.Entries {
			grouped[e.Key] = true
		}
	}
	var probs Problems
	for _, e := range cat.AllEntries() {
		if e.SameTextReason != "" && !grouped[e.Key] {
			probs = append(probs, Problem{File: FileName(e.Area, Template), Key: e.Key, Msg: "x-same-text-reason, but no other key has its English text: remove the reason"})
		}
	}
	return probs
}

// SameTextReport is the report of `texts check`: each group whose keys all say why they stay apart, with
// their reasons, then, apart, each group with a key that does not.
func SameTextReport(groups []SameTextGroup) []string {
	var with, without []string
	for _, g := range groups {
		names := make([]string, len(g.Entries))
		for i, e := range g.Entries {
			names[i] = e.Key
		}
		head := fmt.Sprintf("«%s»: %s", g.Entries[0].Text[Template], strings.Join(names, ", "))
		if g.Reasoned() {
			with = append(with, "same text: "+head)
			for _, e := range g.Entries {
				with = append(with, fmt.Sprintf("  %s: %s", e.Key, e.SameTextReason))
			}
			continue
		}
		var missing []string
		for _, e := range g.Entries {
			if e.SameTextReason == "" {
				missing = append(missing, e.Key)
			}
		}
		line := "same text without a reason: " + head
		if len(missing) < len(g.Entries) {
			line += " (no x-same-text-reason: " + strings.Join(missing, ", ") + ")"
		}
		without = append(without, line)
	}
	return append(with, without...)
}
