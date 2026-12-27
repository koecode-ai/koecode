// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/wire/koewire"
)

// writeEnv is a temporary HOME with a project: a git repository root, a
// session folder inside it (same ~/.claude.json entry) and one outside.
type writeEnv struct {
	home, data       string
	root, app, other string
	files            Files
}

func newWriteEnv(t *testing.T) *writeEnv {
	t.Helper()
	base := t.TempDir()
	e := &writeEnv{home: mkdir(t, filepath.Join(base, "home")), data: mkdir(t, filepath.Join(base, "data"))}
	e.root = mkdir(t, filepath.Join(base, "work", "repo"))
	mkdir(t, filepath.Join(e.root, ".git"))
	e.app = mkdir(t, filepath.Join(e.root, "App"))
	e.other = mkdir(t, filepath.Join(base, "work", "other"))
	e.files = Files{Home: e.home}
	return e
}

func (e *writeEnv) folders() []string { return []string{e.root, e.app, e.other} }

func (e *writeEnv) writer() *Writer {
	return &Writer{Files: e.files, BackupDir: BackupDir(filepath.Join(e.data, DirName))}
}

// keys are the ~/.claude.json entries of the folders, as the snapshot finds
// them (the root's twice: the app folder shares it).
func (e *writeEnv) keys(t *testing.T) []string {
	t.Helper()
	var keys []string
	for _, f := range e.files.Snapshot(e.folders()).Folders {
		keys = append(keys, f.Key)
	}
	if keys[0] != keys[1] || keys[0] == keys[2] {
		t.Fatalf("keys %v: the root and App should share an entry, other not", keys)
	}
	return keys
}

func quoted(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// claudeConfig is a ~/.claude.json as the CLI writes it, with what a
// re-encode would change (spacing, numbers, escapes, key order); @ROOT@ and
// @OTHER@ are the tails of the two entries, where the writes land.
const claudeConfig = `{
  "numStartups": 42,
  "tipsHistory": {"new-user-warmup" : 7},
  "mcpServers": {
    "tracker": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "tracker"],
      "env": {"TOKEN": "s3cr3t"}
    }
  },
  "projects": {
    @ROOTKEY@: {
      "allowedTools": [],
      "lastCost": 0.12345678901234567890,
      "lastDuration": 1e3,
      "history": [{"display": "fix {braces} \"q\" ü <&>", "pastedContents": {}}]@ROOT@
    },
    @OTHERKEY@: {
      "hasTrustDialogAccepted": true@OTHER@
    }
  },
  "zLast": null
}
`

func (e *writeEnv) config(t *testing.T, root, other string) string {
	t.Helper()
	keys := e.keys(t)
	return strings.NewReplacer("@ROOTKEY@", quoted(keys[0]), "@OTHERKEY@", quoted(keys[2]), "@ROOT@", root, "@OTHER@", other).Replace(claudeConfig)
}

const rootDisabled = `,
      "disabledMcpServers": [
        "notes"
      ]`

// Turning a server off puts it in disabledMcpServers of each
// entry of the project's folders, once per entry, and leaves every other
// byte of ~/.claude.json as it was.
func TestDisableWritesEachEntryOnce(t *testing.T) {
	e := newWriteEnv(t)
	original := e.config(t, rootDisabled, "")
	writeFile(t, e.files.ClaudeConfig(), original)
	if err := os.Chmod(e.files.ClaudeConfig(), 0o644); err != nil {
		t.Fatal(err)
	}
	w := e.writer()

	if err := w.SetDisabled("tracker", true, e.keys(t)); err != nil {
		t.Fatal(err)
	}
	want := e.config(t, `,
      "disabledMcpServers": [
        "notes",
        "tracker"
      ]`, `,
      "disabledMcpServers": [
        "tracker"
      ]`)
	if got := read(t, e.files.ClaudeConfig()); got != want {
		t.Fatalf("~/.claude.json after disabling:\n%s\nwant\n%s", got, want)
	}
	// Windows has no mode to keep: the file there takes its folder's
	// DACL, as the one it replaces did.
	if fi, _ := os.Stat(e.files.ClaudeConfig()); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o644 {
		t.Errorf("permissions %v, want 0644 kept", fi.Mode().Perm())
	}
	snap := e.files.Snapshot(e.folders())
	for _, f := range snap.Folders {
		n := 0
		for _, d := range f.Disabled {
			if d == "tracker" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s: tracker %d times in disabledMcpServers %v", f.Folder, n, f.Disabled)
		}
	}
	for _, s := range snap.State().Servers {
		if s.Name == "tracker" && (s.Enabled || !s.Disabled) {
			t.Errorf("tracker after disabling: %+v", s)
		}
	}

	// Again: nothing to change, nothing written.
	if err := w.SetDisabled("tracker", true, e.keys(t)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, e.files.ClaudeConfig()); got != want {
		t.Fatalf("a second disable rewrote the file:\n%s", got)
	}

	// Back on: the root's list as it was, the other entry's empty.
	if err := w.SetDisabled("tracker", false, e.keys(t)); err != nil {
		t.Fatal(err)
	}
	want = e.config(t, rootDisabled, `,
      "disabledMcpServers": []`)
	if got := read(t, e.files.ClaudeConfig()); got != want {
		t.Fatalf("~/.claude.json after enabling:\n%s\nwant\n%s", got, want)
	}
}

// Approving a pending project server writes it into
// enabledMcpjsonServers of each folder's settings.local.json, keeping the
// unknown keys and every other byte; ~/.claude.json is not touched.
func TestApproveProjectServer(t *testing.T) {
	e := newWriteEnv(t)
	writeFile(t, e.files.ClaudeConfig(), e.config(t, "", ""))
	before := read(t, e.files.ClaudeConfig())
	writeJSON(t, filepath.Join(e.root, ".mcp.json"), map[string]any{"mcpServers": map[string]any{"db": stdio("db-server")}})
	writeJSON(t, filepath.Join(e.other, ".mcp.json"), map[string]any{"mcpServers": map[string]any{"db": stdio("db-server")}})
	rootSettings := `{
  "permissions": {
    "allow": [
      "Bash(ls)"
    ]
  },
  "custom": {"x": 1.50}
}
`
	writeFile(t, LocalSettings(e.root), rootSettings)
	writeFile(t, LocalSettings(e.other), `{"disabledMcpjsonServers":["db","zz"],"keep":true}`)

	snap := e.files.Snapshot(e.folders())
	if a := snap.Folders[0].Approval("db"); a != koewire.McpApprovalPending {
		t.Fatalf("db before: %s, want pending", a)
	}
	if err := e.writer().ApproveProjectServer("db", e.folders()); err != nil {
		t.Fatal(err)
	}

	wantRoot := strings.TrimSuffix(rootSettings, "\n}\n") + `,
  "enabledMcpjsonServers": [
    "db"
  ]
}
`
	if got := read(t, LocalSettings(e.root)); got != wantRoot {
		t.Errorf("root settings.local.json:\n%s\nwant\n%s", got, wantRoot)
	}
	wantApp := "{\n  \"enabledMcpjsonServers\": [\n    \"db\"\n  ]\n}\n"
	if got := read(t, LocalSettings(e.app)); got != wantApp {
		t.Errorf("App settings.local.json (new):\n%s\nwant\n%s", got, wantApp)
	}
	wantOther := `{"disabledMcpjsonServers":["zz"],"keep":true,"enabledMcpjsonServers":["db"]}`
	if got := read(t, LocalSettings(e.other)); got != wantOther {
		t.Errorf("other settings.local.json:\n%s\nwant\n%s", got, wantOther)
	}
	for _, f := range e.files.Snapshot(e.folders()).Folders {
		if a := f.Approval("db"); a != koewire.McpApprovalApproved {
			t.Errorf("%s: db %s, want approved", f.Folder, a)
		}
	}
	if got := read(t, e.files.ClaudeConfig()); got != before {
		t.Error("approving changed ~/.claude.json")
	}

	// Already approved everywhere: no write.
	if err := e.writer().ApproveProjectServer("db", e.folders()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, LocalSettings(e.root)); got != wantRoot {
		t.Errorf("a second approval rewrote the root's file:\n%s", got)
	}
}

// Denying a tool puts mcp__<server>__<tool> in permissions.deny
// of each folder's settings.local.json; allowing it takes it out, and the
// file is back to its bytes.
func TestDenyAndAllowTool(t *testing.T) {
	e := newWriteEnv(t)
	writeFile(t, e.files.ClaudeConfig(), e.config(t, "", ""))
	before := read(t, e.files.ClaudeConfig())
	rootSettings := `{
  "permissions": {
    "allow": ["Bash(ls)"],
    "deny": [
      "Bash(rm)"
    ],
    "defaultMode": "acceptEdits"
  },
  "unknown": [1, {"a": "}"}]
}
`
	writeFile(t, LocalSettings(e.root), rootSettings)
	rule := RuleTool("tracker", "delete device")
	if rule != "mcp__tracker__delete_device" {
		t.Fatalf("rule %q", rule)
	}
	w := e.writer()
	if err := w.SetDenied(rule, true, e.folders()); err != nil {
		t.Fatal(err)
	}
	wantRoot := strings.Replace(rootSettings, `"Bash(rm)"
    ]`, `"Bash(rm)",
      "mcp__tracker__delete_device"
    ]`, 1)
	if got := read(t, LocalSettings(e.root)); got != wantRoot {
		t.Errorf("root settings.local.json:\n%s\nwant\n%s", got, wantRoot)
	}
	snap := e.files.Snapshot(e.folders())
	for _, f := range snap.Folders {
		if !f.LocalDeny[rule] {
			t.Errorf("%s: %s not denied", f.Folder, rule)
		}
	}
	for _, s := range snap.State().Servers {
		if s.Name == "tracker" && (len(s.DeniedTools) != 1 || s.DeniedTools[0] != "delete_device") {
			t.Errorf("tracker denied tools %v", s.DeniedTools)
		}
	}

	if err := w.SetDenied(rule, false, e.folders()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, LocalSettings(e.root)); got != rootSettings {
		t.Errorf("root settings.local.json after allowing:\n%s\nwant\n%s", got, rootSettings)
	}
	for _, f := range e.files.Snapshot(e.folders()).Folders {
		if f.Denied(rule) {
			t.Errorf("%s: %s still denied", f.Folder, rule)
		}
	}
	if got := read(t, e.files.ClaudeConfig()); got != before {
		t.Error("deny rules changed ~/.claude.json")
	}
}

func backups(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// Before the Writer's first write of ~/.claude.json there is a
// copy of it in <data>/mcpconfig/backups, the last ten kept; one per
// Writer (the engine's run), not per write.
func TestBackupBeforeFirstWrite(t *testing.T) {
	e := newWriteEnv(t)
	original := e.config(t, "", "")
	writeFile(t, e.files.ClaudeConfig(), original)
	dir := BackupDir(filepath.Join(e.data, DirName))
	if dir != filepath.Join(e.data, "mcpconfig", "backups") {
		t.Fatalf("backup dir %s", dir)
	}
	mkdir(t, dir)
	for i := 0; i < 12; i++ {
		writeFile(t, filepath.Join(dir, fmt.Sprintf("claude.json.20200101T000000.0000000%02dZ", i)), "old")
	}
	writeFile(t, filepath.Join(dir, "unrelated"), "x")

	w := e.writer()
	if err := w.SetDisabled("tracker", true, e.keys(t)); err != nil {
		t.Fatal(err)
	}
	names := backups(t, dir)
	var copies []string
	for _, n := range names {
		if strings.HasPrefix(n, backupPrefix) {
			copies = append(copies, n)
		}
	}
	if len(copies) != keptBackups {
		t.Fatalf("%d copies kept, want %d: %v", len(copies), keptBackups, names)
	}
	if copies[0] != "claude.json.20200101T000000.000000003Z" {
		t.Errorf("oldest kept %s: the three oldest should be gone", copies[0])
	}
	newest := filepath.Join(dir, copies[len(copies)-1])
	if got := read(t, newest); got != original {
		t.Errorf("the copy is not the file before the write:\n%s", got)
	}
	private.Check(t, newest)
	if !slices.Contains(names, "unrelated") {
		t.Error("pruning removed a file that is not a copy")
	}

	// More writes of the same run: no more copies.
	if err := w.SetDisabled("notes", true, e.keys(t)); err != nil {
		t.Fatal(err)
	}
	if err := w.BackUp(); err != nil {
		t.Fatal(err)
	}
	if got := backups(t, dir); !equalStrings(got, names) {
		t.Errorf("second write made a copy: %v", got)
	}

	// A new run (a new Writer) copies again.
	if err := e.writer().SetDisabled("tracker", false, e.keys(t)); err != nil {
		t.Fatal(err)
	}
	got := backups(t, dir)
	if len(got) != len(names) || !slices.Contains(got, "unrelated") || slices.Contains(got, copies[0]) || !slices.Contains(got, copies[len(copies)-1]) {
		t.Errorf("new run: want one more copy, the oldest pruned; got %v", got)
	}
}

// The copies of the other files the Writer writes (an agent's settings, its
// trust in a folder) are kept apart from ~/.claude.json's and from each
// other's, also for files of the same name (two agents' config.json, a
// .claude.json under CLAUDE_CONFIG_DIR): each copy's name says its file,
// and each file keeps its own last ten.
func TestBackupsOfEachFile(t *testing.T) {
	e := newWriteEnv(t)
	writeFile(t, e.files.ClaudeConfig(), e.config(t, "", ""))
	a := filepath.Join(e.home, ".copilot", "config.json")
	b := filepath.Join(e.home, ".other", "config.json")
	c := filepath.Join(e.home, "claude-dir", ".claude.json")
	for _, f := range []string{a, b, c} {
		writeFile(t, f, fmt.Sprintf("{\"file\": %q}\n", f))
	}
	dir := BackupDir(filepath.Join(e.data, DirName))
	mkdir(t, dir)
	w := e.writer()
	prefixes := map[string]string{e.files.ClaudeConfig(): backupPrefix}
	for _, f := range []string{a, b, c} {
		prefixes[f] = w.backupPrefixOf(f)
	}
	for f, p := range prefixes {
		for g, q := range prefixes {
			if f != g && strings.HasPrefix(p, q) {
				t.Fatalf("the copies of %s (%s) would be taken for %s's (%s)", f, p, g, q)
			}
		}
	}
	for i := 0; i < 12; i++ {
		writeFile(t, filepath.Join(dir, fmt.Sprintf("%s20200101T000000.0000000%02dZ", prefixes[a], i)), "old")
		writeFile(t, filepath.Join(dir, fmt.Sprintf("%s20200101T000000.0000000%02dZ", backupPrefix, i)), "old")
	}

	if err := w.AddToList(a, []string{"trustedFolders"}, e.root, false); err != nil {
		t.Fatal(err)
	}
	if err := w.SetValue(b, []string{"trusted"}, true); err != nil {
		t.Fatal(err)
	}
	if err := w.SetValue(c, []string{"projects", e.root, "hasTrustDialogAccepted"}, true); err != nil {
		t.Fatal(err)
	}
	copies := func(prefix string) []string {
		var out []string
		for _, n := range backups(t, dir) {
			if strings.HasPrefix(n, prefix) {
				out = append(out, n)
			}
		}
		return out
	}
	if got := copies(prefixes[a]); len(got) != keptBackups || got[0] != prefixes[a]+"20200101T000000.000000003Z" {
		t.Errorf("copies of %s: %v, want its last %d", a, got, keptBackups)
	}
	if got := copies(backupPrefix); len(got) != 12 {
		t.Errorf("writing other files pruned ~/.claude.json's copies: %v", got)
	}
	for _, f := range []string{a, b, c} {
		got := copies(prefixes[f])
		newest := got[len(got)-1]
		if text := read(t, filepath.Join(dir, newest)); !strings.Contains(text, filepath.Base(filepath.Dir(f))) {
			t.Errorf("%s: its copy %s holds another file:\n%s", f, newest, text)
		}
		if f != a && len(got) != 1 {
			t.Errorf("%s: copies %v, want one", f, got)
		}
		escaped, _, _ := strings.Cut(newest, "@")
		if path, err := url.QueryUnescape(escaped); err != nil || path != f {
			t.Errorf("the copy %s does not say its file %s: %q, %v", newest, f, path, err)
		}
	}
}

// TestSetValueAndAddToList: the writes of the folder trust's grants (an
// agent's own JSON file): a value at a key and an entry of a list, each
// once, the rest of the file kept; a file that exists is copied as it was
// before the first write, and a missing one is created without a copy.
func TestSetValueAndAddToList(t *testing.T) {
	e := newWriteEnv(t)
	dir := BackupDir(filepath.Join(e.data, DirName))
	w := e.writer()
	config := filepath.Join(e.home, "claude-dir", ".claude.json")
	before := `{"numStartups": 7, "projects": {"/other": {"hasTrustDialogAccepted": false}}}`
	writeFile(t, config, before)
	key := []string{"projects", e.root, "hasTrustDialogAccepted"}
	for range 2 {
		if err := w.SetValue(config, key, true); err != nil {
			t.Fatal(err)
		}
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(read(t, config)), &doc); err != nil {
		t.Fatal(err)
	}
	projects := doc["projects"].(map[string]any)
	if projects[e.root].(map[string]any)["hasTrustDialogAccepted"] != true ||
		projects["/other"].(map[string]any)["hasTrustDialogAccepted"] != false || doc["numStartups"] != float64(7) {
		t.Fatalf("file %v", doc)
	}
	copies := backups(t, dir)
	if len(copies) != 1 || read(t, filepath.Join(dir, copies[0])) != before {
		t.Fatalf("copies %v", copies)
	}

	list := filepath.Join(e.home, ".copilot", "config.json")
	if err := w.AddToList(list, []string{"trustedFolders"}, e.root, false); err != nil {
		t.Fatal(err)
	}
	if got := backups(t, dir); len(got) != 1 {
		t.Fatalf("a missing file was copied: %v", got)
	}
	writeFile(t, list, `{"trustedFolders": ["/elsewhere"], "theme": "dark"}`)
	for range 2 {
		if err := w.AddToList(list, []string{"trustedFolders"}, e.root, false); err != nil {
			t.Fatal(err)
		}
	}
	doc = nil
	if err := json.Unmarshal([]byte(read(t, list)), &doc); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(doc["trustedFolders"]); got != fmt.Sprint([]any{"/elsewhere", e.root}) || doc["theme"] != "dark" {
		t.Fatalf("file %v", doc)
	}
	if got := backups(t, dir); len(got) != 2 {
		t.Fatalf("copies %v, want one of each file", got)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// After writing, the file is re-read; when another process
// rewrote it the write is tried once more, and a second loss is an error.
func TestVerifyAndRetry(t *testing.T) {
	t.Run("lost once", func(t *testing.T) {
		e := newWriteEnv(t)
		original := e.config(t, "", "")
		writeFile(t, e.files.ClaudeConfig(), original)
		w := e.writer()
		writes := 0
		w.afterWrite = func(path string) {
			writes++
			if writes == 1 {
				writeFile(t, path, original) // a CLI writes its own copy
			}
		}
		if err := w.SetDisabled("tracker", true, e.keys(t)[:1]); err != nil {
			t.Fatal(err)
		}
		if writes != 2 {
			t.Errorf("%d writes, want 2", writes)
		}
		want := e.config(t, ",\n      \"disabledMcpServers\": [\n        \"tracker\"\n      ]", "")
		if got := read(t, e.files.ClaudeConfig()); got != want {
			t.Errorf("after the retry:\n%s\nwant\n%s", got, want)
		}
	})
	t.Run("lost twice", func(t *testing.T) {
		e := newWriteEnv(t)
		original := e.config(t, "", "")
		writeFile(t, e.files.ClaudeConfig(), original)
		w := e.writer()
		writes := 0
		w.afterWrite = func(path string) {
			writes++
			writeFile(t, path, original)
		}
		err := w.SetDisabled("tracker", true, e.keys(t)[:1])
		if err == nil || rpc.Code(err) != koewire.RPCErrorCodeUnavailable {
			t.Fatalf("err %v, want unavailable", err)
		}
		if writes != 2 {
			t.Errorf("%d writes, want 2 (one retry)", writes)
		}
	})
}

// Edge case: a write that needs ~/.claude.json fails when it is missing or
// unreadable, without creating or changing it.
func TestWriteMissingOrUnreadableClaudeConfig(t *testing.T) {
	e := newWriteEnv(t)
	w := e.writer()
	err := w.SetDisabled("tracker", true, e.keys(t))
	if err == nil || rpc.Code(err) != koewire.RPCErrorCodeUnavailable {
		t.Fatalf("missing: err %v, want unavailable", err)
	}
	if _, err := os.Stat(e.files.ClaudeConfig()); !os.IsNotExist(err) {
		t.Errorf("missing: the file was created (%v)", err)
	}

	garbage := "{\"numStartups\": 4,\n  \"projects\": {"
	writeFile(t, e.files.ClaudeConfig(), garbage)
	err = w.SetDisabled("tracker", true, e.keys(t))
	if err == nil || rpc.Code(err) != koewire.RPCErrorCodeUnavailable {
		t.Fatalf("unreadable: err %v, want unavailable", err)
	}
	if got := read(t, e.files.ClaudeConfig()); got != garbage {
		t.Errorf("unreadable: the file changed:\n%s", got)
	}
	if names := backups(t, BackupDir(filepath.Join(e.data, DirName))); len(names) != 0 {
		t.Errorf("copies made without a write: %v", names)
	}

	// An unreadable settings.local.json is an error too, and left alone.
	writeFile(t, LocalSettings(e.root), "{oops")
	if err := w.SetDenied("mcp__a__b", true, e.folders()[:1]); err == nil {
		t.Error("unreadable settings.local.json: no error")
	}
	if got := read(t, LocalSettings(e.root)); got != "{oops" {
		t.Errorf("settings.local.json changed: %s", got)
	}
}

// A ~/.claude.json that is a symlink (a dotfiles manager) stays one: the
// file it points to is the one written.
func TestWriteFollowsSymlink(t *testing.T) {
	e := newWriteEnv(t)
	target := filepath.Join(mkdir(t, filepath.Join(e.data, "dotfiles")), "claude.json")
	writeFile(t, target, e.config(t, "", ""))
	if err := os.Symlink(target, e.files.ClaudeConfig()); err != nil {
		t.Fatal(err)
	}
	if err := e.writer().SetDisabled("tracker", true, e.keys(t)[:1]); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(e.files.ClaudeConfig()); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("~/.claude.json is no longer a symlink (%v)", err)
	}
	if !bytes.Contains([]byte(read(t, target)), []byte(`"tracker"
      ]`)) {
		t.Errorf("target not written:\n%s", read(t, target))
	}
	if matches, _ := filepath.Glob(filepath.Join(filepath.Dir(target), ".*.tmp*")); len(matches) != 0 {
		t.Errorf("temporary files left: %v", matches)
	}
}

func TestCopilotTrustHeader(t *testing.T) {
	e := newWriteEnv(t)
	w := e.writer()
	path := filepath.Join(e.home, ".copilot", "config.json")
	const header = "// User settings belong in settings.json.\r\n// This file is managed automatically.\r\n"
	writeFile(t, path, header+`{"trustedFolders":["/previous"],"url":"https://example.org"}`)
	if err := w.AddToList(path, []string{"trustedFolders"}, e.root, false); err == nil {
		t.Fatal("filename enabled comments")
	}
	for range 2 {
		if err := w.AddToList(path, []string{"trustedFolders"}, e.root, true); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		TrustedFolders []string
		URL            string
	}
	if !bytes.HasPrefix(data, []byte(header)) || json.Unmarshal(data[len(header):], &doc) != nil || doc.URL != "https://example.org" || !slices.Equal(doc.TrustedFolders, []string{"/previous", e.root}) {
		t.Fatalf("unexpected config %s", data)
	}
}
