// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/wire/koewire"
)

// The layout of a scope's plugin folder.
const (
	globalFolder   = "global"
	projectsFolder = "projects"
	skillsFolder   = "skills"
	notesFolder    = "notes"
	metadataFile   = "entry.json"
	manifestPath   = ".claude-plugin/plugin.json"
	// trashFolder is the engine's own trash (the app uses the macOS
	// Trash): a dot folder of the store, outside every plugin folder.
	trashFolder = ".trash"
)

// kindFolder is the folder of a kind's entries: procedures in skills/ (the
// CLI serves them as skills), notes in notes/ (the CLI ignores it).
func kindFolder(k koewire.KnowledgeKind) string {
	if k == koewire.KnowledgeKindProcedure {
		return skillsFolder
	}
	return notesFolder
}

// documentName is the entry's Markdown document.
func documentName(k koewire.KnowledgeKind) string {
	if k == koewire.KnowledgeKindProcedure {
		return "SKILL.md"
	}
	return "NOTE.md"
}

// kinds are the kinds in the order the index is loaded.
var kinds = []koewire.KnowledgeKind{koewire.KnowledgeKindProcedure, koewire.KnowledgeKindNote}

// folder is the scope's plugin folder.
func (s *Store) folder(sc Scope) string {
	if sc.Kind == koewire.KnowledgeScopeGlobal {
		return filepath.Join(s.cfg.Dir, globalFolder)
	}
	return filepath.Join(s.cfg.Dir, projectsFolder, sc.ProjectID)
}

// entryFolder is the folder of an entry: <scope>/<skills|notes>/<slug>.
func (s *Store) entryFolder(sc Scope, e koewire.KnowledgeEntry) string {
	return filepath.Join(s.folder(sc), kindFolder(e.Kind), e.Slug)
}

// diskEntry is entry.json: the format the Mac app wrote, with its keys
// (summary is "description"), ISO 8601 dates (whole seconds, isoLayout), an
// upper-case UUID and the author as Swift encodes an enum with associated
// values. Fields in key order.
type diskEntry struct {
	Author      map[string]map[string]string `json:"author"`
	CreatedAt   string                       `json:"createdAt"`
	Description string                       `json:"description"`
	ID          string                       `json:"id"`
	Kind        string                       `json:"kind"`
	Reviewed    bool                         `json:"reviewed"`
	Slug        string                       `json:"slug"`
	Tags        []string                     `json:"tags"`
	Title       string                       `json:"title"`
	UpdatedAt   string                       `json:"updatedAt"`
}

// isoLayout is how entry.json writes a date.
const isoLayout = "2006-01-02T15:04:05Z07:00"

func toDisk(e koewire.KnowledgeEntry) diskEntry {
	author := map[string]string{}
	if e.Author == koewire.KnowledgeAuthorSession {
		name := ""
		if e.AuthorSession != nil {
			name = *e.AuthorSession
		}
		author["name"] = name
	}
	tags := e.Tags
	if tags == nil {
		tags = []string{}
	}
	return diskEntry{
		Author:      map[string]map[string]string{string(e.Author): author},
		CreatedAt:   time.UnixMilli(e.CreatedAt).UTC().Format(isoLayout),
		Description: e.Description,
		ID:          strings.ToUpper(e.ID),
		Kind:        string(e.Kind),
		Reviewed:    e.Reviewed,
		Slug:        e.Slug,
		Tags:        tags,
		Title:       e.Title,
		UpdatedAt:   time.UnixMilli(e.UpdatedAt).UTC().Format(isoLayout),
	}
}

// fromDisk decodes entry.json (the engine's or the app's).
func fromDisk(data []byte) (koewire.KnowledgeEntry, error) {
	var d diskEntry
	if err := json.Unmarshal(data, &d); err != nil {
		return koewire.KnowledgeEntry{}, err
	}
	id := strings.ToLower(d.ID)
	if !ids.IsUUID(id) {
		return koewire.KnowledgeEntry{}, fmt.Errorf("invalid id %q", d.ID)
	}
	created, err := time.Parse(time.RFC3339, d.CreatedAt)
	if err != nil {
		return koewire.KnowledgeEntry{}, fmt.Errorf("createdAt: %w", err)
	}
	updated, err := time.Parse(time.RFC3339, d.UpdatedAt)
	if err != nil {
		return koewire.KnowledgeEntry{}, fmt.Errorf("updatedAt: %w", err)
	}
	if len(d.Author) != 1 {
		return koewire.KnowledgeEntry{}, fmt.Errorf("invalid author")
	}
	e := koewire.KnowledgeEntry{
		ID:          id,
		Kind:        koewire.KnowledgeKind(d.Kind),
		Slug:        d.Slug,
		Title:       d.Title,
		Description: d.Description,
		Tags:        d.Tags,
		CreatedAt:   created.UnixMilli(),
		UpdatedAt:   updated.UnixMilli(),
		Reviewed:    d.Reviewed,
	}
	if e.Tags == nil {
		e.Tags = []string{}
	}
	for k, v := range d.Author {
		e.Author = koewire.KnowledgeAuthor(k)
		if e.Author == koewire.KnowledgeAuthorSession {
			name := v["name"]
			e.AuthorSession = &name
		}
	}
	return e, nil
}

// loadIndex reads every scope on disk: global and each projects/<id>
// (lower-case UUID folders). The folder is the truth about kind and slug:
// it is what the CLI reads. An unreadable entry.json is logged and left
// out; its folder stays as it is, and its slug taken (occupied).
func (s *Store) loadIndex() map[Scope][]koewire.KnowledgeEntry {
	scopes := []Scope{Global()}
	if names, err := os.ReadDir(filepath.Join(s.cfg.Dir, projectsFolder)); err == nil {
		for _, n := range names {
			if n.IsDir() && ids.IsUUID(n.Name()) && strings.ToLower(n.Name()) == n.Name() {
				scopes = append(scopes, Project(n.Name()))
			}
		}
	}
	index := map[Scope][]koewire.KnowledgeEntry{}
	for _, sc := range scopes {
		if entries := s.loadEntries(sc); len(entries) > 0 {
			index[sc] = entries
		}
	}
	return index
}

func (s *Store) loadEntries(sc Scope) []koewire.KnowledgeEntry {
	var entries []koewire.KnowledgeEntry
	for _, k := range kinds {
		dir := filepath.Join(s.folder(sc), kindFolder(k))
		slugs, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, slug := range slugs {
			if strings.HasPrefix(slug.Name(), ".") || !slug.IsDir() {
				continue
			}
			folder := filepath.Join(dir, slug.Name())
			path := filepath.Join(folder, metadataFile)
			if err := finishWrite(folder, k); err != nil {
				s.cfg.Log.Error("knowledge entry left halfway through a change", "path", folder, "err", err)
			}
			data, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			var e koewire.KnowledgeEntry
			if err == nil {
				e, err = fromDisk(data)
			}
			if err != nil {
				s.cfg.Log.Error("unreadable knowledge entry", "path", path, "err", err)
				continue
			}
			e.Kind = k
			e.Slug = slug.Name()
			entries = append(entries, e)
		}
	}
	return entries
}

// readDocument is the entry's body without its frontmatter, and its
// attached files relative to its folder.
func (s *Store) readDocument(sc Scope, e koewire.KnowledgeEntry) (body string, files []string, err error) {
	body, err = s.readBodyFile(sc, e)
	if err != nil {
		return "", nil, err
	}
	return body, attachedFiles(s.entryFolder(sc, e)), nil
}

// readBodyFile is the entry's body as its document holds it, without the
// frontmatter.
func (s *Store) readBodyFile(sc Scope, e koewire.KnowledgeEntry) (string, error) {
	text, err := os.ReadFile(filepath.Join(s.entryFolder(sc, e), documentName(e.Kind)))
	if err != nil {
		return "", err
	}
	return stripFrontmatter(string(text)), nil
}

// readBody is the body alone ("" when it cannot be read), for search.
func (s *Store) readBody(sc Scope, e koewire.KnowledgeEntry) string {
	body, _ := s.readBodyFile(sc, e)
	return body
}

// attachedFiles is every regular file under folder but the entry's own
// (SKILL.md, NOTE.md, entry.json at its top), relative and sorted.
func attachedFiles(folder string) []string {
	files := []string{}
	_ = filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(folder, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		switch rel {
		case "SKILL.md", "NOTE.md", metadataFile:
		default:
			files = append(files, rel)
		}
		return nil
	})
	sort.Strings(files)
	return files
}

// stripFrontmatter drops a leading "---\n…\n---\n" block and the newlines
// around the body.
func stripFrontmatter(text string) string {
	if !strings.HasPrefix(text, "---\n") {
		return text
	}
	i := strings.Index(text[4:], "\n---\n")
	if i < 0 {
		return text
	}
	return strings.Trim(text[4+i+len("\n---\n"):], "\n\r\u0085  ")
}

// document is a SKILL.md or NOTE.md: Claude Code's frontmatter (name =
// slug, description quoted) and the body.
func document(e koewire.KnowledgeEntry, body string) string {
	return "---\nname: " + e.Slug + "\ndescription: " + yamlQuoted(e.Description) +
		"\n---\n\n" + strings.TrimSpace(body) + "\n"
}

func yamlQuoted(text string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", " ")
	return `"` + r.Replace(text) + `"`
}

// writeEntry writes e to disk: a new entry in a folder of its own, an
// existing one in its folder, moved from previous's when its kind or slug
// changed. body nil keeps the current text, rewritten so the frontmatter
// follows the new slug and description: that document must then be readable,
// or nothing on disk changes. A failure leaves the disk as it was.
func (s *Store) writeEntry(sc Scope, e koewire.KnowledgeEntry, body *string, previous *koewire.KnowledgeEntry) (err error) {
	text := ""
	switch {
	case body != nil:
		text = *body
	case previous != nil:
		old, err := os.ReadFile(filepath.Join(s.entryFolder(sc, *previous), documentName(previous.Kind)))
		if err != nil {
			return err
		}
		text = stripFrontmatter(string(old))
	}
	if err := s.ensureManifest(sc); err != nil {
		return err
	}
	target := s.entryFolder(sc, e)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	if previous == nil {
		// Only a folder made here is written to, and removed on a failure.
		if err := os.Mkdir(target, 0o700); err != nil {
			return err
		}
		defer func() {
			if err != nil {
				_ = os.RemoveAll(target)
			}
		}()
		return writeFiles(target, e, text, nil)
	}
	if source := s.entryFolder(sc, *previous); source != target {
		moved := os.Rename(source, target)
		if moved != nil && !errors.Is(moved, fs.ErrNotExist) {
			return moved
		}
		defer func() {
			if err != nil && moved == nil {
				_ = os.Rename(target, source)
			}
		}()
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return err
	}
	if err := writeFiles(target, e, text, previous); err != nil {
		return err
	}
	if previous.Kind != e.Kind {
		_ = os.Remove(filepath.Join(target, documentName(previous.Kind)))
	}
	return nil
}

// stagedPrefix starts the name of a document written but not in place yet.
// The rest is the SHA-256 of the entry.json it goes with.
const stagedPrefix = ".document-"

func stagedName(meta []byte) string {
	sum := sha256.Sum256(meta)
	return stagedPrefix + hex.EncodeToString(sum[:])
}

// writeFiles writes e's document and entry.json in folder, as one change:
// the document is staged next to them first, entry.json replaced, and then
// the document put in place. Replacing entry.json is what decides: if the
// engine stops around it, finishWrite completes the change or drops it when
// the store opens. previous is the entry the folder has, nil for a new one.
func writeFiles(folder string, e koewire.KnowledgeEntry, text string, previous *koewire.KnowledgeEntry) error {
	meta, err := entryJSON(e)
	if err != nil {
		return err
	}
	staged := filepath.Join(folder, stagedName(meta))
	if err := platform.WriteFileAtomic(staged, []byte(document(e, text))); err != nil {
		return err
	}
	metaPath := filepath.Join(folder, metadataFile)
	if err := platform.WriteFileAtomic(metaPath, meta); err != nil {
		_ = os.Remove(staged)
		return err
	}
	if err := platform.ReplaceFile(staged, filepath.Join(folder, documentName(e.Kind))); err != nil {
		if previous != nil {
			// Without the old entry.json back, the staged document stays for
			// finishWrite: never the new metadata with the old text.
			if old, jerr := entryJSON(*previous); jerr == nil && platform.WriteFileAtomic(metaPath, old) == nil {
				_ = os.Remove(staged)
			}
		}
		return err
	}
	platform.SyncDir(folder)
	return nil
}

// finishWrite completes in folder, of an entry of kind k, what an engine
// that stopped halfway through writeEntry left: a staged document whose
// entry.json was replaced goes in its place, one whose entry.json was not is
// dropped (with the folder, when it was a new entry's), and the document of
// an entry moved to another kind gets its new name.
func finishWrite(folder string, k koewire.KnowledgeKind) error {
	files, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	meta, err := os.ReadFile(filepath.Join(folder, metadataFile))
	isNew := errors.Is(err, fs.ErrNotExist)
	if err != nil && !isNew {
		return err
	}
	doc := filepath.Join(folder, documentName(k))
	other := filepath.Join(folder, documentName(otherKind(k)))
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), stagedPrefix) || !f.Type().IsRegular() {
			continue
		}
		staged := filepath.Join(folder, f.Name())
		if isNew || f.Name() != stagedName(meta) {
			if err := os.Remove(staged); err != nil {
				return err
			}
			if isNew {
				_ = os.Remove(folder) // only when nothing else is in it
			}
			continue
		}
		if err := platform.ReplaceFile(staged, doc); err != nil {
			return err
		}
		_ = os.Remove(other)
	}
	if isNew {
		return nil
	}
	if _, err := os.Lstat(doc); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(other, doc); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func otherKind(k koewire.KnowledgeKind) koewire.KnowledgeKind {
	if k == koewire.KnowledgeKindProcedure {
		return koewire.KnowledgeKindNote
	}
	return koewire.KnowledgeKindProcedure
}

// entryJSON is e's entry.json.
func entryJSON(e koewire.KnowledgeEntry) ([]byte, error) {
	meta, err := json.MarshalIndent(toDisk(e), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(meta, '\n'), nil
}

// manifest is .claude-plugin/plugin.json: the plugin name namespaces the
// skills (/global:<slug>, /project:<slug>).
type manifest struct {
	Description string `json:"description"`
	Name        string `json:"name"`
	Version     string `json:"version"`
}

// ensureManifest writes the scope's plugin.json when it is missing.
func (s *Store) ensureManifest(sc Scope) error {
	path := filepath.Join(s.folder(sc), manifestPath)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	m := manifest{Name: string(sc.Kind), Version: "1.0.0",
		Description: "KoeCode knowledge base (" + string(sc.Kind) + ")"}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteFileAtomic(path, append(data, '\n'))
}

// trash moves the entry's folder to the engine's trash, at
// <dir>/.trash/<global|projects/<id>>/<skills|notes>/<slug>-<stamp>, so it
// can be recovered by hand. A folder that is already gone is fine.
func (s *Store) trash(sc Scope, e koewire.KnowledgeEntry) error {
	source := s.entryFolder(sc, e)
	if _, err := os.Lstat(source); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	rel, err := filepath.Rel(s.cfg.Dir, source)
	if err != nil {
		return err
	}
	base := filepath.Join(s.cfg.Dir, trashFolder, rel) + "-" + s.cfg.Now().UTC().Format("20060102T150405.000Z")
	target, err := platform.FreePath(func(n int) string {
		if n == 0 {
			return base
		}
		return fmt.Sprintf("%s-%d", base, n+1)
	})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	return os.Rename(source, target)
}

// occupied reports whether slug has a folder in the scope, of either kind
// and in the index or not, other than own's: one whose entry.json cannot be
// read still holds the user's text.
func (s *Store) occupied(sc Scope, slug string, own *koewire.KnowledgeEntry) (bool, error) {
	for _, k := range kinds {
		fi, err := os.Lstat(filepath.Join(s.folder(sc), kindFolder(k), slug))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		if own != nil {
			// The same folder under a name that differs only in case.
			if o, err := os.Lstat(s.entryFolder(sc, *own)); err == nil && os.SameFile(fi, o) {
				continue
			}
		}
		return true, nil
	}
	return false, nil
}
