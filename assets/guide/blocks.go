// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package guide

import (
	"fmt"
	"strings"
)

// PurchaseToken marks purchase content: it may only go with the desktop platform (`::: desktop purchase`),
// and only the desktop target and the full guide get it.
const PurchaseToken = "purchase"

// blockFence opens a block when followed by tokens and closes it when alone on its line.
const blockFence = ":::"

// block is a `::: <tokens>` … `:::` block of a page, by its line numbers (1-based).
type block struct {
	open, close int
	tokens      []string
	platforms   []string
	purchase    bool
}

// pageLine is one line of a page with the block it is in; fence lines have fence set and are never output.
type pageLine struct {
	n     int
	text  string
	block *block
	fence bool
}

// parsedPage is a page split into lines and blocks.
type parsedPage struct {
	file   string
	lines  []pageLine
	blocks []*block
}

// Problem is a broken rule, with the file and line (0 when it is about the whole file) where it is.
type Problem struct {
	File string
	Line int
	Msg  string
}

func (p Problem) String() string {
	switch {
	case p.File == "":
		return p.Msg
	case p.Line == 0:
		return p.File + ": " + p.Msg
	default:
		return fmt.Sprintf("%s:%d: %s", p.File, p.Line, p.Msg)
	}
}

// isFence tells whether a line is a block fence, and returns the tokens after it.
func isFence(line string) (bool, []string) {
	if !strings.HasPrefix(line, blockFence) {
		return false, nil
	}
	rest := line[len(blockFence):]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return false, nil
	}
	return true, strings.Fields(rest)
}

// parsePage splits a page into lines and blocks. Blocks do not nest; every token must be a platform of the
// index or `purchase`, and `purchase` goes only with `desktop`.
func parsePage(file, text string, platforms map[string]bool) (*parsedPage, []Problem) {
	var problems []Problem
	bad := func(n int, format string, args ...any) {
		problems = append(problems, Problem{File: file, Line: n, Msg: fmt.Sprintf(format, args...)})
	}
	page := &parsedPage{file: file}
	var open *block
	for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		n := i + 1
		fence, tokens := isFence(line)
		if !fence {
			page.lines = append(page.lines, pageLine{n: n, text: line, block: open})
			continue
		}
		if len(tokens) == 0 {
			if open == nil {
				bad(n, "a `:::` closes a block that was never opened")
			} else {
				open.close = n
				page.lines = append(page.lines, pageLine{n: n, text: line, block: open, fence: true})
				open = nil
			}
			continue
		}
		if open != nil {
			bad(n, "a block opens inside the block of line %d: blocks do not nest", open.open)
			open.close = n
			open = nil
		}
		b := &block{open: n, tokens: tokens}
		seen := map[string]bool{}
		for _, t := range tokens {
			switch {
			case seen[t]:
				bad(n, "the token `%s` is repeated", t)
			case t == PurchaseToken:
				b.purchase = true
			case platforms[t]:
				b.platforms = append(b.platforms, t)
			default:
				bad(n, "unknown block token `%s`: use the platform ids of index.json or `%s`", t, PurchaseToken)
			}
			seen[t] = true
		}
		if b.purchase && (len(b.platforms) != 1 || b.platforms[0] != "desktop") {
			bad(n, "`%s` goes only with `desktop` (`::: desktop %s`): only the desktop app may tell how to buy",
				PurchaseToken, PurchaseToken)
		}
		page.blocks = append(page.blocks, b)
		page.lines = append(page.lines, pageLine{n: n, text: line, block: b, fence: true})
		open = b
	}
	if open != nil {
		bad(open.open, "the block opened here is never closed with a `:::` line")
		open.close = len(page.lines) + 1
	}
	return page, problems
}
