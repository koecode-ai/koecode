// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strings"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Placeholders in a recording.
const (
	// Session is the conversation the engine started (--session-id).
	Session = "{{session}}"
	// Dir is the project folder; Projects the CLI's folder of its
	// transcripts (claudecode.ProjectFolder of Home and Dir); Home the
	// CLI's home; Root the recorder's temporary folder.
	Dir      = "{{dir}}"
	Projects = "{{projects}}"
	Home     = "{{home}}"
	Root     = "{{root}}"
	// Time is a timestamp (RFC 3339).
	Time = recfile.Time
	// HookURL is the URL of the session's HTTP hooks.
	HookURL = "{{hook_url}}"
	// Tmp is the CLI's folder of temporary files for the project (a
	// background task's output).
	Tmp = "{{tmp}}"
	// Socket is the CLI's messaging socket (`claude -p`'s init line), a
	// file of /tmp named by the user's uid and the CLI's pid.
	Socket = "{{socket}}"
	// Slug is the name of three random words the CLI gives a
	// conversation.
	Slug = "{{slug}}"
)

// UUID is the placeholder of the n-th other id (from 1) a recording
// holds: a UUID, or an id of hex digits the CLI makes (its subagents').
func UUID(n int) string { return recfile.UUID(n) }

// rules are what Claude Code's recordings normalize besides the folders,
// the ids and the timestamps:
//   - every number under a key ending in _ms or Ms (the CLI's times and
//     durations), its process ids and its token estimates (an estimate
//     counts the run's paths and ids too) are 0;
//   - a background task's runId is numbered as an id;
//   - the conversation's name of random words is Slug;
//   - the messaging socket of `claude -p` is Socket, and a duration inside
//     a text (a subagent's <task-notification>) is 0.
var rules = recfile.Rules{
	Volatile: func(key string) bool {
		return strings.HasSuffix(key, "_ms") || strings.HasSuffix(key, "Ms") || slices.Contains([]string{"pid", "preTokens", "postTokens"}, key)
	},
	IDKeys: []string{"runId"},
	Keys:   map[string]string{"slug": Slug},
	Texts: []recfile.Rewrite{
		// The CLI's socket: in /tmp on macOS, in the user's runtime folder
		// ($XDG_RUNTIME_DIR, /run/user/<uid>) on Linux.
		{RE: regexp.MustCompile(`(?:/tmp/cc-socks-\d+|/run/user/\d+/cc-socks)/\d+\.sock`), With: Socket},
		{RE: regexp.MustCompile(`<duration_ms>\d+</duration_ms>`), With: "<duration_ms>0</duration_ms>"},
	},
}

// Normalizer turns what a recording holds into its placeholders, keeping
// the numbering of UUID across the lines of one recording.
type Normalizer struct {
	*recfile.Normalizer
}

// NewNormalizer normalizes the recording of the engine's conversation
// session, with folders the placeholder → value pairs (a path may be given
// several times, as it was created and as it resolves; HookURL takes the
// hooks' URL).
func NewNormalizer(session string, folders map[string][]string) *Normalizer {
	return &Normalizer{recfile.NewNormalizer(map[string]string{session: Session}, folders, rules)}
}

// AgentID adds an id of the CLI's that is no UUID (a subagent's), numbered
// as one where it appears.
func (n *Normalizer) AgentID(id string) { n.ID(id) }

// Line is l with its placeholders.
func (n *Normalizer) Line(l Line) (Line, error) {
	var err error
	norm := func(raw json.RawMessage) json.RawMessage {
		if len(raw) == 0 || err != nil {
			return raw
		}
		var out json.RawMessage
		out, err = n.JSON(raw)
		return out
	}
	l.Text, l.Keys, l.File, l.Report = n.Text(l.Text), n.Text(l.Keys), n.Text(l.File), n.Text(l.Report)
	l.Body, l.Answer, l.Data, l.Stdout = norm(l.Body), norm(l.Answer), norm(l.Data), norm(l.Stdout)
	rows := make([]string, len(l.Rows))
	for i, row := range l.Rows {
		rows[i] = n.Text(row)
	}
	if l.Rows != nil {
		l.Rows = rows
	}
	return l, err
}

// Number numbers the ids of lines, as recorded, in the order of their
// streams (Streams), so that the numbering does not depend on how the
// streams interleaved in this run: first every stream but the
// transcripts' (the hooks name the transcript files' ids), then each
// transcript file in the order of its name with placeholders. Line then
// gives each id its number.
func (n *Normalizer) Number(lines []Line) error {
	visit := func(ss []Stream) error {
		for _, st := range ss {
			for _, l := range st.Lines {
				if _, err := n.Line(l); err != nil {
					return err
				}
			}
		}
		return nil
	}
	ss := streams(lines, func(string) string { return "" })
	var others, files []Stream
	for _, st := range ss {
		if st.File {
			files = append(files, st)
		} else {
			others = append(others, st)
		}
	}
	if err := visit(others); err != nil {
		return err
	}
	// A file named by an id no hook gave is numbered in the order of
	// its name as recorded: rare, and the only order there is.
	sort.Slice(files, func(i, j int) bool { return files[i].Lines[0].File < files[j].Lines[0].File })
	for i := range files {
		files[i].Name = n.Text(files[i].Lines[0].File)
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return visit(files)
}

// Stream is a recording's lines of one source, in the order they came:
// what the engine typed with the hooks (each hook is the CLI's answer to
// what came before, so their order holds), the status lines, the reports,
// the screens, the lines of `claude -p`, and each transcript file's
// (File; Name is the file).
type Stream struct {
	Name  string
	File  bool
	Lines []Line
}

// streamOf is the name of the stream of a line of kind, but a
// transcript's.
var streamOf = map[string]string{
	KindInput: "input", KindHook: "input", KindStatus: KindStatus, KindReport: KindReport,
	KindScreen: KindScreen, KindStdout: KindStdout, KindExit: KindExit,
}

// streamOrder is the order of the streams but the transcripts', which
// follow, by file name.
var streamOrder = []string{"input", KindStatus, KindReport, KindScreen, KindStdout, KindExit}

// Streams are the lines of a recording by stream. Within a stream the
// order is the CLI's; between streams it changes by milliseconds from run
// to run, so two recordings of a scenario compare stream by stream.
func Streams(lines []Line) []Stream {
	ss := streams(lines, func(file string) string { return file })
	// The transcripts' streams come last.
	if i := slices.IndexFunc(ss, func(st Stream) bool { return st.File }); i >= 0 {
		files := ss[i:]
		sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	}
	return ss
}

// streams groups lines by stream, in streamOrder and then the transcript
// files in the order they first came, each named by name.
func streams(lines []Line, name func(file string) string) []Stream {
	index := map[string]int{}
	var out []Stream
	for _, s := range streamOrder {
		index[s] = len(out)
		out = append(out, Stream{Name: s})
	}
	for _, l := range lines {
		key, ok := streamOf[l.Kind]
		if l.Kind == KindTranscript {
			key, ok = "transcript "+l.File, true
			if _, seen := index[key]; !seen {
				index[key] = len(out)
				out = append(out, Stream{Name: name(l.File), File: true})
			}
		}
		if ok {
			out[index[key]].Lines = append(out[index[key]].Lines, l)
		}
	}
	return slices.DeleteFunc(out, func(st Stream) bool { return len(st.Lines) == 0 })
}

// Values are what fakeclaude puts in a recording's placeholders.
type Values struct {
	Session, Dir, Projects, Home, Root, HookURL, Tmp, Socket, Slug string
	// Now is the time for Time.
	Now func() string
	// ID is the id for UUID(n): a new one for each n, the same one for
	// the same n.
	ID func(n int) string
}

// Expand is b, a recording's JSON (a line or a value), with v in its
// placeholders, each written as the content of a JSON string.
func (v Values) Expand(b []byte) []byte {
	s := recfile.Placeholders(Session, v.Session, Projects, v.Projects, Dir, v.Dir, Home, v.Home, Root, v.Root, HookURL, v.HookURL, Tmp, v.Tmp, Socket, v.Socket, Slug, v.Slug).Replace(string(b))
	return []byte(recfile.Expand(s, v.Now, v.ID))
}

// Transcript lines: the types the engine reads (user, assistant, system,
// attachment, continued-in), without what only repeats the CLI's own
// instructions to the model: the listings it attaches (its system prompt,
// skills, agents, deferred tools), its git attribution, and the text it
// renders of each attachment for the model.
var (
	transcriptTypes     = []string{"user", "assistant", "system", "attachment", "continued-in"}
	listingAttachments  = []string{"prompt_snapshot", "skill_listing", "agent_listing_delta", "deferred_tools_delta", "remote_session_change"}
	renderedAttachments = "rendered"
)

// TranscriptLine is the part of a transcript line a recording keeps, and
// whether it keeps the line at all (transcriptTypes).
func TranscriptLine(raw []byte) (json.RawMessage, bool) {
	var l map[string]json.RawMessage
	if json.Unmarshal(raw, &l) != nil {
		return nil, false
	}
	var typ string
	_ = json.Unmarshal(l["type"], &typ)
	if !slices.Contains(transcriptTypes, typ) {
		return nil, false
	}
	if typ != "attachment" {
		return raw, true
	}
	var a struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(l["attachment"], &a)
	if slices.Contains(listingAttachments, a.Type) {
		return nil, false
	}
	if _, ok := l[renderedAttachments]; !ok {
		return raw, true
	}
	// Without the rendered text, the line's other keys in their order.
	dec := json.NewDecoder(bytes.NewReader(raw))
	var out bytes.Buffer
	out.WriteByte('{')
	_, _ = dec.Token()
	first := true
	for dec.More() {
		kt, _ := dec.Token()
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return nil, false
		}
		if kt == renderedAttachments {
			continue
		}
		if !first {
			out.WriteByte(',')
		}
		first = false
		recfile.WriteString(&out, kt.(string))
		out.WriteByte(':')
		out.Write(v)
	}
	out.WriteByte('}')
	return out.Bytes(), true
}
