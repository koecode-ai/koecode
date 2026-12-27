// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Retext derives a recording from a real one, b, changing only the text of
// one reply and the number of chunks it streams in: the lines chunk picks
// (the chunks of the reply whose whole text is from) go, and in place of
// the first one come copies of it, one for each of chunks, set by set; every
// JSON string equal to from becomes the chunks joined. Nothing else of
// the recording changes.
func Retext(b []byte, from string, chunks []string, chunk func(line []byte) bool, set func(line map[string]any, text string)) ([]byte, error) {
	fromJSON, err := json.Marshal(from)
	if err != nil {
		return nil, err
	}
	toJSON, err := json.Marshal(strings.Join(chunks, ""))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	placed, found := false, false
	for _, line := range bytes.Split(bytes.TrimRight(b, "\n"), []byte("\n")) {
		if chunk(line) {
			if placed {
				continue
			}
			placed = true
			for _, c := range chunks {
				var l map[string]any
				if err := json.Unmarshal(line, &l); err != nil {
					return nil, err
				}
				set(l, c)
				nb, err := json.Marshal(l)
				if err != nil {
					return nil, err
				}
				out.Write(nb)
				out.WriteByte('\n')
			}
			continue
		}
		found = found || bytes.Contains(line, fromJSON)
		out.Write(bytes.ReplaceAll(line, fromJSON, toJSON))
		out.WriteByte('\n')
	}
	if !placed || !found {
		return nil, fmt.Errorf("no reply %q streamed in the recording (chunks %v, text %v)", from, placed, found)
	}
	return out.Bytes(), nil
}

// Path returns a map path's value, nil when a step is missing.
func Path(m map[string]any, keys ...string) any {
	var v any = m
	for _, k := range keys {
		mm, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = mm[k]
	}
	return v
}
