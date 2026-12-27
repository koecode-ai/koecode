// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/tailcatnet"
)

// tailcatSecrets gathers what the engine must never write in its log: the
// addresses tcs, the node key and pre-shared key of each content of the keys
// file (tailcatnet.KeyFile), and the devices' private node keys.
type tailcatSecrets map[string]string

func (s tailcatSecrets) addresses(tcs ...string) tailcatSecrets {
	for _, tc := range tcs {
		if tc != "" {
			s["the remote address "+tc[:min(8, len(tc))]+"…"] = tc
		}
	}
	return s
}

// keyFile adds the private parts of a keys file's content.
func (s tailcatSecrets) keyFile(t *testing.T, content []byte) tailcatSecrets {
	t.Helper()
	var k map[string]any
	if err := json.Unmarshal(content, &k); err != nil {
		t.Fatalf("the keys file: %v", err)
	}
	for _, field := range []string{"node_key", "psk"} {
		v, _ := k[field].(string)
		if v == "" {
			t.Fatalf("the keys file has no %s", field)
		}
		s.text("the engine's "+field, v)
	}
	return s
}

// devices adds the devices' private node keys.
func (s tailcatSecrets) devices(t *testing.T, keys ...tunnelKey) tailcatSecrets {
	t.Helper()
	for _, k := range keys {
		b, err := k.priv.MarshalText()
		if err != nil {
			t.Fatal(err)
		}
		s.text("a device's private node key", string(b))
	}
	return s
}

// text adds a key's text and, when it has a type prefix ("privkey:…"),
// the bare value too.
func (s tailcatSecrets) text(what, v string) {
	s[what] = v
	if _, bare, ok := strings.Cut(v, ":"); ok && len(bare) >= 16 {
		s[what+" (bare)"] = bare
	}
}

// checkNoTailcatSecrets fails when the engine's log (at debug level, with
// Tailcat's own lines) or its output carries any of secrets.
func (r *serveRun) checkNoTailcatSecrets(t *testing.T, secrets tailcatSecrets) {
	t.Helper()
	log, err := os.ReadFile(filepath.Join(r.data, LogsDir, EngineLogName))
	if err != nil {
		t.Fatal(err)
	}
	if len(log) == 0 {
		t.Fatal("the engine's log is empty")
	}
	out := r.stderr.String()
	for what, v := range secrets {
		if strings.Contains(string(log), v) {
			t.Errorf("the engine's log carries %s", what)
		}
		if strings.Contains(out, v) {
			t.Errorf("the engine's output carries %s", what)
		}
	}
}

// readKeyFile is the engine's keys file now.
func (r *serveRun) readKeyFile(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.engine.dirs.State, tailcatnet.KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
