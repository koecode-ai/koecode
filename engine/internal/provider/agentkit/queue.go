// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

// Queue is a session's open permission (and question) requests, by the
// agent's request id, in the order they were asked. The provider reports
// each request when the agent asks it and keeps it here to answer it by
// id; the session shows them in order. What a request's close reports
// (EvPermissionResolved, the tool rejected…) is the provider's.
// It is not safe for concurrent use: the provider's mapper guards it.
type Queue[T any] struct {
	entries []*Entry[T]
}

// Entry is one open request: Key names it (the agent's request id), Value
// is the provider's.
type Entry[T any] struct {
	Key   string
	Value T
}

// Ask opens request key.
func (q *Queue[T]) Ask(key string, v T) {
	q.entries = append(q.entries, &Entry[T]{Key: key, Value: v})
}

// Head is the first open request, nil when none.
func (q *Queue[T]) Head() *Entry[T] {
	if len(q.entries) == 0 {
		return nil
	}
	return q.entries[0]
}

// Find is the first open request f accepts, nil when none.
func (q *Queue[T]) Find(f func(*Entry[T]) bool) *Entry[T] {
	for _, e := range q.entries {
		if f(e) {
			return e
		}
	}
	return nil
}

// Index is the position of request key, -1 when it is not open.
func (q *Queue[T]) Index(key string) int {
	for i, e := range q.entries {
		if e.Key == key {
			return i
		}
	}
	return -1
}

// Remove closes request key: the entry and its position (-1 and nil when
// it was not open).
func (q *Queue[T]) Remove(key string) (*Entry[T], int) {
	i := q.Index(key)
	if i < 0 {
		return nil, -1
	}
	e := q.entries[i]
	q.entries = append(q.entries[:i:i], q.entries[i+1:]...)
	return e, i
}

// Entries are the open requests, in order (a copy of the list).
func (q *Queue[T]) Entries() []*Entry[T] { return append([]*Entry[T](nil), q.entries...) }

// Len is how many requests are open.
func (q *Queue[T]) Len() int { return len(q.entries) }

// Clear forgets every open request.
func (q *Queue[T]) Clear() { q.entries = nil }
