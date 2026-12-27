// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/jsonfile"
)

// DirName is the store's folder in the engine's data directory:
// <data>/processes/<project_id>.json, one file per project (the engine
// keeps its own data, never the app's files).
const DirName = "processes"

// fileVersion is the version of a project's file.
const fileVersion = 1

// Definition is a process as the engine keeps it: what the user defined,
// not its live state. Folder and URL are empty when unset.
type Definition struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	// Folder is relative to the project's root, absolute, or starts with
	// "~"; empty runs at the root.
	Folder string `json:"folder,omitempty"`
	// URL is where it serves, if anywhere.
	URL       string    `json:"url,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// projectFile is one project's file.
type projectFile struct {
	Version   int          `json:"version"`
	Processes []Definition `json:"processes"`
}

// Input is what process.define asks for. Every text is trimmed; an empty
// Folder or URL is no value.
type Input struct {
	// ID is the process to change, or the id of a new one; empty finds
	// the process by Name, or makes a new id.
	ID      string
	Name    string
	Command string
	Folder  string
	URL     string
}

// Store keeps the process definitions of every project, in one jsonfile per
// project. It is safe for concurrent use.
type Store struct {
	dir string
	now func() time.Time

	// writeMu orders the writes: one that adds a process id (Define, Add)
	// checks every project's file, since a process id is unique among all
	// projects (a process's terminal is named by its id alone: terminal.*
	// slot process, session_id = the process id), and a project's file is
	// not written again once RemoveProject deleted it.
	writeMu sync.Mutex

	mu    sync.Mutex
	files map[string]*jsonfile.File[projectFile]
	// Recovered are the files that could not be read and were moved aside.
	recovered []string
}

// lowerUUID is a project or process id as the engine has them (KoeWire).
var lowerUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// validID reports whether id is a lower-case UUID: a project id that can
// name a file, or a process id.
func validID(id string) bool { return lowerUUID.MatchString(id) }

// Dir is the store's folder.
func (s *Store) Dir() string { return s.dir }

// OpenStore opens the store in dir (<data>/processes), loading every
// project's file in it. now dates new definitions (time.Now when nil).
func OpenStore(dir string, now func() time.Time) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	s := &Store{dir: dir, now: now, files: map[string]*jsonfile.File[projectFile]{}}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() || !validID(id) {
			continue
		}
		if _, err := s.file(id); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Recovered lists the files that could not be read at open and were moved
// aside (their projects start with no process).
func (s *Store) Recovered() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.recovered)
}

// file is projectID's file, opened on first use.
func (s *Store) file(projectID string) (*jsonfile.File[projectFile], error) {
	if !validID(projectID) {
		return nil, fmt.Errorf("processes: invalid project id %q", projectID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.files[projectID]; f != nil {
		return f, nil
	}
	f, recovered, err := jsonfile.Open(filepath.Join(s.dir, projectID+".json"), jsonfile.Options[projectFile]{})
	if err != nil {
		return nil, err
	}
	if recovered != "" {
		s.recovered = append(s.recovered, recovered)
	}
	s.files[projectID] = f
	return f, nil
}

// existing is projectID's file if it was opened or exists on disk, without
// creating it.
func (s *Store) existing(projectID string) *jsonfile.File[projectFile] {
	s.mu.Lock()
	f := s.files[projectID]
	s.mu.Unlock()
	return f
}

// List is projectID's definitions in the order they were created.
func (s *Store) List(projectID string) []Definition {
	f := s.existing(projectID)
	if f == nil {
		return nil
	}
	return f.Snapshot().Processes
}

// Projects lists the projects that have a file, sorted.
func (s *Store) Projects() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.files))
	for id, f := range s.files {
		var n int
		f.View(func(v *projectFile) { n = len(v.Processes) })
		if n > 0 {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// Get is projectID's definition id.
func (s *Store) Get(projectID, id string) (Definition, bool) {
	for _, d := range s.List(projectID) {
		if d.ID == id {
			return d, true
		}
	}
	return Definition{}, false
}

// takenElsewhere reports whether a project other than projectID has a
// process id. s.writeMu is held.
func (s *Store) takenElsewhere(projectID, id string) bool {
	s.mu.Lock()
	files := make([]*jsonfile.File[projectFile], 0, len(s.files))
	for pid, f := range s.files {
		if pid != projectID {
			files = append(files, f)
		}
	}
	s.mu.Unlock()
	for _, f := range files {
		taken := false
		f.View(func(v *projectFile) {
			taken = slices.ContainsFunc(v.Processes, func(d Definition) bool { return d.ID == id })
		})
		if taken {
			return true
		}
	}
	return false
}

// Define creates or changes a definition of projectID: the one
// with in.ID when there is one, a new one with in.ID when it is not taken
// (in any project: conflict otherwise), and without in.ID the one called
// in.Name or a new one. It returns the definition saved and, when it
// changed one, the one before.
func (s *Store) Define(projectID string, in Input) (def Definition, prev *Definition, err error) {
	in = in.trimmed()
	switch {
	case in.Name == "":
		return def, nil, errNameRequired()
	case in.Command == "":
		return def, nil, errCommandRequired()
	case in.ID != "" && !validID(in.ID):
		return def, nil, errBadID(in.ID)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	f, err := s.file(projectID)
	if err != nil {
		return def, nil, err
	}
	err = f.Update(func(v *projectFile) error {
		v.Version = fileVersion
		at := -1
		for i, d := range v.Processes {
			if (in.ID != "" && d.ID == in.ID) || (in.ID == "" && strings.EqualFold(d.Name, in.Name)) {
				at = i
				break
			}
		}
		for i, d := range v.Processes {
			if i != at && strings.EqualFold(d.Name, in.Name) {
				return errNameTaken(in.Name)
			}
		}
		if at < 0 {
			id := in.ID
			if id == "" {
				id = ids.UUID()
			} else if s.takenElsewhere(projectID, id) {
				return errIDTaken(id)
			}
			def = Definition{ID: id, CreatedAt: s.now().UTC().Truncate(time.Millisecond)}
		} else {
			old := v.Processes[at]
			prev, def = &old, old
		}
		def.Name, def.Command, def.Folder, def.URL = in.Name, in.Command, in.Folder, in.URL
		if at < 0 {
			v.Processes = append(v.Processes, def)
		} else {
			v.Processes[at] = def
		}
		return nil
	})
	return def, prev, err
}

// Remove deletes projectID's definition id.
func (s *Store) Remove(projectID, id string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	f := s.existing(projectID)
	if f == nil {
		return errProcessNotFound(id)
	}
	return f.Update(func(v *projectFile) error {
		i := slices.IndexFunc(v.Processes, func(d Definition) bool { return d.ID == id })
		if i < 0 {
			return errProcessNotFound(id)
		}
		v.Processes = slices.Delete(v.Processes, i, i+1)
		return nil
	})
}

// RemoveProject forgets every definition of projectID and deletes its file
// (the project was removed). It returns the definitions it had.
func (s *Store) RemoveProject(projectID string) ([]Definition, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	f := s.files[projectID]
	delete(s.files, projectID)
	s.mu.Unlock()
	if f == nil {
		return nil, nil
	}
	defs := f.Snapshot().Processes
	if err := os.Remove(f.Path()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return defs, err
	}
	return defs, nil
}

// Add keeps definitions as they are (the importer's): those whose id or
// name (regardless of case) the project already has, or whose id another
// project has, are skipped. It returns how many it added.
func (s *Store) Add(projectID string, defs []Definition) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	f, err := s.file(projectID)
	if err != nil {
		return 0, err
	}
	var added int
	err = f.Update(func(v *projectFile) error {
		v.Version = fileVersion
		added = 0
		for _, d := range defs {
			if !validID(d.ID) || slices.ContainsFunc(v.Processes, func(o Definition) bool {
				return o.ID == d.ID || strings.EqualFold(o.Name, d.Name)
			}) || s.takenElsewhere(projectID, d.ID) {
				continue
			}
			v.Processes = append(v.Processes, d)
			added++
		}
		return nil
	})
	return added, err
}

func (in Input) trimmed() Input {
	return Input{
		ID:      ids.Norm(in.ID),
		Name:    strings.TrimSpace(in.Name),
		Command: strings.TrimSpace(in.Command),
		Folder:  strings.TrimSpace(in.Folder),
		URL:     strings.TrimSpace(in.URL),
	}
}

// Replace makes defs projectID's definitions, in their order: those whose
// id another project has, or whose id or name (regardless of case) an
// earlier one of defs has, are left out. It returns the definitions kept
// and those the project had.
func (s *Store) Replace(projectID string, defs []Definition) (kept, old []Definition, err error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	f, err := s.file(projectID)
	if err != nil {
		return nil, nil, err
	}
	kept = []Definition{}
	for _, d := range defs {
		if !validID(d.ID) || slices.ContainsFunc(kept, func(o Definition) bool {
			return o.ID == d.ID || strings.EqualFold(o.Name, d.Name)
		}) || s.takenElsewhere(projectID, d.ID) {
			continue
		}
		kept = append(kept, d)
	}
	err = f.Update(func(v *projectFile) error {
		old = v.Processes
		v.Version = fileVersion
		v.Processes = slices.Clone(kept)
		return nil
	})
	return kept, old, err
}
