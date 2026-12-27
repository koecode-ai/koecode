// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// errInvalidJSON is a document the patcher cannot read.
var errInvalidJSON = errors.New("not a JSON object")

// errNotAnObject is a component of a path that exists but is not an
// object, so the path cannot go through it.
type errNotAnObject struct{ key string }

func (e *errNotAnObject) Error() string { return fmt.Sprintf("%q is not an object", e.key) }

// SetJSONValue is the JSON object text with the value at path (object keys
// from the root) replaced by value, creating the objects missing on the way:
// everything outside that value stays byte for byte as it was, because
// ~/.claude.json is Claude Code's file and re-encoding it whole would reorder
// and reformat keys the engine never meant to touch. Text that is only
// whitespace is read as an empty object.
//
// The new value is written with sorted keys, indented like the member it
// replaces (or its siblings, for a new member) in an object written one
// member per line, and compact in a compact object.
func SetJSONValue(text []byte, path []string, value any) ([]byte, error) {
	if len(path) == 0 {
		return nil, errors.New("mcpconfig: SetJSONValue needs a path")
	}
	if len(bytes.TrimSpace(text)) == 0 {
		text = []byte("{}\n")
	}
	if !json.Valid(text) {
		return nil, errInvalidJSON
	}
	s := scanner{b: text}
	s.skipWhitespace()
	if s.peek() != '{' {
		return nil, errInvalidJSON
	}
	objectStart := s.i
	for depth, key := range path {
		members, err := s.members(objectStart)
		if err != nil {
			return nil, err
		}
		isLast := depth == len(path)-1
		// A repeated key counts by its last occurrence, as JSON readers do.
		var found *member
		for i := range members {
			if members[i].key == key {
				found = &members[i]
			}
		}
		if found != nil {
			if isLast {
				var v []byte
				if isPretty(text, objectStart, members) {
					v, err = encodeValue(value, lineIndent(text, found.keyStart))
				} else {
					v, err = encodeCompact(value)
				}
				if err != nil {
					return nil, err
				}
				return splice(text, found.valueStart, found.valueEnd, v), nil
			}
			if text[found.valueStart] != '{' {
				return nil, &errNotAnObject{key}
			}
			objectStart = found.valueStart
			continue
		}
		// Missing from here on: one member holding the rest of the path.
		nested := value
		for i := len(path) - 1; i > depth; i-- {
			nested = map[string]any{path[i]: nested}
		}
		return insertMember(text, objectStart, members, key, nested)
	}
	return nil, errInvalidJSON
}

// insertMember adds key: value to the object at objectStart, after its last
// member and indented like its siblings.
func insertMember(text []byte, objectStart int, members []member, key string, value any) ([]byte, error) {
	k, err := encodeValue(key, "")
	if err != nil {
		return nil, err
	}
	if len(members) > 0 {
		first, last := members[0], members[len(members)-1]
		// The whitespace before the first key: "\n    " in a pretty
		// object, "" in a compact one.
		separator := text[objectStart+1 : first.keyStart]
		var m []byte
		if isPretty(text, objectStart, members) {
			v, err := encodeValue(value, lineIndent(text, first.keyStart))
			if err != nil {
				return nil, err
			}
			m = concat([]byte(","), separator, k, []byte(": "), v)
		} else {
			v, err := encodeCompact(value)
			if err != nil {
				return nil, err
			}
			m = concat([]byte(","), separator, k, []byte(":"), v)
		}
		return splice(text, last.valueEnd, last.valueEnd, m), nil
	}
	// Empty object: "{}" or "{ }" becomes a one-member pretty object.
	indent := lineIndent(text, objectStart)
	inner := indent + "  "
	end := objectStart + 1
	for end < len(text) && text[end] != '}' {
		end++
	}
	v, err := encodeValue(value, inner)
	if err != nil {
		return nil, err
	}
	m := concat([]byte("\n"+inner), k, []byte(": "), v, []byte("\n"+indent))
	return splice(text, objectStart+1, end, m), nil
}

// encodeValue is value as pretty JSON whose lines after the first start
// with indent, keys sorted and nothing HTML-escaped.
func encodeValue(value any, indent string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent(indent, "  ")
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// isPretty reports whether the object at objectStart, with members, is
// written one member per line (a newline before its first key).
func isPretty(text []byte, objectStart int, members []member) bool {
	return len(members) > 0 && bytes.ContainsRune(text[objectStart+1:members[0].keyStart], '\n')
}

func encodeCompact(value any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func splice(text []byte, start, end int, with []byte) []byte {
	out := make([]byte, 0, len(text)-(end-start)+len(with))
	out = append(out, text[:start]...)
	out = append(out, with...)
	return append(out, text[end:]...)
}

func concat(parts ...[]byte) []byte {
	return bytes.Join(parts, nil)
}

// lineIndent is the leading spaces and tabs of the line that holds index.
func lineIndent(text []byte, index int) string {
	start := index
	for start > 0 && text[start-1] != '\n' {
		start--
	}
	end := start
	for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
		end++
	}
	return string(text[start:end])
}

func isWhitespace(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t'
}

// member is one member of an object: its decoded key and where its key and
// value are in the text.
type member struct {
	key                            string
	keyStart, valueStart, valueEnd int
}

// scanner walks valid JSON text (SetJSONValue checks it first).
type scanner struct {
	b []byte
	i int
}

func (s *scanner) peek() byte {
	if s.i < len(s.b) {
		return s.b[s.i]
	}
	return 0
}

func (s *scanner) skipWhitespace() {
	for s.i < len(s.b) && isWhitespace(s.b[s.i]) {
		s.i++
	}
}

func (s *scanner) expect(c byte) error {
	if s.peek() != c {
		return errInvalidJSON
	}
	s.i++
	return nil
}

func (s *scanner) members(start int) ([]member, error) {
	s.i = start
	if err := s.expect('{'); err != nil {
		return nil, err
	}
	var members []member
	s.skipWhitespace()
	if s.peek() == '}' {
		return members, nil
	}
	for {
		s.skipWhitespace()
		keyStart := s.i
		key, err := s.str()
		if err != nil {
			return nil, err
		}
		s.skipWhitespace()
		if err := s.expect(':'); err != nil {
			return nil, err
		}
		s.skipWhitespace()
		valueStart := s.i
		if err := s.skipValue(); err != nil {
			return nil, err
		}
		members = append(members, member{key, keyStart, valueStart, s.i})
		s.skipWhitespace()
		if s.peek() == ',' {
			s.i++
			continue
		}
		if err := s.expect('}'); err != nil {
			return nil, err
		}
		return members, nil
	}
}

// str reads a string and decodes it.
func (s *scanner) str() (string, error) {
	start := s.i
	if err := s.expect('"'); err != nil {
		return "", err
	}
	escaped := false
	for s.i < len(s.b) {
		c := s.b[s.i]
		s.i++
		switch {
		case escaped:
			escaped = false
		case c == '\\':
			escaped = true
		case c == '"':
			raw := s.b[start:s.i]
			if !bytes.ContainsRune(raw, '\\') {
				return string(raw[1 : len(raw)-1]), nil
			}
			var v string
			if err := json.Unmarshal(raw, &v); err != nil {
				return "", errInvalidJSON
			}
			return v, nil
		}
	}
	return "", errInvalidJSON
}

func (s *scanner) skipValue() error {
	switch s.peek() {
	case 0:
		return errInvalidJSON
	case '"':
		_, err := s.str()
		return err
	case '{', '[':
		depth := 0
		for s.i < len(s.b) {
			c := s.b[s.i]
			if c == '"' {
				if _, err := s.str(); err != nil {
					return err
				}
				continue
			}
			s.i++
			switch c {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return nil
				}
			}
		}
		return errInvalidJSON
	default:
		start := s.i
		for s.i < len(s.b) {
			c := s.b[s.i]
			if isWhitespace(c) || c == ',' || c == '}' || c == ']' {
				break
			}
			s.i++
		}
		if s.i == start {
			return errInvalidJSON
		}
		return nil
	}
}
