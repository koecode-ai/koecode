// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestIdentityIsKept(t *testing.T) {
	cfg, err := OpenConfig(filepath.Join(t.TempDir(), "cfg"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := cfg.Identity("uno")
	if err != nil {
		t.Fatal(err)
	}
	b, err := cfg.Identity("otro")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Certificate[0], b.Certificate[0]) {
		t.Fatal("a second Identity made a new certificate")
	}
	if a.Leaf == nil || a.Leaf.Subject.CommonName != "uno" {
		t.Fatalf("leaf %+v", a.Leaf)
	}
	private.Check(t, filepath.Join(cfg.Dir, certFile), filepath.Join(cfg.Dir, keyFile))
}

func TestFindEngine(t *testing.T) {
	cfg, err := OpenConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.FindEngine("x"); err == nil || !strings.Contains(err.Error(), "no engine paired") {
		t.Fatalf("empty: %v", err)
	}
	linux := Engine{Name: "linux", EngineID: "aaaa1111-0000", FP: "f1", Hosts: []string{"10.0.0.2", "box.local"}, Port: 8765}
	if err := cfg.SaveEngine(linux); err != nil {
		t.Fatal(err)
	}
	// One engine: a new address is taken as where it moved.
	e, err := cfg.FindEngine("10.0.0.9:9000")
	if err != nil || e.EngineID != linux.EngineID || e.Addrs()[0] != "10.0.0.9:9000" {
		t.Fatalf("moved: %+v %v", e, err)
	}
	mac := Engine{Name: "mac", EngineID: "bbbb2222-0000", FP: "f2", Hosts: []string{"127.0.0.1"}, Port: 18765}
	if err := cfg.SaveEngine(mac); err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]string{
		"linux":           linux.EngineID,
		"MAC":             mac.EngineID,
		"bbbb":            mac.EngineID,
		"aaaa1111-0000":   linux.EngineID,
		"box.local:8765":  linux.EngineID,
		"127.0.0.1:18765": mac.EngineID,
	} {
		e, err := cfg.FindEngine(ref)
		if err != nil || e.EngineID != want {
			t.Errorf("%s: %+v %v", ref, e, err)
		}
	}
	if _, err := cfg.FindEngine("10.0.0.9:9000"); err == nil {
		t.Error("an unknown address with two engines was accepted")
	}
	// Pairing again replaces the engine.
	mac.Hosts = []string{"192.168.1.5"}
	if err := cfg.SaveEngine(mac); err != nil {
		t.Fatal(err)
	}
	list, _ := cfg.Engines()
	if len(list) != 2 || list[1].Hosts[0] != "192.168.1.5" {
		t.Fatalf("list %+v", list)
	}
	if err := cfg.RemoveEngine(linux.EngineID); err != nil {
		t.Fatal(err)
	}
	if list, _ := cfg.Engines(); len(list) != 1 || list[0].Name != "mac" {
		t.Fatalf("after remove %+v", list)
	}
}

func TestResolve(t *testing.T) {
	items := []struct{ id, name string }{
		{"AB12-1", "uno"}, {"AB34-2", "dos"}, {"CD56-3", "dos"}, {"EF78-4", "ab"},
	}
	item := func(i int) (string, string) { return items[i].id, items[i].name }
	for ref, want := range map[string]int{"ab12-1": 0, "AB3": 1, "CD": 2, "uno": 0, "EF78-4": 3} {
		if i, err := resolve(len(items), ref, "session", item); err != nil || i != want {
			t.Errorf("%s: %d %v", ref, i, err)
		}
	}
	for _, ref := range []string{"AB", "dos", "zz", ""} {
		if _, err := resolve(len(items), ref, "session", item); err == nil {
			t.Errorf("%q resolved", ref)
		}
	}
}

func TestHello(t *testing.T) {
	h := NewHello(Options{DeviceName: "yo", AppVersion: "1.2"})
	if h.Client.Kind != koewire.ClientKindCLI || h.Client.DeviceName != "yo" || h.Client.AppVersion != "1.2" || h.ProtocolVersion != 5 || h.MinProtocolVersion != 5 {
		t.Fatalf("hello %+v", h)
	}
	if id := NewMessageID(); len(id) != 36 || id != strings.ToUpper(id) || id[14] != '4' {
		t.Fatalf("message id %q", id)
	}
}

// RemoveEngine forgets an engine by its engine_id.
func (c *Config) RemoveEngine(engineID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	list, err := c.engines()
	if err != nil {
		return err
	}
	out := list[:0]
	for _, e := range list {
		if e.EngineID != engineID {
			out = append(out, e)
		}
	}
	return c.writeEngines(out)
}
