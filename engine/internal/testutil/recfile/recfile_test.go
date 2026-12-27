// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"strings"
	"testing"
)

type testLine struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type testMeta struct {
	Name string `json:"name"`
}

// read reads input with a "step" kind that starts a step and a "part"
// kind that belongs to the last one.
func read(input string) (testMeta, [][]string, error) {
	var (
		meta  testMeta
		steps [][]string
	)
	err := Read(strings.NewReader(input), &meta, func(l testLine) string { return l.Kind }, map[string]func(testLine) error{
		"step": func(l testLine) error {
			steps = append(steps, []string{l.Text})
			return nil
		},
		"part": func(l testLine) error {
			return AddToLast(steps, "part", func(s *[]string) { *s = append(*s, l.Text) })
		},
	})
	return meta, steps, err
}

func TestReadHandsEachLineToItsKind(t *testing.T) {
	meta, steps, err := read(`{"kind":"meta","name":"rec"}

{"kind":"step","text":"a"}
{"kind":"part","text":"b"}

{"kind":"step","text":"c"}
`)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Name != "rec" {
		t.Errorf("meta = %+v", meta)
	}
	if len(steps) != 2 || strings.Join(steps[0], ",") != "a,b" || strings.Join(steps[1], ",") != "c" {
		t.Errorf("steps = %v", steps)
	}
}

func TestReadFailsWithTheLineNumber(t *testing.T) {
	for _, c := range []struct{ name, input, want string }{
		{"not JSON", "{\"kind\":\"step\"}\n\nnot json\n", "line 3: "},
		{"unknown kind", "{\"kind\":\"other\"}\n", `line 1: unknown kind "other"`},
		{"before any step", "\n{\"kind\":\"part\"}\n", "line 2: part before any step"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := read(c.input)
			if err == nil || !strings.HasPrefix(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}
