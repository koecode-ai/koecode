// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import (
	"fmt"
	"slices"

	"koecode.ai/engine/internal/wire/koewire"
)

// Unhandled is the methods the engine serves (x-callee engine) that have no
// handler in reg and are not Pending, sorted. The tests of the engine's
// real registry check that it is empty, so no method is left unanswered
// without it showing.
func (reg *Registry) Unhandled() []string {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	var out []string
	for name, info := range reg.methods {
		if _, ok := reg.handlers[name]; !ok && !reg.pending[name] && info.Callee == koewire.CalleeEngine {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Pending declares methods of the schema that the engine serves (x-callee
// engine) but does not implement yet, each with the task that will: a call
// gets unknown_method, as any method without a handler, and their
// capability is not announced (Capabilities counts handlers only), so the
// engine claims nothing it does not do. Unhandled leaves them out. A later
// Handle of the method serves it.
func (reg *Registry) Pending(methods ...string) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	for _, name := range methods {
		if info, ok := reg.methods[name]; !ok || info.Callee != koewire.CalleeEngine {
			panic(fmt.Sprintf("rpc: Pending(%q): not a method the engine serves", name))
		}
		if _, ok := reg.handlers[name]; ok {
			panic(fmt.Sprintf("rpc: Pending(%q): already handled", name))
		}
		reg.pending[name] = true
	}
}
