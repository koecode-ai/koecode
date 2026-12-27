// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package localnet

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/testutil/denied"
)

func TestTheSettingIsKeptAndWithoutItTheDefault(t *testing.T) {
	dir := t.TempDir()
	s, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Off on every system, without exceptions: the user turns it on.
	for _, system := range []string{"darwin", "linux", "windows"} {
		if DefaultOn(system) {
			t.Errorf("%s: on by default", system)
		}
		if s.On(system) != DefaultOn(system) {
			t.Errorf("%s: no setting reads %v, want the default %v", system, s.On(system), DefaultOn(system))
		}
	}
	if err := Save(dir, false); err != nil {
		t.Fatal(err)
	}
	if s, err = Read(dir); err != nil || s.On("windows") || s.On("linux") {
		t.Fatalf("after Save(false): %+v, %v", s, err)
	}
	if err := Save(dir, true); err != nil {
		t.Fatal(err)
	}
	if s, err = Read(dir); err != nil || !s.On("windows") {
		t.Fatalf("after Save(true): %+v, %v", s, err)
	}
}

func TestABrokenFileIsAnError(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, SettingsFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("a broken file read without error")
	}
}

func TestAdditionalAddressImportAndPatches(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, true); err != nil {
		t.Fatal(err)
	}
	check := func(flag, want string) {
		t.Helper()
		s, err := Load(dir, flag, slog.Default())
		if err != nil || !s.On("linux") || s.AdditionalAddress == nil || *s.AdditionalAddress != want {
			t.Fatalf("load: %+v, %v", s, err)
		}
	}
	check("old.example", "old.example")
	check("invalid flag", "old.example")
	if _, err := Update(dir, Settings{Enabled: new(false), AdditionalAddress: new("bad/path")}, slog.Default()); err == nil {
		t.Fatal("invalid combined change")
	}
	check("", "old.example")
	if _, err := Update(dir, Settings{AdditionalAddress: new("new.example:123")}, slog.Default()); err != nil {
		t.Fatal(err)
	}
	check("old.example", "new.example:123")
	if _, err := Update(dir, Settings{AdditionalAddress: new("")}, slog.Default()); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, true); err != nil {
		t.Fatal(err)
	}
	check("old.example", "")
	s, err := Load(t.TempDir(), "example.org", slog.Default())
	if err != nil || s.Enabled != nil {
		t.Fatalf("lost default: %+v, %v", s, err)
	}
}

func TestLocalNetworkConcurrentPatches(t *testing.T) {
	dir := t.TempDir()
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, patch := range []Settings{{Enabled: new(true)}, {AdditionalAddress: new("remote.example")}} {
		go func() {
			<-start
			_, err := Update(dir, patch, slog.Default())
			done <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	s, err := Read(dir)
	if err != nil || !s.On("darwin") || s.AdditionalAddress == nil || *s.AdditionalAddress != "remote.example" {
		t.Fatalf("concurrent changes: %+v, %v", s, err)
	}
}

// A file that cannot be read is not replaced: a change fails and a start
// goes on without writing. Once it can be read, its settings are there.
func TestUnreadableFileIsNotReplaced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, SettingsFile)
	const saved = `{"enabled":true,"additional_address":"office.example:4321"}`
	if err := os.WriteFile(path, []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	undo := denied.Reads(t, path)
	if s, err := Load(dir, "flag.example", slog.New(slog.DiscardHandler)); err != nil || s.AdditionalAddress == nil || *s.AdditionalAddress != "flag.example" {
		t.Errorf("Load: %+v, %v", s, err)
	}
	if err := Save(dir, false); err == nil {
		t.Error("a change over an unreadable file did not fail")
	}
	undo()
	if b, err := os.ReadFile(path); err != nil || string(b) != saved {
		t.Errorf("the file: %q, %v", b, err)
	}
}
