// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"bytes"
	"encoding/json"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Accepted are the differences between two recordings of a scenario that
// a comparison leaves out (besides recfile.Platform).
var Accepted = []recfile.Accepted{
	{
		Name:  "a cancelled answer's length",
		Why:   "How much of a slow answer the CLI streamed before the cancel depends on timing: the text of its transcript message cut mid-stream, and the cost the status line counts for it.",
		Rules: &recfile.Rules{Volatile: func(key string) bool { return key == "total_cost_usd" }},
		Edit: func(_ string, line any) bool {
			m, ok := line.(map[string]any)
			if !ok || recfile.Path(m, "data", "isAbortedMidStream") != true {
				return true
			}
			if content, ok := recfile.Path(m, "data", "message", "content").([]any); ok {
				for _, c := range content {
					if part, ok := c.(map[string]any); ok && part["text"] != nil {
						part["text"] = "{{partial}}"
					}
				}
			}
			return true
		},
	},
}

// Canonical is the text a recording compares by (recfile.Canonical): its
// meta and its Streams but the screens, which are a reference only.
func Canonical(b []byte) ([]byte, error) {
	rec, err := Parse(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	meta, err := recfile.MetaLine(rec.Meta)
	if err != nil {
		return nil, err
	}
	streams := []recfile.Stream{{Name: KindMeta, Lines: []json.RawMessage{meta}}}
	for _, st := range Streams(rec.Lines) {
		if st.Name == KindScreen {
			continue
		}
		out := recfile.Stream{Name: st.Name}
		for _, l := range st.Lines {
			raw, err := json.Marshal(l)
			if err != nil {
				return nil, err
			}
			out.Lines = append(out.Lines, raw)
		}
		streams = append(streams, out)
	}
	return recfile.Canonical(streams, rec.Meta.Version, Accepted)
}
