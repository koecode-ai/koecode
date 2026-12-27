// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/platform"
)

// Where Claude Code keeps a folder's conversations: ~/.claude/projects/
// <encoded cwd>/<session id>.jsonl. The folder's name is encoded exactly like
// the CLI (2.1.317).

// maxEncodedLength: longer encoded names are cut and get a hash suffix.
const maxEncodedLength = 200

// ProjectsRoot is ~/.claude/projects for home.
func ProjectsRoot(home string) string {
	return filepath.Join(home, ".claude", "projects")
}

// ProjectFolder is the folder of the conversations the CLI writes when
// started in dir: the CLI keys it by dir's canonical path.
func ProjectFolder(home, dir string) string {
	return filepath.Join(ProjectsRoot(home), EncodedName(folderkey.Canonical(dir)))
}

// TranscriptPath is where the CLI writes sessionID's transcript when started
// in dir.
func TranscriptPath(home, dir, sessionID string) string {
	return filepath.Join(ProjectFolder(home, dir), strings.ToLower(sessionID)+".jsonl")
}

// ExistingTranscript finds sessionID's transcript in dir's folder or, failing
// that, in any other folder. "" when there is none.
func ExistingTranscript(home, dir, sessionID string) string {
	name := strings.ToLower(sessionID) + ".jsonl"
	expected := filepath.Join(ProjectFolder(home, dir), name)
	if platform.FileExists(expected) {
		return expected
	}
	entries, err := os.ReadDir(ProjectsRoot(home))
	if err != nil {
		return ""
	}
	for _, e := range entries {
		p := filepath.Join(ProjectsRoot(home), e.Name(), name)
		if platform.FileExists(p) {
			return p
		}
	}
	return ""
}

// EncodedName is the CLI's encoding: every UTF-16 unit that is not an ASCII
// letter or digit becomes "-" (an accented letter one, an emoji two), cut at
// 200 plus "-" and the base-36 absolute value of the path's Java-style
// 32-bit string hash.
func EncodedName(path string) string {
	units := utf16.Encode([]rune(path))
	var b strings.Builder
	b.Grow(len(units))
	for _, u := range units {
		if u >= '0' && u <= '9' || u >= 'A' && u <= 'Z' || u >= 'a' && u <= 'z' {
			b.WriteByte(byte(u))
		} else {
			b.WriteByte('-')
		}
	}
	name := b.String()
	if len(name) <= maxEncodedLength {
		return name
	}
	var hash int32
	for _, u := range units {
		hash = hash<<5 - hash + int32(u)
	}
	abs := int64(hash)
	if abs < 0 {
		abs = -abs
	}
	return name[:maxEncodedLength] + "-" + strconv.FormatInt(abs, 36)
}

// LaunchIDs decides between --resume and --session-id given the conversation
// id the engine holds (assigned before the first launch) and whether the CLI
// wrote its transcript. Two guards make the transcript the only thing that
// counts:
//   - with activity it resumes, unless there is no transcript (a --resume
//     with no conversation dies): then it starts fresh with the same id;
//   - without activity it starts with --session-id, unless the transcript
//     exists (the CLI refuses an id already in use): then it resumes.
func LaunchIDs(id string, transcriptExists bool) (resume, newID string) {
	switch {
	case id == "":
		return "", ""
	case transcriptExists:
		return id, ""
	}
	return "", id
}
