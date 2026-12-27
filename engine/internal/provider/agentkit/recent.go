// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

// Recent is a record of at most Max keys, oldest first: setting a new key
// beyond Max forgets the oldest. It keeps what a long session would
// otherwise grow without end (a turn's, a tool's, a prompt's id). The zero
// value with Max set is ready; it is not safe for concurrent use.
type Recent[K comparable, V any] struct {
	Max   int
	vals  map[K]V
	order []K
}

// NewRecent is an empty record of at most max keys.
func NewRecent[K comparable, V any](max int) *Recent[K, V] {
	return &Recent[K, V]{Max: max}
}

// Set records k with v; a new key goes last.
func (r *Recent[K, V]) Set(k K, v V) {
	if r.vals == nil {
		r.vals = map[K]V{}
	}
	if _, ok := r.vals[k]; !ok {
		r.order = append(r.order, k)
	}
	r.vals[k] = v
	for r.Max > 0 && len(r.order) > r.Max {
		delete(r.vals, r.order[0])
		r.order = r.order[1:]
	}
}

// Get is k's value and whether it is recorded.
func (r *Recent[K, V]) Get(k K) (V, bool) {
	v, ok := r.vals[k]
	return v, ok
}

// Value is k's value, the zero value when it is not recorded.
func (r *Recent[K, V]) Value(k K) V { return r.vals[k] }

// Has tells whether k is recorded.
func (r *Recent[K, V]) Has(k K) bool {
	_, ok := r.vals[k]
	return ok
}

// Delete forgets k.
func (r *Recent[K, V]) Delete(k K) {
	if _, ok := r.vals[k]; !ok {
		return
	}
	delete(r.vals, k)
	for i, x := range r.order {
		if x == k {
			r.order = append(r.order[:i:i], r.order[i+1:]...)
			break
		}
	}
}

// Len is how many keys are recorded.
func (r *Recent[K, V]) Len() int { return len(r.vals) }

// Keys are the keys recorded, oldest first.
func (r *Recent[K, V]) Keys() []K { return append([]K(nil), r.order...) }
