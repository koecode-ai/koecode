// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"koecode.ai/engine/internal/testutil/recfile"
)

// An OpenCode recording keeps the server's ids and times as recorded
// (fakeopencode replays them as they are): a comparison gives them their
// placeholders first, with the one normalizer of every recording.
var (
	// openCodeID is an id the server makes (a prefix, its time in hex and
	// random letters) or one the scripted model makes (call_N_M).
	openCodeID = regexp.MustCompile(`\b[a-z]{2,3}_[0-9a-f]{12}[0-9A-Za-z]{14}\b|\bcall_\d+_\d+\b`)
	// compareRules are the values of a run: the times (milliseconds since
	// the epoch, under these keys), the session's name of random words,
	// its snapshots of the folder (commits of its own) and the cursors of
	// a list (an id, encoded).
	compareRules = recfile.Rules{
		Volatile: func(key string) bool {
			return slices.Contains([]string{"seq", "created", "updated", "active", "busy", "idle", "started", "pid", "firstToken", "streamed", "ran", "ended", "completed", "compacted", "initialized", "archived"}, key)
		},
		Keys: map[string]string{"slug": "{{slug}}", "snapshot": "{{snapshot}}", "next": "{{cursor}}", "previous": "{{cursor}}"},
	}
)

// parallelEvent reports whether an event comes from work OpenCode does in
// parallel with the turn, whose place among the others changes from run
// to run (measured with two passes in a row and with a pass on macOS
// against one on Linux): a step's tools run at once, so their shells and
// results come in the order the commands end; a subagent's result reaches
// its parent's inbox while the parent's step goes on.
func parallelEvent(typ string) bool {
	return strings.HasPrefix(typ, "shell.") || strings.HasPrefix(typ, "experimental.job.") || strings.HasPrefix(typ, "session.inbox.") ||
		typ == "session.tool.progress" || typ == "session.tool.success" || typ == "session.tool.error"
}

// Accepted are the differences between two recordings of a scenario that
// a comparison leaves out (besides recfile.Platform).
var Accepted = []recfile.Accepted{
	{
		Name: "OpenCode's provider.updated and model.updated",
		Why:  "OpenCode sends them as it loads its providers: once on macOS, twice on Linux (measured with 2.5.1). The engine does not read them.",
		Edit: func(_ string, line any) bool {
			return !recfile.FieldIs(line, "provider.updated", "event", "type") && !recfile.FieldIs(line, "model.updated", "event", "type") &&
				!recfile.FieldIs(line, "provider.updated", "type") && !recfile.FieldIs(line, "model.updated", "type")
		},
	},
	{
		Name: "the hashes of OpenCode's instructions",
		Why:  "session.instructions.updated names each part of the system prompt by its hash, and the parts say the date, the platform and the folder. Which parts it names still compares.",
		Edit: func(_ string, line any) bool {
			if !recfile.FieldIs(line, "session.instructions.updated", "type") {
				return true
			}
			if delta, ok := recfile.Path(line.(map[string]any), "data", "delta").(map[string]any); ok {
				for k := range delta {
					delta[k] = "{{hash}}"
				}
			}
			return true
		},
	},
}

// Canonical is the text a recording compares by (recfile.Canonical): its
// meta, the recorder's requests with the server's answers and lookups, in
// order, and the events of each session, each in its order: between
// requests and events, and between a session and its subagent's, the
// order changes from run to run.
func Canonical(b []byte) ([]byte, error) {
	rec, err := Parse(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	// The project is the hash of the folder's first commit.
	var project struct {
		Data struct {
			ProjectID string `json:"projectID"`
		} `json:"data"`
	}
	if len(rec.Steps) > 0 {
		_ = json.Unmarshal(rec.Steps[0].Request.Response, &project)
	}
	n := recfile.NewNormalizer(map[string]string{project.Data.ProjectID: "{{project}}"}, nil, compareRules)
	for _, id := range openCodeID.FindAllString(string(b), -1) {
		n.ID(id)
	}
	meta, err := recfile.MetaLine(rec.Meta)
	if err != nil {
		return nil, err
	}
	streams := []recfile.Stream{{Name: KindMeta, Lines: []json.RawMessage{meta}}, {Name: KindRequest}}
	index := map[string]int{}
	add := func(name string, raw []byte) error {
		norm, err := n.JSON(raw)
		if err != nil {
			return err
		}
		i, ok := index[name]
		if !ok {
			i = len(streams)
			index[name] = i
			streams = append(streams, recfile.Stream{Name: name})
		}
		streams[i].Lines = append(streams[i].Lines, norm)
		return nil
	}
	index[KindRequest] = 1
	for _, st := range rec.Steps {
		for _, l := range append([]Line{st.Request}, st.Lookups...) {
			raw, err := json.Marshal(l)
			if err != nil {
				return nil, err
			}
			if err := add(KindRequest, raw); err != nil {
				return nil, err
			}
		}
	}
	for _, st := range rec.Steps {
		for _, raw := range st.Events {
			var ev Event
			_ = json.Unmarshal(raw, &ev)
			name := "events " + n.Text(ev.SessionID())
			if parallelEvent(ev.Type) {
				name += ", parallel work"
			}
			if err := add(name, raw); err != nil {
				return nil, err
			}
		}
	}
	for i := range streams {
		streams[i].AnyOrder = strings.HasSuffix(streams[i].Name, ", parallel work")
	}
	slices.SortStableFunc(streams, func(a, b recfile.Stream) int {
		switch {
		case a.AnyOrder == b.AnyOrder:
			return 0
		case a.AnyOrder:
			return 1
		}
		return -1
	})
	return recfile.Canonical(streams, rec.Meta.Version, Accepted)
}
