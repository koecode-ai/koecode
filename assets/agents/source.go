// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agenticons

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Decision says what an id of the attributions draws.
type Decision string

const (
	// Official: the holder's official logo, unmodified, used only to identify the agent; the id has its SVG.
	Official Decision = "official"
	// Own: artwork of the project itself (the generic icon); the id has its SVG.
	Own Decision = "own"
	// Generic: the agent draws the generic icon and has no SVG.
	Generic Decision = "generic"
)

// Attribution is the entry of one id in attributions.json.
type Attribution struct {
	Holder        string   `json:"holder"`
	SourceURL     string   `json:"source_url"`
	GuidelinesURL string   `json:"guidelines_url"`
	License       string   `json:"license"`
	Retrieved     string   `json:"retrieved"`
	Decision      Decision `json:"decision"`
	Reason        string   `json:"reason"`
}

// Source is the validated common source: the icons by id (the generic one among them) and the attributions.
type Source struct {
	icons        map[string]*Icon
	Attributions map[string]Attribution
}

// idPattern is what a source file name (an id) may be. A dot would make the desktop's <id>.light.svg ambiguous.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// SourceError is a problem with one file of the source.
type SourceError struct {
	File   string
	Reason string
}

func (e *SourceError) Error() string { return e.File + ": " + e.Reason }

// Load reads and validates the source folder (icons/). Every problem found is returned, each naming its file and
// the reason.
func Load(fsys fs.FS) (*Source, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	src := &Source{icons: map[string]*Icon{}}
	var errs []error
	fail := func(file, format string, args ...any) {
		errs = append(errs, &SourceError{File: file, Reason: fmt.Sprintf(format, args...)})
	}
	haveAttributions := false
	for _, e := range entries {
		name := e.Name()
		switch {
		case name == AttributionsFile:
			haveAttributions = true
		case e.IsDir():
			fail(name, "the source holds only the icons and %s, no folders", AttributionsFile)
		case strings.HasSuffix(name, ".svg"):
			id := strings.TrimSuffix(name, ".svg")
			if !idPattern.MatchString(id) {
				fail(name, "the file name must be the catalog id ([A-Za-z0-9][A-Za-z0-9_-]*)")
				continue
			}
			data, err := fs.ReadFile(fsys, name)
			if err != nil {
				fail(name, "%v", err)
				continue
			}
			icon, err := parseIcon(id, data)
			if err != nil {
				fail(name, "%v", err)
				continue
			}
			src.icons[id] = icon
		default:
			fail(name, "the source holds only <id>.svg files and %s", AttributionsFile)
		}
	}
	if !haveAttributions {
		fail(AttributionsFile, "missing")
	} else if err := src.loadAttributions(fsys); err != nil {
		errs = append(errs, err)
	} else {
		errs = append(errs, src.matchAttributions(fsys)...)
	}
	if _, ok := src.icons[GenericID]; !ok && !hasFile(fsys, GenericID+".svg") {
		fail(GenericID+".svg", "missing: every id without an icon of its own draws it")
	}
	errs = append(errs, src.checkAndroidNames()...)
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return src, nil
}

func hasFile(fsys fs.FS, name string) bool {
	_, err := fs.Stat(fsys, name)
	return err == nil
}

func (s *Source) loadAttributions(fsys fs.FS) error {
	data, err := fs.ReadFile(fsys, AttributionsFile)
	if err != nil {
		return &SourceError{File: AttributionsFile, Reason: err.Error()}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var attrs map[string]Attribution
	if err := dec.Decode(&attrs); err != nil {
		return &SourceError{File: AttributionsFile, Reason: "not valid: " + err.Error()}
	}
	s.Attributions = attrs
	return nil
}

// matchAttributions checks that the SVGs and the attributions correspond one to one: an official or own entry has
// its SVG, a generic entry has none, and every entry carries all its fields.
func (s *Source) matchAttributions(fsys fs.FS) []error {
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, &SourceError{File: AttributionsFile, Reason: fmt.Sprintf(format, args...)})
	}
	for _, id := range sortedKeys(s.Attributions) {
		a := s.Attributions[id]
		svg := hasFile(fsys, id+".svg")
		switch a.Decision {
		case Official, Own:
			if !svg {
				fail("%q is %s but has no %s.svg", id, a.Decision, id)
			}
		case Generic:
			if svg {
				fail("%q draws the generic icon but has its own %s.svg: remove one of them", id, id)
			}
			if id == GenericID {
				fail("%q is the generic icon itself: its decision is %q", id, Own)
			}
		default:
			fail("%q has the decision %q: it must be %q, %q or %q", id, a.Decision, Official, Own, Generic)
		}
		required := map[string]string{"holder": a.Holder, "license": a.License, "retrieved": a.Retrieved, "reason": a.Reason}
		if a.Decision != Own {
			required["source_url"] = a.SourceURL
			required["guidelines_url"] = a.GuidelinesURL
		}
		for _, field := range sortedKeys(required) {
			if strings.TrimSpace(required[field]) == "" {
				fail("%q has no %s", id, field)
			}
		}
		for field, url := range map[string]string{"source_url": a.SourceURL, "guidelines_url": a.GuidelinesURL} {
			if url != "" && !strings.HasPrefix(url, "https://") {
				fail("%q: %s must be an https URL", id, field)
			}
		}
		if a.Retrieved != "" {
			if _, err := time.Parse("2006-01-02", a.Retrieved); err != nil {
				fail("%q: retrieved must be a date, YYYY-MM-DD", id)
			}
		}
	}
	entries, _ := fs.ReadDir(fsys, ".")
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".svg")
		if !ok || e.IsDir() {
			continue
		}
		if _, ok := s.Attributions[id]; !ok {
			fail("%s.svg has no entry", id)
		}
	}
	return errs
}

// checkAndroidNames rejects two ids that translate to the same Android resource name.
func (s *Source) checkAndroidNames() []error {
	var errs []error
	seen := map[string]string{}
	for _, id := range s.IDs() {
		name := AndroidResourceName(id)
		if other, ok := seen[name]; ok {
			errs = append(errs, &SourceError{File: id + ".svg", Reason: fmt.Sprintf("its Android resource name %s is the same as the one of %q", name, other)})
			continue
		}
		seen[name] = id
	}
	return errs
}

// IDs returns the ids with an icon of their own, the generic one among them, sorted.
func (s *Source) IDs() []string { return sortedKeys(s.icons) }

// HasIcon reports whether id has an icon of its own in the source.
func (s *Source) HasIcon(id string) bool { _, ok := s.icons[id]; return ok }

// Covers reports whether the source accounts for id: either it has its icon, or its attribution says that it
// draws the generic one because of its brand.
func (s *Source) Covers(id string) bool {
	if s.HasIcon(id) {
		return true
	}
	a, ok := s.Attributions[id]
	return ok && a.Decision == Generic
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
