// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tasks

import (
	"cmp"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// A scope's list grows without end, and a frame does not: a list goes out
// a page at a time, its tasks without their long texts (Summary), in the
// order a board shows them (boardOrder). Get gives one task whole.

// Limits of a page (task.list's limit).
const (
	DefaultPage = 100
	MaxPage     = 200
)

// excerptRunes is how much of a resolution Summary keeps: what a board's
// card shows of it.
const excerptRunes = 280

// MaxTaskText is the most the texts of one task may take in a frame
// (rpc.TextCost): a whole task always fits in one, in an answer, in an event
// and in a tool's result, whose text is JSON inside the frame's.
const MaxTaskText = koewire.MaxFrameBytes / 4

// taskOverhead is what a task takes in a frame besides its texts: its keys,
// its id, its dates and its enums.
const taskOverhead = 400

// pageOverhead is what a page takes besides its tasks and its areas.
const pageOverhead = 1 << 10

var (
	// ErrBadCursor: a cursor no page gave.
	ErrBadCursor = errors.New("tasks: malformed cursor")
	// ErrTooLong: the task's texts together pass MaxTaskText.
	ErrTooLong = fmt.Errorf("tasks: the task's title, notes and resolution are too long: together they may take %d KB", MaxTaskText>>10)
)

// PageQuery is what Page takes.
type PageQuery struct {
	Filter Filter
	// Cursor is the Cursor of the page before, with the same Filter; empty
	// for the first one.
	Cursor string
	// Limit is the most tasks of the page: DefaultPage when not positive,
	// at most MaxPage.
	Limit int
	// Budget is how many bytes the page may take encoded
	// (rpc.Call.ResultBudget; 0 is no limit). A page has a task at least.
	Budget int
}

// Page is a part of a scope's list.
type Page struct {
	// Tasks are summaries (Summary), in boardOrder.
	Tasks []koewire.Task
	// Areas are List's.
	Areas []string
	// Finished is how many finished tasks each area of the scope has,
	// whatever the filter (the general ones first, then by area).
	Finished []koewire.TaskAreaCount
	// Cursor asks for the next page; empty when there are no more tasks.
	Cursor string
}

// Page is the part of the scope's list that follows q.Cursor.
func (s *Store) Page(sc Scope, q PageQuery) (Page, error) {
	all, areas, err := s.read(sc, q.Filter)
	if err != nil {
		return Page{}, err
	}
	p := Page{Tasks: []koewire.Task{}, Areas: areas, Finished: finishedByArea(all)}
	list, open := boardOrder(filtered(all, q.Filter))
	at, err := position(list, open, q.Cursor)
	if err != nil {
		return Page{}, err
	}
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultPage
	}
	room := rpc.Room(q.Budget, pageOverhead+areasCost(p))
	end := at
	for ; end < len(list) && end-at < min(limit, MaxPage); end++ {
		t := Summary(list[end])
		room -= frameCost(t)
		if room < 0 && end > at {
			break
		}
		p.Tasks = append(p.Tasks, t)
	}
	if end < len(list) {
		p.Cursor = cursorAt(list, open, end)
	}
	return p, nil
}

// Get is the task whole and the scope that holds it: prefer first, when
// given, then any (task ids are unique). ErrNotFound for an unknown one.
func (s *Store) Get(prefer *Scope, id string) (Scope, koewire.Task, error) {
	if prefer != nil {
		v, err := prefer.valid()
		if err != nil {
			return Scope{}, koewire.Task{}, err
		}
		prefer = &v
	}
	id = ids.Norm(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	if where, ok := s.findLocked(id, prefer); ok {
		for _, t := range s.tasksLocked(where) {
			if t.ID == id {
				return where, t, nil
			}
		}
	}
	return Scope{}, koewire.Task{}, fmt.Errorf("%w: %s", ErrNotFound, id)
}

// Summary is t without its long texts: has_notes says there are notes, and
// resolution_excerpt is the start of the resolution.
func Summary(t koewire.Task) koewire.Task {
	if t.Notes != nil {
		has := true
		t.HasNotes, t.Notes = &has, nil
	}
	if t.Resolution != nil {
		start := *t.Resolution
		if utf8.RuneCountInString(start) > excerptRunes {
			start = string([]rune(start)[:excerptRunes])
		}
		t.ResolutionExcerpt, t.Resolution = &start, nil
	}
	return t
}

// framed is t as an event or an answer carries it: whole, unless it was
// stored with more text than a frame takes.
func framed(t koewire.Task) koewire.Task {
	if textCost(t) > MaxTaskText {
		return Summary(t)
	}
	return t
}

// textCost is what the texts of t take in a frame.
func textCost(t koewire.Task) int {
	n := rpc.TextCost(t.Title)
	for _, v := range []*string{t.Notes, t.Resolution, t.ResolutionExcerpt, t.Area} {
		if v != nil {
			n += rpc.TextCost(*v)
		}
	}
	return n
}

// frameCost is what t takes in a frame.
func frameCost(t koewire.Task) int { return textCost(t) + taskOverhead }

// areasCost is what the areas of p take in a frame, as names and as counts.
func areasCost(p Page) int {
	n := 0
	for _, a := range p.Areas {
		n += rpc.TextCost(a)
	}
	for _, c := range p.Finished {
		n += rpc.TextCost(text(c.Area)) + 40
	}
	return n
}

// finished reports whether the task is over.
func finished(t koewire.Task) bool { return t.Status == koewire.TaskStatusDone }

// finishedAt is when a finished task was: its creation when it does not say.
func finishedAt(t koewire.Task) int64 {
	if t.CompletedAt != nil {
		return *t.CompletedAt
	}
	return t.CreatedAt
}

// byFinish orders the finished tasks: the last one finished first.
func byFinish(a, b koewire.Task) int {
	return cmp.Or(cmp.Compare(finishedAt(b), finishedAt(a)), cmp.Compare(a.ID, b.ID))
}

// boardOrder is list as a board shows it: the open tasks in their stored
// order, then the finished ones, the last finished first; open is how many
// the first ones are.
func boardOrder(list []koewire.Task) (ordered []koewire.Task, open int) {
	ordered = make([]koewire.Task, 0, len(list))
	var over []koewire.Task
	for _, t := range list {
		if finished(t) {
			over = append(over, t)
		} else {
			ordered = append(ordered, t)
		}
	}
	slices.SortFunc(over, byFinish)
	return append(ordered, over...), len(ordered)
}

// openIDs is the order of the open tasks of list.
func openIDs(list []koewire.Task) []string {
	out := []string{}
	for _, t := range list {
		if !finished(t) {
			out = append(out, t.ID)
		}
	}
	return out
}

// finishedByArea counts the finished tasks of each area (compared ignoring
// case, spelled as the first one), the general ones first.
func finishedByArea(list []koewire.Task) []koewire.TaskAreaCount {
	out := []koewire.TaskAreaCount{}
	for _, t := range list {
		if !finished(t) {
			continue
		}
		i := slices.IndexFunc(out, func(c koewire.TaskAreaCount) bool { return sameArea(c.Area, t.Area) })
		if i < 0 {
			i = len(out)
			out = append(out, koewire.TaskAreaCount{Area: normalizedArea(t.Area)})
		}
		out[i].Count++
	}
	slices.SortStableFunc(out, func(a, b koewire.TaskAreaCount) int {
		return cmp.Compare(strings.ToLower(text(a.Area)), strings.ToLower(text(b.Area)))
	})
	return out
}

// A cursor names what the pages before gave: the first open tasks, how many
// and a hash of their ids, or the finished task they ended with.
const (
	openCursor     = "open"
	finishedCursor = "finished"
)

// cursorAt is the cursor of the page that starts at list[i].
func cursorAt(list []koewire.Task, open, i int) string {
	if i <= open {
		return fmt.Sprintf("%s:%d:%s", openCursor, i, hashIDs(list[:i]))
	}
	return fmt.Sprintf("%s:%d:%s", finishedCursor, finishedAt(list[i-1]), list[i-1].ID)
}

// position is where in list (boardOrder) the page of cursor starts. When
// the open tasks the pages before gave are no longer the first ones (one was
// moved, finished or deleted), the open tasks are given again from the
// start, so none is missed: a reader keeps the ones it has.
func position(list []koewire.Task, open int, cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	parts := strings.Split(cursor, ":")
	if len(parts) != 3 {
		return 0, ErrBadCursor
	}
	n, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || n < 0 {
		return 0, ErrBadCursor
	}
	switch parts[0] {
	case openCursor:
		if n <= int64(open) && hashIDs(list[:n]) == parts[2] {
			return int(n), nil
		}
		return 0, nil
	case finishedCursor:
		last := koewire.Task{ID: parts[2], CompletedAt: &n}
		i, _ := slices.BinarySearchFunc(list[open:], last, func(t, last koewire.Task) int {
			if byFinish(t, last) <= 0 {
				return -1
			}
			return 1
		})
		return open + i, nil
	}
	return 0, ErrBadCursor
}

func hashIDs(list []koewire.Task) string {
	h := fnv.New64a()
	for _, t := range list {
		_, _ = h.Write([]byte(t.ID))
	}
	return strconv.FormatUint(h.Sum64(), 16)
}
