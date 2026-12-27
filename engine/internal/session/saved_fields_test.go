// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// fill gives every exported field reachable from v a value that is not
// zero, seed making the values differ from field to field. Pointers,
// slices and maps already set are filled in place.
func fill(v reflect.Value, seed int) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		fill(v.Elem(), seed)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fill(v.Field(i), seed*31+i+1)
			}
		}
	case reflect.String:
		v.SetString(fmt.Sprint("v", seed))
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(int64(seed%100 + 1))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(uint64(seed%100 + 1))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(float64(seed%100) + 0.5)
	case reflect.Slice:
		if v.Len() == 0 {
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		}
		for i := range v.Len() {
			fill(v.Index(i), seed+i)
		}
	case reflect.Map:
		if v.IsNil() {
			v.Set(reflect.MakeMap(v.Type()))
		}
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(k, seed)
		fill(e, seed+1)
		v.SetMapIndex(k, e)
	}
}

// copySaved and savedSessionKeys must name the same fields: the registry
// writes the keys, and UpdateSaved brings the Session in step with the
// fields copySaved copies. Every key of a Session is walked both ways.
func TestCopySavedFollowsSavedSessionKeys(t *testing.T) {
	var full koewire.Session
	fill(reflect.ValueOf(&full).Elem(), 1)
	fullKeys, err := jsonFields(full)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := jsonFields(koewire.Session{})
	if err != nil {
		t.Fatal(err)
	}
	saved := map[string]bool{}
	for _, k := range savedSessionKeys {
		if _, ok := fullKeys[k]; !ok {
			t.Errorf("savedSessionKeys names %q, which a Session does not have", k)
		}
		saved[k] = true
	}

	// From a full Session into an empty one: the saved keys arrive and
	// nothing else does.
	var into koewire.Session
	copySaved(&into, &full)
	got, err := jsonFields(into)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range fullKeys {
		switch {
		case saved[k] && !bytes.Equal(got[k], want):
			t.Errorf("copySaved does not copy %q, which is in savedSessionKeys", k)
		case !saved[k] && !bytes.Equal(got[k], empty[k]):
			t.Errorf("copySaved copies %q, which is not in savedSessionKeys", k)
		}
	}

	// From an empty Session over a full one: the saved keys are cleared
	// and the rest is kept.
	over := cloneSession(&full)
	copySaved(&over, &koewire.Session{})
	if got, err = jsonFields(over); err != nil {
		t.Fatal(err)
	}
	for k, want := range fullKeys {
		switch {
		case saved[k] && !bytes.Equal(got[k], empty[k]):
			t.Errorf("copySaved does not clear %q, which is in savedSessionKeys", k)
		case !saved[k] && !bytes.Equal(got[k], want):
			t.Errorf("copySaved changes %q, which is not in savedSessionKeys", k)
		}
	}

	// The copy shares no memory with its source: changing the source in
	// place leaves it as it was.
	before, _ := jsonFields(into)
	fill(reflect.ValueOf(&full).Elem(), 7)
	after, _ := jsonFields(into)
	for k := range before {
		if !bytes.Equal(before[k], after[k]) {
			t.Errorf("copySaved shares %q with its source", k)
		}
	}
}
