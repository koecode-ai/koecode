// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package signed

import (
	"container/list"
	"context"
	"sync"
	"time"
)

// NonceStore remembers (fingerprint, nonce) pairs until a time. Remember
// reports false when the pair was already there.
type NonceStore interface {
	Remember(ctx context.Context, fp [32]byte, nonce string, until time.Time) (bool, error)
}

// DefaultMemoryNonces is the capacity NewMemoryNonces uses when given max <= 0.
const DefaultMemoryNonces = 100_000

// NewMemoryNonces returns a NonceStore in memory holding at most max pairs.
// When full it forgets the oldest pair first. It is best effort: it holds for
// one process only, and a flood of valid signed requests can push a pair out
// before its time. A pair whose time has passed needs no memory anyway, since
// the verifier refuses its timestamp as skewed.
func NewMemoryNonces(max int) NonceStore {
	if max <= 0 {
		max = DefaultMemoryNonces
	}
	return &memoryNonces{max: max, seen: make(map[string]*list.Element), order: list.New()}
}

type memoryNonces struct {
	mu    sync.Mutex
	max   int
	seen  map[string]*list.Element
	order *list.List // of string keys, oldest first
}

func (m *memoryNonces) Remember(_ context.Context, fp [32]byte, nonce string, _ time.Time) (bool, error) {
	key := string(fp[:]) + nonce
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.seen[key]; ok {
		return false, nil
	}
	for m.order.Len() >= m.max {
		oldest := m.order.Front()
		delete(m.seen, oldest.Value.(string))
		m.order.Remove(oldest)
	}
	m.seen[key] = m.order.PushBack(key)
	return true, nil
}
