// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"fmt"
	"slices"
	"strings"

	"koecode.ai/engine/internal/textedit"
)

// The partial edits of the text tools: every tool that keeps a long text
// the agents come back to (update_task's notes and resolution, knowledge
// save's body, project_context's and update_project's context, update_plan's
// goal) takes the same
// `edits` argument next to its whole-text arguments, read here once for all
// of them: a list of {field, old_string, new_string, replace_all?}, with the
// semantics of Claude Code's Edit tool. The edits themselves are textedit's,
// made by each store under its own lock.

// editsArg is the argument with a tool's partial edits.
const editsArg = "edits"

// editsShape is how `edits` must look.
const editsShape = "`edits` must be a list of {field, old_string, new_string, replace_all?}"

// fieldEdits are a call's edits by field, each field's in the order given.
type fieldEdits map[string][]textedit.Edit

// textEdits reads the call's `edits`; fields are the tool's text fields that
// take them, each named as its whole-text argument. A field is given whole
// or as edits, never both. nil when the call has none.
func textEdits(args Args, fields ...string) (fieldEdits, error) {
	raw, ok := args[editsArg]
	if !ok || raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, toolFailure(editsShape)
	}
	out := fieldEdits{}
	for i, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, toolFailure(editsShape)
		}
		a := Args(obj)
		field := a.str("field")
		if len(fields) == 1 && field == "" {
			field = fields[0]
		}
		if !slices.Contains(fields, field) {
			return nil, toolFailure(fmt.Sprintf("edit %d: `field` must be %s", i+1, oneOf(fields)))
		}
		old, hasOld := a.strOK("old_string")
		repl, hasNew := a.strOK("new_string")
		if !hasOld || !hasNew {
			return nil, toolFailure(fmt.Sprintf("edit %d: it needs both `old_string` (the exact text to replace) and `new_string` (its replacement)", i+1))
		}
		out[field] = append(out[field], textedit.Edit{Old: old, New: repl, ReplaceAll: a.flag("replace_all")})
	}
	for _, field := range fields {
		if _, whole := args[field]; whole && len(out[field]) > 0 {
			return nil, toolFailure("pass `" + field + "` whole or change it with `edits`, not both")
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// oneOf is fields for a message: «"a"», «"a" or "b"», «one of "a", "b", "c"».
func oneOf(fields []string) string {
	quoted := make([]string, len(fields))
	for i, f := range fields {
		quoted[i] = `"` + f + `"`
	}
	switch len(quoted) {
	case 1:
		return quoted[0]
	case 2:
		return quoted[0] + " or " + quoted[1]
	}
	return "one of " + strings.Join(quoted, ", ")
}
