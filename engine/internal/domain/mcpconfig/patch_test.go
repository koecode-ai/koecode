// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"errors"
	"testing"
)

// A file as Claude Code writes it, with things a re-encode would change:
// spacing, numbers written their own way, escapes, characters HTML-escaped
// by default, braces inside strings.
const patchDoc = `{
  "numStartups": 42,
  "lastCost" :  1.50,
  "big": 1e3,
  "projects": {
    "/x": {
      "disabledMcpServers": [],
      "history": [{"display": "fix {braces} \"q\" ü <&>"}]
    }
  },
  "tips": [1, 2]
}
`

func TestSetJSONValue(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		path  []string
		value any
		want  string
	}{
		{
			name:  "replaces a value, indented like its member",
			text:  patchDoc,
			path:  []string{"projects", "/x", "disabledMcpServers"},
			value: []string{"tracker", "<&>"},
			want: `{
  "numStartups": 42,
  "lastCost" :  1.50,
  "big": 1e3,
  "projects": {
    "/x": {
      "disabledMcpServers": [
        "tracker",
        "<&>"
      ],
      "history": [{"display": "fix {braces} \"q\" ü <&>"}]
    }
  },
  "tips": [1, 2]
}
`,
		},
		{
			name:  "adds a member after the last one",
			text:  patchDoc,
			path:  []string{"projects", "/x", "new"},
			value: true,
			want: `{
  "numStartups": 42,
  "lastCost" :  1.50,
  "big": 1e3,
  "projects": {
    "/x": {
      "disabledMcpServers": [],
      "history": [{"display": "fix {braces} \"q\" ü <&>"}],
      "new": true
    }
  },
  "tips": [1, 2]
}
`,
		},
		{
			name:  "creates the missing objects of the path",
			text:  patchDoc,
			path:  []string{"projects", "/y", "disabledMcpServers"},
			value: []string{"a"},
			want: `{
  "numStartups": 42,
  "lastCost" :  1.50,
  "big": 1e3,
  "projects": {
    "/x": {
      "disabledMcpServers": [],
      "history": [{"display": "fix {braces} \"q\" ü <&>"}]
    },
    "/y": {
      "disabledMcpServers": [
        "a"
      ]
    }
  },
  "tips": [1, 2]
}
`,
		},
		{
			name:  "compact object stays compact",
			text:  `{"a":1,"b":{"c":[2],"e":"}"}}`,
			path:  []string{"b", "d"},
			value: []string{"x"},
			want:  `{"a":1,"b":{"c":[2],"e":"}","d":["x"]}}`,
		},
		{
			name:  "compact value replaced compact",
			text:  `{"a":1,"b":{"c":[2]}}`,
			path:  []string{"b", "c"},
			value: []string{"x", "y"},
			want:  `{"a":1,"b":{"c":["x","y"]}}`,
		},
		{
			name:  "empty object",
			text:  "{}\n",
			path:  []string{"permissions", "deny"},
			value: []string{"r"},
			want:  "{\n  \"permissions\": {\n    \"deny\": [\n      \"r\"\n    ]\n  }\n}\n",
		},
		{
			name:  "empty text is an empty object",
			text:  " \n",
			path:  []string{"k"},
			value: "v",
			want:  "{\n  \"k\": \"v\"\n}\n",
		},
		{
			name:  "nested empty object",
			text:  "{\n  \"permissions\": { }\n}",
			path:  []string{"permissions", "deny"},
			value: []string{},
			want:  "{\n  \"permissions\": {\n    \"deny\": []\n  }\n}",
		},
		{
			name:  "escaped key",
			text:  `{"ab": 1, "c": 2}`,
			path:  []string{"ab"},
			value: 3,
			want:  `{"ab": 3, "c": 2}`,
		},
		{
			name:  "a repeated key counts by its last occurrence",
			text:  `{"a": 1, "a": 2}`,
			path:  []string{"a"},
			value: 3,
			want:  `{"a": 1, "a": 3}`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := SetJSONValue([]byte(c.text), c.path, c.value)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
			if _, err := decodeObject(got); err != nil {
				t.Errorf("result does not decode: %v", err)
			}
		})
	}
}

func TestSetJSONValueErrors(t *testing.T) {
	if _, err := SetJSONValue([]byte(`{"a":`), []string{"a"}, 1); !errors.Is(err, errInvalidJSON) {
		t.Errorf("truncated: %v", err)
	}
	if _, err := SetJSONValue([]byte(`[1]`), []string{"a"}, 1); !errors.Is(err, errInvalidJSON) {
		t.Errorf("array root: %v", err)
	}
	if _, err := SetJSONValue([]byte(`{"a": 1} x`), []string{"a"}, 1); !errors.Is(err, errInvalidJSON) {
		t.Errorf("trailing text: %v", err)
	}
	var notObject *errNotAnObject
	if _, err := SetJSONValue([]byte(`{"a": [1]}`), []string{"a", "b"}, 1); !errors.As(err, &notObject) || notObject.key != "a" {
		t.Errorf("through an array: %v", err)
	}
	if _, err := SetJSONValue([]byte(`{}`), nil, 1); err == nil {
		t.Error("empty path: no error")
	}
}
