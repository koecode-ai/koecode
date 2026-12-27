// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"bytes"
	"encoding/json"
)

// Helpers for Text (defs/Text.json): its args are a free map on the wire, so
// these turn a Text into the value it takes as the argument of another.
// Tests read the arguments back with internal/testutil/texttest.
//
// A reader never fails on a code it does not know or an argument of an
// unexpected kind: the Text is kept as it came, and Text.Text is the English
// fallback to show.

// Value is t as the argument value of another Text: its wire map.
func (t Text) Value() map[string]any { return t.toMap() }

// TextListValue is a list of Texts as a text_list argument value.
func TextListValue(ts []Text) []any {
	out := make([]any, len(ts))
	for i, t := range ts {
		out[i] = t.Value()
	}
	return out
}

// UnmarshalJSON reads a Text saved as JSON (a plan's reasons, in the
// engine's stores) with its integer arguments as int64, as they were built
// and as they go on the wire; encoding/json alone would make them float64,
// also inside nested Texts. A number that is not an integer stays float64.
func (t *Text) UnmarshalJSON(b []byte) error {
	type plain Text
	var x plain
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&x); err != nil {
		return err
	}
	for k, v := range x.Args {
		x.Args[k] = jsonNumbers(v)
	}
	*t = Text(x)
	return nil
}

// jsonNumbers replaces the json.Numbers in v, a value decoded with
// UseNumber: int64 when it is an integer, float64 otherwise.
func jsonNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n
		}
		if f, err := x.Float64(); err == nil {
			return f
		}
		return x.String()
	case map[string]any:
		for k, e := range x {
			x[k] = jsonNumbers(e)
		}
	case []any:
		for i, e := range x {
			x[i] = jsonNumbers(e)
		}
	}
	return v
}
