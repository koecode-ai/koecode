// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

// The Mac app's preferences (its UserDefaults: the savedProjects and
// savedSessions of SessionStore), which the engine imports from and never
// writes. Where they are read from is Configured: a fixture named by EnvVar
// in the tests, the app's domains on a Mac whose engine keeps its default
// data folder, and nothing otherwise.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Domains are the preferences domains of the Mac app, newest first: it is
// ai.koecode.mac from 2.2 and was ai.koecode.macos up to 2.1. The new app
// copies the old domain on its first launch and leaves it in place, so the
// old one is read only while the new one has no projects.
var Domains = []string{"ai.koecode.mac", "ai.koecode.macos"}

// Keys of the app's SessionStore: the JSON of [Project] and of
// [SessionConfig] as JSONEncoder() writes them, each in a <data> of the
// property list.
const (
	ProjectsKey = "savedProjects"
	SessionsKey = "savedSessions"
)

// RestoreSessionsKey is the app's «Restore sessions on launch» (a legacy Mac
// preference imported once, a Bool, true when absent): whether the sessions
// open at the last quit come back.
const RestoreSessionsKey = "restoreSessions"

// EnvVar points the engine at other preferences than the app's, as
// KOECODE_APP_DIR does for its data folder: a property list file (a value
// with a "/" or ending in ".plist", XML or binary) or a preferences domain
// (a test suite's name). The tests and the e2e set it.
const EnvVar = "KOECODE_APP_PREFS"

// readTimeout bounds `defaults export` and `plutil`.
const readTimeout = 10 * time.Second

// Source reads the app's preferences as an XML property list. It only
// reads: the engine never writes the app's data.
type Source func(ctx context.Context) ([]byte, error)

// ErrNoApp is a Source's error where there is no app to read (Linux).
var ErrNoApp = errors.New("no KoeCode app on this system")

// Configured is where this engine reads the app's preferences: EnvVar when
// set; else, on macOS, the app's Domains, unless override (--data-dir)
// moved the engine's data elsewhere (so a test never reads the user's). nil
// when there is none: nothing to import.
func Configured(override string) Source {
	return configured(runtime.GOOS, override, os.Getenv)
}

func configured(goos, override string, getenv func(string) string) Source {
	if v := strings.TrimSpace(getenv(EnvVar)); v != "" {
		if strings.Contains(v, "/") || strings.HasSuffix(v, ".plist") {
			abs, err := filepath.Abs(v)
			if err != nil {
				return func(context.Context) ([]byte, error) { return nil, fmt.Errorf("%s: %w", EnvVar, err) }
			}
			return File(abs)
		}
		return Domain(v)
	}
	if goos != "darwin" || override != "" {
		return nil
	}
	return Defaults
}

// Defaults is the Source of the app's own preferences: `defaults export
// <domain> -` of the first of Domains that holds the app's projects, which
// reads them through cfprefsd, as the app sees them. It is ErrNoApp off
// macOS.
func Defaults(ctx context.Context) ([]byte, error) {
	return exportFirst(ctx, Domains)
}

// Domain is the Source of one preferences domain (a test suite's).
func Domain(name string) Source {
	return func(ctx context.Context) ([]byte, error) { return exportFirst(ctx, []string{name}) }
}

func exportFirst(ctx context.Context, domains []string) ([]byte, error) {
	if runtime.GOOS != "darwin" {
		return nil, ErrNoApp
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	var out []byte
	for _, domain := range domains {
		exported, err := exec.CommandContext(ctx, "/usr/bin/defaults", "export", domain, "-").Output()
		if err != nil {
			return nil, fmt.Errorf("defaults export %s: %w", domain, err)
		}
		if out == nil {
			out = exported
		}
		if hasProjects(exported) {
			return exported, nil
		}
	}
	return out, nil
}

// File is the Source of a property list file: XML as it is, a binary one
// converted with plutil (macOS only).
func File(path string) Source {
	return func(ctx context.Context) ([]byte, error) {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if !bytes.HasPrefix(b, []byte("bplist")) {
			return b, nil
		}
		if runtime.GOOS != "darwin" {
			return nil, fmt.Errorf("%s: a binary property list (only XML is read here)", path)
		}
		ctx, cancel := context.WithTimeout(ctx, readTimeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-convert", "xml1", "-o", "-", "--", path).Output()
		if err != nil {
			return nil, fmt.Errorf("plutil %s: %w", path, err)
		}
		return out, nil
	}
}

// hasProjects reports whether an exported domain holds the app's projects.
func hasProjects(plist []byte) bool {
	return bytes.Contains(plist, []byte("<key>"+ProjectsKey+"</key>"))
}

// Data finds key in the top-level dictionary of an XML property list and
// returns its <data>, decoded. found is false when the key is absent.
func Data(plist []byte, key string) (data []byte, found bool, err error) {
	found, err = value(plist, key, func(d *xml.Decoder, t xml.StartElement) error {
		if t.Name.Local != "data" {
			return fmt.Errorf("%s is a <%s>, not <data>", key, t.Name.Local)
		}
		var s string
		if err := d.DecodeElement(&s, &t); err != nil {
			return err
		}
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(s), ""))
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		data = b
		return nil
	})
	if err != nil || !found {
		return nil, false, err
	}
	return data, true, nil
}

// Bool finds key in the top-level dictionary of an XML property list and
// returns its <true/> or <false/> (a @AppStorage Bool, as `defaults
// export` writes it). found is false when the key is absent.
func Bool(plist []byte, key string) (v, found bool, err error) {
	found, err = value(plist, key, func(d *xml.Decoder, t xml.StartElement) error {
		switch t.Name.Local {
		case "true":
			v = true
		case "false":
			v = false
		default:
			return fmt.Errorf("%s is a <%s>, not a boolean", key, t.Name.Local)
		}
		return d.Skip()
	})
	if err != nil || !found {
		return false, false, err
	}
	return v, true, nil
}

// value walks the top-level dictionary of an XML property list and hands
// key's value element to decode, which consumes it. found is false when
// the key is absent.
func value(plist []byte, key string, decode func(*xml.Decoder, xml.StartElement) error) (found bool, err error) {
	d := xml.NewDecoder(bytes.NewReader(plist))
	var path []string
	var lastKey string
	sawRoot := false
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			if len(path) > 0 || !sawRoot {
				return false, io.ErrUnexpectedEOF
			}
			return false, nil
		}
		if err != nil {
			return false, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch len(path) {
			case 0:
				if t.Name.Local != "plist" {
					return false, fmt.Errorf("not a property list (<%s>)", t.Name.Local)
				}
				sawRoot = true
			case 1:
				if t.Name.Local != "dict" {
					return false, fmt.Errorf("the property list is a <%s>, not a <dict>", t.Name.Local)
				}
			case 2:
				if t.Name.Local == "key" {
					var k string
					if err := d.DecodeElement(&k, &t); err != nil {
						return false, err
					}
					lastKey = k
					continue
				}
				if lastKey != key {
					if err := d.Skip(); err != nil {
						return false, err
					}
					lastKey = ""
					continue
				}
				if err := decode(d, t); err != nil {
					return false, err
				}
				return true, nil
			}
			path = append(path, t.Name.Local)
		case xml.EndElement:
			if len(path) > 0 {
				path = path[:len(path)-1]
			}
		}
	}
}
