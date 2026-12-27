// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/recfile"
)

// The characterization of a provider over the recordings of its agent:
// each recording is replayed and driven as the recorder drove it, and
// every event the session gave, normalized (RecordedEvents), is pinned in
// a golden file (testutil.Golden). The helpers below are what every
// agent's goldens share: when the events are complete (SettledEvents),
// which folders of the run become placeholders (RunPaths), and how an
// event is rendered and what is taken out of it.

// SettledEvents are d's events once none came for quiet, failing the test
// when they do not settle within wait.
func SettledEvents(t testing.TB, d *Driver, quiet, wait time.Duration) []provider.Event {
	t.Helper()
	deadline := time.Now().Add(wait)
	n, since := len(d.All()), time.Now()
	for time.Since(since) < quiet {
		if time.Now().After(deadline) {
			t.Fatalf("the session's events did not settle in %s: %s", wait, d.Kinds())
		}
		time.Sleep(50 * time.Millisecond)
		if m := len(d.All()); m != n {
			n, since = m, time.Now()
		}
	}
	return d.All()
}

// RunPaths are the folders of this run, longest first, each with the
// placeholder that replaces it: the agent's own (first), the project
// (work, {{dir}}), the test's own temporary folder ({{test}}, which holds
// the agent's home and the engine's state) and the system's ({{systmp}}),
// each also as the folder it resolves to.
func RunPaths(t testing.TB, work string, first ...[2]string) [][2]string {
	paths := append(slices.Clone(first),
		[2]string{work, "{{dir}}"},
		[2]string{filepath.Dir(t.TempDir()), "{{test}}"},
		[2]string{filepath.Clean(os.TempDir()), "{{systmp}}"})
	var out [][2]string
	for _, p := range paths {
		out = append(out, p)
		if real, err := filepath.EvalSymlinks(p[0]); err == nil && real != p[0] {
			out = append(out, [2]string{real, p[1]})
		}
	}
	// A folder and the one it resolves to (/private/var for /var on
	// macOS) contain each other: the longest goes first.
	slices.SortStableFunc(out, func(a, b [2]string) int { return len(b[0]) - len(a[0]) })
	return out
}

// RecordedEvents renders evs, one line per event: its kind's name and the
// fields that are not zero, in the struct's order, as JSON. What changes
// from run to run is taken out, and only that (NormalizeEvents). The order
// is the session's.
func RecordedEvents(evs []provider.Event, kinds map[provider.EventKind]string, paths [][2]string) string {
	var b strings.Builder
	for _, ev := range evs {
		b.WriteString(RenderEvent(ev, kinds))
		b.WriteByte('\n')
	}
	return NormalizeEvents(b.String(), paths)
}

// RenderEvent is one line of RecordedEvents, before normalizing.
func RenderEvent(ev provider.Event, kinds map[provider.EventKind]string) string {
	name, ok := kinds[ev.Kind]
	if !ok {
		name = "kind" + strconv.Itoa(int(ev.Kind))
	}
	var fields []string
	v, typ := reflect.ValueOf(ev), reflect.TypeOf(ev)
	for i := range typ.NumField() {
		f := typ.Field(i)
		if f.Name == "Kind" || f.Name == "Time" || v.Field(i).IsZero() {
			continue
		}
		j, err := json.Marshal(v.Field(i).Interface())
		if err != nil {
			j = []byte(strconv.Quote(err.Error()))
		}
		fields = append(fields, strconv.Quote(f.Name)+":"+string(j))
	}
	return name + " {" + strings.Join(fields, ",") + "}"
}

var (
	uuidPattern = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	timePattern = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)
)

// NormalizeEvents takes out of s what changes from run to run:
//
//   - the folders of this run (RunPaths) become their placeholders;
//   - every UUID becomes {{id:N}}, numbered by first appearance: the
//     engine's conversation, the fake's new id for each one of the
//     recording, the client's ids of the prompts;
//   - every RFC 3339 time (the fake stamps each line it plays) becomes
//     {{time}}.
//
// The wall clock of each event (Time) is not rendered at all.
func NormalizeEvents(s string, paths [][2]string) string {
	for _, p := range paths {
		forms := recfile.JSONForms(p[0])
		// As JSON writes it first (a Windows path's backslashes escaped).
		for i := len(forms) - 1; i >= 0; i-- {
			s = strings.ReplaceAll(s, forms[i], p[1])
		}
	}
	ids := map[string]string{}
	s = uuidPattern.ReplaceAllStringFunc(s, func(id string) string {
		id = strings.ToLower(id)
		if ids[id] == "" {
			ids[id] = "{{id:" + strconv.Itoa(len(ids)+1) + "}}"
		}
		return ids[id]
	})
	return timePattern.ReplaceAllString(s, "{{time}}")
}

// EventKindNames are the names of provider.EventKind's constants, read
// from the package's source at providerGo (provider.go, which a test
// names relative to its own folder), so a golden names every kind, new
// ones too.
func EventKindNames(t testing.TB, providerGo string) map[provider.EventKind]string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), providerGo, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	// An event of no kind carries a hook the session reads nothing of.
	names := map[provider.EventKind]string{0: "(hook only)"}
	for _, decl := range f.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST || len(g.Specs) == 0 {
			continue
		}
		first, ok := g.Specs[0].(*ast.ValueSpec)
		if !ok || first.Type == nil || fmt.Sprint(first.Type) != "EventKind" {
			continue
		}
		for i, spec := range g.Specs {
			for _, n := range spec.(*ast.ValueSpec).Names {
				names[provider.EventKind(i+1)] = n.Name
			}
		}
	}
	if names[provider.EvStarted] != "EvStarted" || names[provider.EvRetrying] != "EvRetrying" {
		t.Fatalf("the event kinds read from %s do not match the package: %v", providerGo, names)
	}
	return names
}
