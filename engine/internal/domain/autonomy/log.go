// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
)

// autonomy-log.jsonl: what Koe did on its own, one JSON entry per line, only
// ever appended. The Mac app's old log is not imported: it is tied to the
// app's sessions and plans.

// LogKind is what an entry records.
type LogKind string

const (
	// LogWake: Koe was woken; Events are what the digest carried.
	LogWake LogKind = "wake"
	// LogDecision: an escalation was posted, answered, withdrawn or
	// resolved; Decision holds it as it was then.
	LogDecision LogKind = "decision"
	// LogDelegation: one step of a delegate call.
	LogDelegation LogKind = "delegation"
	// LogAction: integrate_plan or start_plan Koe called on its own, under
	// a rule.
	LogAction LogKind = "action"
	// LogPause: «Pause Koe» turned on or off; Detail says which.
	LogPause LogKind = "pause"
	// LogKoeAgent: Koe moved to another agent; KoeAgent holds the change.
	LogKoeAgent LogKind = "koe_agent"
	// LogPlanOwner: a launched plan's owner changed; PlanOwner holds the
	// change.
	LogPlanOwner LogKind = "plan_owner"
	// Earlier engines also wrote «plan_escalation» entries (an event of a
	// plan whose owner session did not get it, sent up to Koe): the feed
	// skips them, as it skips every kind it does not list.
	// LogProjectContext: a project's main session changed its project's
	// context; ProjectContext holds the text before and after.
	LogProjectContext LogKind = "project_context"
)

// LogKoeAgentChange is a change of Koe's agent: the agent and the
// conversation Koe had (left untouched in that agent's storage), and the
// new agent (catalogue ids).
type LogKoeAgentChange struct {
	From             string `json:"from"`
	FromConversation string `json:"from_conversation,omitempty"`
	To               string `json:"to"`
}

// LogOutcome is what became of a delegation, or of an action under a rule.
type LogOutcome string

const (
	OutcomeRefused LogOutcome = "refused"
	OutcomeQueued  LogOutcome = "queued"
	OutcomeSent    LogOutcome = "sent"
	// OutcomeVerified: the session's prompt hook matched it to what the
	// engine typed.
	OutcomeVerified LogOutcome = "verified"
	OutcomeExpired  LogOutcome = "expired"
	// OutcomeImitation: a prompt that claimed to be Koe's but the engine
	// did not type it (read in old entries only).
	OutcomeImitation LogOutcome = "imitation"
	// OutcomeDone: an action under a rule was carried out.
	OutcomeDone LogOutcome = "done"
	// OutcomeDelivered: a message of Koe reached its session (a new turn,
	// or inside its running turn). Read in old entries only: a send of Koe
	// that went is logged OutcomeSent.
	OutcomeDelivered LogOutcome = "delivered"
	// OutcomeWithdrawn: a message of Koe left its session's queue
	// undelivered for another reason than its deadline. Read in old
	// entries only.
	OutcomeWithdrawn LogOutcome = "withdrawn"
)

// The Detail of a LogPause entry.
const (
	PauseDetailPaused  = "paused"
	PauseDetailResumed = "resumed"
)

// LogDelegationStep is one step of a send of Koe, or a plan action Koe
// took on its own. The steps of one send share ID.
type LogDelegationStep struct {
	ID string `json:"id"`
	// Action is the plan tool of an action (an entry of the previous
	// engine has none, and is not read).
	Action      PlanAction `json:"action,omitempty"`
	SessionID   string     `json:"session_id,omitempty"`
	SessionName string     `json:"session_name,omitempty"`
	PlanID      string     `json:"plan_id,omitempty"`
	// Message is the delegated text, or the plan (PlanLabel) of an action.
	Message string `json:"message,omitempty"`
	// Reason is Koe's, as Koe gave it.
	Reason  string     `json:"reason,omitempty"`
	Outcome LogOutcome `json:"outcome"`
	Refusal string     `json:"refusal,omitempty"`
	// ByUser: the user opened the turn Koe sent from.
	ByUser bool `json:"by_user,omitempty"`
	// QuestionID is the session's question an answer_question or a
	// pass_question named (Action tells which); Message is then the
	// answers or Koe's note.
	QuestionID string `json:"question_id,omitempty"`
}

// The actions of Koe's question tools (LogDelegationStep.Action).
const (
	ActionAnswerQuestion PlanAction = "answer_question"
	ActionPassQuestion   PlanAction = "pass_question"
)

// LogEntry is one line of the log.
type LogEntry struct {
	At         time.Time           `json:"at"`
	Kind       LogKind             `json:"kind"`
	Events     []WakeEvent         `json:"events,omitempty"`
	Decision   *Decision           `json:"decision,omitempty"`
	Detail     string              `json:"detail,omitempty"`
	Delegation *LogDelegationStep  `json:"delegation,omitempty"`
	KoeAgent   *LogKoeAgentChange  `json:"koe_agent,omitempty"`
	PlanOwner  *LogPlanOwnerChange `json:"plan_owner,omitempty"`
	// ProjectContext is a LogProjectContext entry's change.
	ProjectContext *LogProjectContextChange `json:"project_context,omitempty"`
}

// PauseEntry is the entry of the pause turned on (paused) or off.
func PauseEntry(at time.Time, paused bool) LogEntry {
	detail := PauseDetailResumed
	if paused {
		detail = PauseDetailPaused
	}
	return LogEntry{At: at, Kind: LogPause, Detail: detail}
}

// The log's file and its limits (AutonomyLog).
const (
	LogFile = "autonomy-log.jsonl"
	// LogRotateBytes: past this size the file is renamed
	// autonomy-log-<unix seconds>.jsonl and a new one started.
	LogRotateBytes = 5 * 1024 * 1024
	// LogKeepRotated: renamed files older than this are deleted.
	LogKeepRotated = 90 * 24 * time.Hour
	// LogMaxTotalBytes bounds the current file and the renamed ones
	// together: past it the oldest renamed files are deleted, however
	// recent (the engine's bound; the app keeps 90 days whatever their
	// size).
	LogMaxTotalBytes = 50 * 1024 * 1024
	rotatedPrefix    = "autonomy-log-"
)

// LogConfig configures OpenLog.
type LogConfig struct {
	// Dir is the folder of the file, <data>/autonomy.
	Dir string
	Now func() time.Time
	// RotateBytes overrides LogRotateBytes (tests).
	RotateBytes int64
	// MaxTotalBytes overrides LogMaxTotalBytes (tests).
	MaxTotalBytes int64
	Log           *slog.Logger
}

// AutonomyLog appends entries to autonomy-log.jsonl and reads them back.
// It is safe for concurrent use.
type AutonomyLog struct {
	cfg LogConfig
	mu  sync.Mutex
}

// OpenLog returns the log in cfg.Dir; the file is created on the first
// Append.
func OpenLog(cfg LogConfig) *AutonomyLog {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.RotateBytes <= 0 {
		cfg.RotateBytes = LogRotateBytes
	}
	if cfg.MaxTotalBytes <= 0 {
		cfg.MaxTotalBytes = LogMaxTotalBytes
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	return &AutonomyLog{cfg: cfg}
}

// Path is the current file.
func (l *AutonomyLog) Path() string { return filepath.Join(l.cfg.Dir, LogFile) }

// Append writes e as one line at the end of the file (At set to now when
// zero), rotating the file first when it reached the size limit.
func (l *AutonomyLog) Append(e LogEntry) error {
	if e.At.IsZero() {
		e.At = l.cfg.Now()
	}
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("autonomy log: %w", err)
	}
	line = append(line, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := platform.EnsureDir(l.cfg.Dir); err != nil {
		return fmt.Errorf("autonomy log: %w", err)
	}
	l.rotateIfNeeded()
	f, err := os.OpenFile(l.Path(), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("autonomy log: %w", err)
	}
	_, werr := f.Write(line)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return fmt.Errorf("autonomy log: %w", werr)
	}
	return nil
}

// Entries are the entries of the current file, oldest first; a line that
// cannot be read is skipped. A missing file has none.
func (l *AutonomyLog) Entries() ([]LogEntry, error) {
	l.mu.Lock()
	b, err := os.ReadFile(l.Path())
	l.mu.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("autonomy log: %w", err)
	}
	var out []LogEntry
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), len(b)+1)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var e LogEntry
		if err := json.Unmarshal(line, &e); err != nil {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// rotateIfNeeded renames the file once it reached the limit, and deletes
// renamed files older than 90 days, then the oldest ones while the files
// would pass MaxTotalBytes with the new one full. Failures are logged: the
// entry is still appended.
func (l *AutonomyLog) rotateIfNeeded() {
	info, err := os.Stat(l.Path())
	if err != nil || info.Size() < l.cfg.RotateBytes {
		return
	}
	now := l.cfg.Now()
	stamp := fmt.Sprintf("%s%d", rotatedPrefix, now.Unix())
	dest, err := platform.FreePath(func(n int) string {
		if n == 0 {
			return filepath.Join(l.cfg.Dir, stamp+".jsonl")
		}
		return filepath.Join(l.cfg.Dir, fmt.Sprintf("%s-%d.jsonl", stamp, n))
	})
	if err == nil {
		err = os.Rename(l.Path(), dest)
	}
	if err != nil {
		l.cfg.Log.Warn("autonomy log not rotated", "err", err)
		return
	}
	cutoff := now.Add(-LogKeepRotated)
	entries, err := os.ReadDir(l.cfg.Dir)
	if err != nil {
		return
	}
	type rotated struct {
		name string
		size int64
		mod  time.Time
	}
	var kept []rotated
	total := l.cfg.RotateBytes // room for the new file
	for _, de := range entries {
		name := de.Name()
		if !strings.HasPrefix(name, rotatedPrefix) || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		fi, err := de.Info()
		if err != nil {
			continue
		}
		if fi.ModTime().Before(cutoff) {
			l.remove(name)
			continue
		}
		kept = append(kept, rotated{name, fi.Size(), fi.ModTime()})
		total += fi.Size()
	}
	// Oldest first; files renamed in the same second by their suffix.
	slices.SortFunc(kept, func(a, b rotated) int {
		return cmp.Or(a.mod.Compare(b.mod), cmp.Compare(len(a.name), len(b.name)), strings.Compare(a.name, b.name))
	})
	for _, r := range kept {
		if total <= l.cfg.MaxTotalBytes {
			break
		}
		if l.remove(r.name) {
			total -= r.size
		}
	}
}

// remove deletes a renamed file of the log; false when it could not.
func (l *AutonomyLog) remove(name string) bool {
	if err := os.Remove(filepath.Join(l.cfg.Dir, name)); err != nil {
		l.cfg.Log.Warn("old autonomy log not deleted", "path", name, "err", err)
		return false
	}
	return true
}

// PlanLabel is a plan as the autonomy log names it: «3 · Title».
func PlanLabel(number int64, title string) string { return fmt.Sprintf("%d · %s", number, title) }
