// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The chat of a session: a record in memory of its latest
// items, where every insertion or change of an item gets
// item.rev = ++chatRev, so a reader keeps the copy with the highest rev and
// the changes have a total order; and, before it, the history the
// provider reads from the agent's own record, with the same ids.

// DefaultChatLimit is how many items a session's chat record holds when
// Config.ChatLimit is zero; older ones are read from the provider.
const DefaultChatLimit = 500

// DefaultHistoryPage is the size of a chat.history page when the limit is
// not positive.
const DefaultHistoryPage = 50

// chatEntry is an item of a record with its arrival order.
type chatEntry struct {
	item koewire.ChatItem
	seq  int64
	// Only the open child calls, in start order. They are never chat rows.
	calls []childCall
}

type childCall struct{ id, name string }

// chatLog is one session's record: items by (ts, arrival), and by id.
type chatLog struct {
	rev     int64 // chatRev
	evicted int64 // Highest revision actually removed, independent of timestamp order.
	seq     int64
	order   []*chatEntry
	byID    map[string]*chatEntry
}

// chats holds the chat records by session.
type chats struct {
	mu    sync.Mutex
	limit int
	logs  map[string]*chatLog
}

// forget drops a session's chat record (the session was deleted).
func (c *chats) forget(id string) {
	c.mu.Lock()
	delete(c.logs, id)
	c.mu.Unlock()
}

// item returns the session's item with id, if the record has it.
func (c *chats) item(sessionID, id string) (koewire.ChatItem, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.logs[sessionID]
	if l == nil {
		return koewire.ChatItem{}, false
	}
	e, ok := l.byID[id]
	if !ok {
		return koewire.ChatItem{}, false
	}
	return e.item, true
}

// put records it (new or changed) with the session's next rev and returns
// it as stored. A changed item keeps the ts and the place of its first
// revision; a new one without ts gets now (unix ms) and goes in order of
// ts, after the items of the same ts. Past the limit the oldest items are
// dropped.
func (c *chats) put(it koewire.ChatItem, now int64) koewire.ChatItem {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.logs == nil {
		c.logs = map[string]*chatLog{}
	}
	l := c.logs[it.SessionID]
	if l == nil {
		l = &chatLog{byID: map[string]*chatEntry{}}
		c.logs[it.SessionID] = l
	}
	l.rev++
	it.Rev = l.rev
	if e, ok := l.byID[it.ID]; ok {
		it.Ts = e.item.Ts
		e.item = it
		if it.Subagent != nil && !it.Subagent.Running {
			e.calls = nil
		}
		return it
	}
	if it.Ts == 0 {
		it.Ts = now
	}
	l.seq++
	e := &chatEntry{item: it, seq: l.seq}
	i := len(l.order)
	for i > 0 && l.order[i-1].item.Ts > it.Ts {
		i--
	}
	l.order = append(l.order, nil)
	copy(l.order[i+1:], l.order[i:])
	l.order[i] = e
	l.byID[it.ID] = e
	limit := c.limit
	if limit <= 0 {
		limit = DefaultChatLimit
	}
	for len(l.order) > limit {
		// An active card must remain addressable until its final revision.
		i := 0
		for i < len(l.order) && l.order[i].item.Subagent != nil && l.order[i].item.Subagent.Running {
			i++
		}
		if i == len(l.order) {
			break
		}
		l.evicted = max(l.evicted, l.order[i].item.Rev)
		delete(l.byID, l.order[i].item.ID)
		if i == 0 {
			l.order[0] = nil
			l.order = l.order[1:]
		} else {
			l.order = slices.Delete(l.order, i, i+1)
		}
	}
	return it
}

// snapshot is the session's record in order and its chatRev.
func (c *chats) snapshot(sessionID string) ([]koewire.ChatItem, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.logs[sessionID]
	if l == nil {
		return nil, 0
	}
	out := make([]koewire.ChatItem, len(l.order))
	for i, e := range l.order {
		out[i] = e.item
	}
	return out, l.rev
}

// changedAfter is the first limit items of the session's record with a rev
// above rev, by rev, whether there are more, and whether the cursor is stale.
func (c *chats) changedAfter(sessionID string, rev int64, limit int) ([]koewire.ChatItem, bool, bool) {
	c.mu.Lock()
	var out []koewire.ChatItem
	if l := c.logs[sessionID]; l != nil {
		if rev < l.evicted {
			c.mu.Unlock()
			return nil, false, true
		}
		for _, e := range l.order {
			if e.item.Rev > rev {
				out = append(out, e.item)
			}
		}
	}
	c.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Rev < out[j].Rev })
	if len(out) > limit {
		return out[:limit], true, false
	}
	return out, false, false
}

// subagentProgress folds a child call into its own card. The start, changes
// and result share an item id. A result can also be the first event.
func (c *chats) subagentProgress(it koewire.ChatItem) (koewire.ChatItem, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.logs[it.SessionID]
	if l == nil {
		return koewire.ChatItem{}, false
	}
	entry := l.byID[*it.Tool.AgentID]
	if entry == nil || entry.item.Subagent == nil {
		return koewire.ChatItem{}, false
	}
	card := entry.item
	sa := *card.Subagent
	i := slices.IndexFunc(entry.calls, func(call childCall) bool { return call.id == it.ID })
	if i < 0 && l.byID[it.ID] == nil {
		sa.ToolCount++
	}
	if sa.Running {
		if it.Tool.State == koewire.ChatToolStateRunning {
			if i < 0 {
				entry.calls = append(entry.calls, childCall{it.ID, it.Tool.Name})
			}
		} else if i >= 0 {
			entry.calls = slices.Delete(entry.calls, i, i+1)
		}
		sa.CurrentTool = nil
		if n := len(entry.calls); n > 0 {
			sa.CurrentTool = koewire.OptString(entry.calls[n-1].name)
		}
	}
	card.Subagent = &sa
	return card, true
}

// publishChat records a new or changed chat item and publishes chat.upsert.
func (m *Manager) publishChat(it koewire.ChatItem) koewire.ChatItem {
	it.SessionID = ids.Norm(it.SessionID)
	if it.Tool != nil && it.Tool.AgentID != nil {
		if card, ok := m.chat.subagentProgress(it); ok {
			m.publishChat(card)
		}
		if it.Tool.State != koewire.ChatToolStateDenied {
			return it
		}
	}
	it = m.chat.put(it, m.cfg.Now().UnixMilli())
	t := Topic{Kind: TopicChat, SessionID: it.SessionID}
	if s, ok := m.Session(it.SessionID); ok && s.ProjectID != nil {
		t.ProjectID = *s.ProjectID
	}
	m.bus.publish(Event{Topic: t, Time: m.cfg.Now(), Frame: &koewire.ChatUpsert{Item: it}})
	return it
}

// chatItem is a new item of a session's chat at t (now when zero).
func chatItem(sessionID, id string, kind koewire.ChatItemKind, t time.Time) koewire.ChatItem {
	it := koewire.ChatItem{ID: id, SessionID: sessionID, Kind: kind}
	if !t.IsZero() {
		it.Ts = t.UnixMilli()
	}
	return it
}

// ChatPage is a page of a session's chat (the result of chat.history).
type ChatPage struct {
	Reset bool // Replace remote history with this newest page.
	// Items, oldest first (for an after page: in the order they changed).
	Items []koewire.ChatItem
	// HasMore: there are more items in the same direction.
	HasMore bool
	// Cursor continues in the same direction; empty when Items is.
	Cursor string
}

// BootID names this run of the engine; chat cursors carry it.
func (m *Manager) BootID() string { return m.boot }

// ChatHistory is a page of the session's chat with the semantics of
// chat.history (../protocol/schema/koewire/README.md, «Chat»):
//   - without cursors, the newest limit items;
//   - before, the limit items older than the cursor;
//   - after, the items created or changed after the cursor, in the order
//     of their changes.
//
// The chat is the provider's history (the agent's own record) followed by
// the session's record in memory, which replaces the history's copy of an
// item with the same id. Cursors are opaque: `<boot>.<chatRev>` for after,
// `<boot>.p<position>` for before, and the newest page's
// `<boot>.p<position>.<chatRev>` serves both. A cursor of another run of
// the engine (or one that cannot be read) gives the newest page, as a
// first load. A limit that is not positive is DefaultHistoryPage; the RPC
// layer caps it.
func (m *Manager) ChatHistory(ctx context.Context, id, before, after string, limit int) (ChatPage, error) {
	return m.ChatHistoryWithBudget(ctx, id, before, after, limit, nil)
}

// ChatHistoryWithBudget lets the transport bound a page before we issue its cursor.
// fit counts from the end for older pages and from the start for changes.
func (m *Manager) ChatHistoryWithBudget(ctx context.Context, id, before, after string, limit int, fit func(items []koewire.ChatItem, forward bool) int) (ChatPage, error) {
	id = ids.Norm(id)
	if _, ok := m.store.Session(id); !ok {
		return ChatPage{}, ErrNotFound
	}
	if limit <= 0 {
		limit = DefaultHistoryPage
	}
	if after != "" {
		if c, ok := m.parseCursor(after); ok && c.hasRev {
			if items, more, stale := m.chat.changedAfter(id, c.rev, limit); !stale {
				if fit != nil {
					n := fit(items, true)
					more = more || n < len(items)
					items = items[:n]
				}
				page := ChatPage{Items: items, HasMore: more}
				if n := len(items); n > 0 {
					page.Cursor = m.boot + "." + strconv.FormatInt(items[n-1].Rev, 10)
				}
				return page, nil
			}
		}
	}
	all, rev, err := m.chatItems(ctx, id)
	if err != nil {
		// A provider that needs to start even to read its transcript may
		// fail here too. Keep the engine's explanation of the failed
		// start visible. Each new history request retries the transcript.
		var startErr *provider.StartError
		if errors.As(err, &startErr) && m.CanTakeInput(id) == HoldStartFailed {
			items, latest := m.chat.snapshot(id)
			if len(items) > 0 && items[len(items)-1].Error != nil {
				all, rev, err = items, latest, nil
			}
		}
	}
	if err != nil {
		return ChatPage{}, err
	}
	end := len(all)
	reset := before != "" || after != ""
	suffix := "." + strconv.FormatInt(rev, 10)
	if c, ok := m.parseCursor(before); after == "" && ok && c.hasPos {
		reset = false
		end = min(c.pos, end)
		suffix = ""
	}
	start := max(0, end-limit)
	if fit != nil {
		start = end - fit(all[start:end], false)
	}
	page := ChatPage{Reset: reset, Items: all[start:end], HasMore: start > 0}
	if start < end {
		page.Cursor = m.boot + ".p" + strconv.Itoa(start) + suffix
	}
	return page, nil
}

// ErrNoChatItem is ChatItem's error for an id the session's chat does not have.
var ErrNoChatItem = errors.New("session: no such chat item")

// ChatItem is one item of the session's chat, whole (chat.item).
func (m *Manager) ChatItem(ctx context.Context, id, itemID string) (koewire.ChatItem, error) {
	id = ids.Norm(id)
	if _, ok := m.store.Session(id); !ok {
		return koewire.ChatItem{}, ErrNotFound
	}
	if it, ok := m.chat.item(id, itemID); ok {
		return it, nil
	}
	all, _, err := m.chatItems(ctx, id)
	if err != nil {
		return koewire.ChatItem{}, err
	}
	for _, it := range all {
		if it.ID == itemID {
			return it, nil
		}
	}
	return koewire.ChatItem{}, ErrNoChatItem
}

// chatCursor is a chat.history cursor of this run.
type chatCursor struct {
	pos    int
	rev    int64
	hasPos bool
	hasRev bool
}

// parseCursor reads a cursor; false when it is not one of this run.
func (m *Manager) parseCursor(s string) (chatCursor, bool) {
	boot, rest, ok := strings.Cut(s, ".")
	if !ok || boot != m.boot {
		return chatCursor{}, false
	}
	var c chatCursor
	if p, ok := strings.CutPrefix(rest, "p"); ok {
		pos, r, hasRev := strings.Cut(p, ".")
		n, err := strconv.Atoi(pos)
		if err != nil || n < 0 {
			return chatCursor{}, false
		}
		c.pos, c.hasPos = n, true
		if !hasRev {
			return c, true
		}
		rest = r
	}
	rev, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || rev < 0 {
		return chatCursor{}, false
	}
	c.rev, c.hasRev = rev, true
	return c, true
}

// chatItems is the session's whole chat (the provider's history, then the
// record) and the record's chatRev. A history item the record also holds
// (same id) is left out; the rest go in order of ts, a history item before
// a record item of the same ts.
func (m *Manager) chatItems(ctx context.Context, id string) ([]koewire.ChatItem, int64, error) {
	hist, err := m.providerHistory(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	m.restoreImages(id, hist)
	m.mu.Lock()
	live := m.live[id]
	m.mu.Unlock()
	var active []string
	if live != nil {
		if st, ctx := live.snapshot(); st.IsActive() {
			active = append(ctx.ActiveSubagentIDs, ctx.BackgroundIDs...)
		}
	}
	rec, rev := m.chat.snapshot(id)
	held := make(map[string]bool, len(rec))
	for _, it := range rec {
		held[it.ID] = true
	}
	out := make([]koewire.ChatItem, 0, len(hist)+len(rec))
	j := 0
	for _, it := range hist {
		if held[it.ID] || (it.User != nil && it.User.Text == "" && len(it.User.Images) == 0) {
			continue
		}
		for j < len(rec) && rec[j].Ts < it.Ts {
			out = append(out, rec[j])
			j++
		}
		if it.Subagent != nil {
			sa := *it.Subagent
			sa.Running = slices.Contains(active, sa.AgentID)
			if !sa.Running {
				sa.CurrentTool = nil
			}
			it.Subagent = &sa
		}
		it.SessionID = id
		out = append(out, it)
	}
	return append(out, rec[j:]...), rev, nil
}

// providerHistory is the session's conversation as its provider reads it
// from the agent's own record. For a session that is not running the
// provider reads it directly (provider.HistoryReader); one that cannot is
// opened just to read it.
//
// Messages that came by Claude Code's own channel name their sender by its
// native address: they get the sender's KoeCode name (nativeSender).
// The messages delivered on Koe's behalf are Koe's peer items
// (applyKoeMarks), whatever the provider.
func (m *Manager) providerHistory(ctx context.Context, id string) ([]koewire.ChatItem, error) {
	items, err := m.agentHistory(ctx, id)
	for i := range items {
		if p := items[i].Peer; p != nil && p.PeerKind == koewire.ChatPeerKindSession && p.SessionName != nil {
			p.SessionName = koewire.OptString(m.nativeSender(*p.SessionName))
		}
	}
	m.mu.Lock()
	l := m.live[ids.Norm(id)]
	m.mu.Unlock()
	m.applyKoeMarks(id, l, items)
	return items, err
}

// agentHistory is providerHistory as the agent's record gives it.
func (m *Manager) agentHistory(ctx context.Context, id string) ([]koewire.ChatItem, error) {
	rec, ok := m.store.Session(id)
	if !ok {
		return nil, ErrNotFound
	}
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l != nil {
		if err := l.waitReady(ctx); errors.Is(err, ErrNotRunning) {
			l = nil
		} else if err != nil {
			return nil, err
		}
	}
	if l != nil {
		return l.ps.History(ctx)
	}
	p, err := m.providerOf(rec)
	if err != nil {
		return nil, err
	}
	cfg := m.sessionConfig(ctx, rec, "")
	if hr, ok := p.(provider.HistoryReader); ok {
		return hr.History(ctx, cfg)
	}
	// Opened only to read (HistoryOnly), without the koecode MCP server,
	// one read of a session at a time: what the provider starts (OpenCode's
	// server) has an owner of its own, closed after the read, not the
	// session's, which a start racing with the read may open.
	defer m.historyReads.Lock(id)()
	owner := host.Owner{Kind: host.OwnerRun, ID: "history-" + ids.Norm(rec.ID()) + "-" + strconv.FormatUint(historyReadSeq.Add(1), 10)}
	if err := m.procs.Open(owner); err != nil {
		return nil, err
	}
	defer func() { _ = m.procs.CloseOwner(context.Background(), owner) }()
	cfg.Spawner = m.procs.For(owner)
	cfg.HistoryOnly = true
	cfg.KoeCodeMCP = nil
	ps, err := p.Open(ctx, cfg, provider.AllowAll{})
	if err != nil {
		return nil, err
	}
	defer ps.Close()
	go drain(ps.Events())
	return ps.History(ctx)
}

// historyReadSeq numbers the owners of providerHistory's reads.
var historyReadSeq atomic.Uint64
