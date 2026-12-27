// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"unicode/utf8"
)

// decoder carries what the field converters need to know about the frame
// being read.
type decoder struct {
	// json is true when the frame came as JSON text: bin fields are then
	// base64 strings.
	json bool
}

// conv reads one value into a Go type, with the strict rules of
// ../protocol/schema/koewire/README.md «Encoding»: every value has exactly the type the schema
// gives it.
type conv[T any] func(d *decoder, v any) (T, error)

// errNull is a field sent as nil: KoeWire omits absent fields instead.
var errNull = errors.New("null is not allowed: omit the field")

// present returns the value of key. A nil value is an error, reported by the
// converters (KoeWire never writes nil outside free values).
func present(m map[string]any, key string) (any, bool) {
	v, ok := m[key]
	return v, ok
}

func wrap(key string, err error) error {
	var fe *FieldError
	if errors.As(err, &fe) {
		return &FieldError{Path: key + "." + fe.Path, Err: fe.Err}
	}
	return &FieldError{Path: key, Err: err}
}

// req reads a required field.
func req[T any](d *decoder, m map[string]any, key string, c conv[T], dst *T) error {
	v, ok := present(m, key)
	if !ok {
		return &FieldError{Path: key, Err: errMissing}
	}
	if v == nil {
		return &FieldError{Path: key, Err: errNull}
	}
	t, err := c(d, v)
	if err != nil {
		return wrap(key, err)
	}
	*dst = t
	return nil
}

// opt reads an optional field into a pointer, left nil when absent.
func opt[T any](d *decoder, m map[string]any, key string, c conv[T], dst **T) error {
	v, ok := present(m, key)
	if !ok {
		return nil
	}
	if v == nil {
		return &FieldError{Path: key, Err: errNull}
	}
	t, err := c(d, v)
	if err != nil {
		return wrap(key, err)
	}
	*dst = &t
	return nil
}

// optVal reads an optional field whose type has its own nil (slices, maps,
// bytes, free values), left as it is when absent.
func optVal[T any](d *decoder, m map[string]any, key string, c conv[T], dst *T) error {
	v, ok := present(m, key)
	if !ok {
		return nil
	}
	if v == nil {
		return &FieldError{Path: key, Err: errNull}
	}
	t, err := c(d, v)
	if err != nil {
		return wrap(key, err)
	}
	*dst = t
	return nil
}

func typeError(want string, v any) error {
	if v == nil {
		return fmt.Errorf("want %s, got null", want)
	}
	return fmt.Errorf("want %s, got %T", want, v)
}

func convString(_ *decoder, v any) (string, error) {
	if x, ok := v.(string); ok {
		return x, nil
	}
	return "", typeError("string", v)
}

// convInt accepts any integer width and signedness (MessagePack writes the
// shortest form), and nothing else: no floats, no bools.
func convInt(_ *decoder, v any) (int64, error) {
	switch x := v.(type) {
	case int64:
		return x, nil
	case int:
		return int64(x), nil
	case int8:
		return int64(x), nil
	case int16:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case uint:
		return uintToInt(uint64(x))
	case uint8:
		return int64(x), nil
	case uint16:
		return int64(x), nil
	case uint32:
		return int64(x), nil
	case uint64:
		return uintToInt(x)
	case json.Number:
		n, err := strconv.ParseInt(string(x), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("want integer, got %q", string(x))
		}
		return n, nil
	}
	return 0, typeError("integer", v)
}

func uintToInt(u uint64) (int64, error) {
	if u > math.MaxInt64 {
		return 0, fmt.Errorf("integer %d does not fit in int64", u)
	}
	return int64(u), nil
}

// convBool accepts a bool only.
func convBool(_ *decoder, v any) (bool, error) {
	if b, ok := v.(bool); ok {
		return b, nil
	}
	return false, typeError("boolean", v)
}

// convBytes reads a bin field: MessagePack bin, or a base64 string in JSON
// text. A MessagePack str is an error.
func convBytes(d *decoder, v any) ([]byte, error) {
	switch x := v.(type) {
	case []byte:
		return x, nil
	case string:
		if d.json {
			b, err := base64.StdEncoding.DecodeString(x)
			if err != nil {
				return nil, fmt.Errorf("want base64 bytes: %w", err)
			}
			return b, nil
		}
	}
	return nil, typeError("bytes", v)
}

// convAny keeps a free value, normalised: integers as int64 (uint64 above
// int64 stays uint64), floats as float64, maps as map[string]any. nil stays.
func convAny(d *decoder, v any) (any, error) {
	switch x := v.(type) {
	case nil, bool, string, []byte, int64, float64:
		return x, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			n, err := convAny(d, e)
			if err != nil {
				return nil, wrap(k, err)
			}
			out[k] = n
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			n, err := convAny(d, e)
			if err != nil {
				return nil, wrap(strconv.Itoa(i), err)
			}
			out[i] = n
		}
		return out, nil
	case uint64:
		if x > math.MaxInt64 {
			return x, nil
		}
		return int64(x), nil
	case float32:
		return float64(x), nil
	case json.Number:
		if n, err := strconv.ParseInt(string(x), 10, 64); err == nil {
			return n, nil
		}
		if u, err := strconv.ParseUint(string(x), 10, 64); err == nil {
			return u, nil
		}
		return x.Float64()
	case int, int8, int16, int32, uint, uint8, uint16, uint32:
		return convInt(d, x)
	}
	return nil, fmt.Errorf("unsupported value %T", v)
}

func asMap(v any) (map[string]any, error) {
	if m, ok := v.(map[string]any); ok {
		return m, nil
	}
	return nil, typeError("map", v)
}

// convEnum reads a named string enum. Values it does not know are kept.
func convEnum[E ~string](d *decoder, v any) (E, error) {
	s, err := convString(d, v)
	return E(s), err
}

// decodable is a generated struct type.
type decodable[T any] interface {
	*T
	decode(d *decoder, m map[string]any) error
}

// convStruct reads a def from a map.
func convStruct[T any, PT decodable[T]](d *decoder, v any) (T, error) {
	var t T
	m, err := asMap(v)
	if err != nil {
		return t, err
	}
	err = PT(&t).decode(d, m)
	return t, err
}

// convSlice reads an array whose items are read by c.
func convSlice[T any](c conv[T]) conv[[]T] {
	return func(d *decoder, v any) ([]T, error) {
		arr, ok := v.([]any)
		if !ok {
			return nil, typeError("array", v)
		}
		out := make([]T, len(arr))
		for i, e := range arr {
			t, err := c(d, e)
			if err != nil {
				return nil, wrap(strconv.Itoa(i), err)
			}
			out[i] = t
		}
		return out, nil
	}
}

// convMap reads a map string → T whose values are read by c.
func convMap[T any](c conv[T]) conv[map[string]T] {
	return func(d *decoder, v any) (map[string]T, error) {
		m, err := asMap(v)
		if err != nil {
			return nil, err
		}
		out := make(map[string]T, len(m))
		for k, e := range m {
			t, err := c(d, e)
			if err != nil {
				return nil, wrap(k, err)
			}
			out[k] = t
		}
		return out, nil
	}
}

// encSlice converts an array for encoding; a nil slice gives an empty array
// (callers skip absent optionals before).
func encSlice[T any](xs []T, f func(*T) any) []any {
	out := make([]any, len(xs))
	for i := range xs {
		out[i] = f(&xs[i])
	}
	return out
}

// encMap converts a map for encoding.
func encMap[T any](m map[string]T, f func(*T) any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = f(&v)
	}
	return out
}

// nonNilBytes keeps a required bin field a bin (nil would encode as nil).
func nonNilBytes(b []byte) []byte {
	if b == nil {
		return []byte{}
	}
	return b
}

func boundedString(min, max int) conv[string] {
	return func(d *decoder, v any) (string, error) {
		s, err := convString(d, v)
		if n := utf8.RuneCountInString(s); err == nil && (n < min || n > max) {
			return "", fmt.Errorf("string length outside %d–%d", min, max)
		}
		return s, err
	}
}

func boundedInt(min, max int64) conv[int64] {
	return func(d *decoder, v any) (int64, error) {
		n, err := convInt(d, v)
		if err == nil && (n < min || n > max) {
			return 0, fmt.Errorf("integer outside %d–%d", min, max)
		}
		return n, err
	}
}

func boundedSlice[T any](max int, c conv[[]T]) conv[[]T] {
	return func(d *decoder, v any) ([]T, error) {
		if a, ok := v.([]any); ok && len(a) > max {
			return nil, fmt.Errorf("array exceeds %d items", max)
		}
		return c(d, v)
	}
}
