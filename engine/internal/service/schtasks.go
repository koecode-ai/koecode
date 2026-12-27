// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// TaskFolder is the Task Scheduler folder of the engine's task.
const TaskFolder = `\KoeCode\`

// ErrPercent is a task's command line with a %: the Task Scheduler
// expands %NAME% in a task's command and arguments, and has no way to
// write a % that stays one, so a path (a user's folder, --data-dir) with
// one would run as another path.
var ErrPercent = errors.New("a scheduled task's command line cannot hold a % (the Task Scheduler expands %NAME% in it)")

// RunCommand is the subcommand of koecode the task runs (Supervise).
var RunCommand = []string{"service", "run"}

// stopWait bounds the wait for the task's supervisor to go after
// `schtasks /End`, checked every stopPoll.
const (
	stopWait = 15 * time.Second
	stopPoll = 100 * time.Millisecond
)

// schtasks is the Manager of a scheduled task of the user's (Windows):
// started when the user logs on, in the user's session and
// with the user's token, so the agents see the user's profile and their
// signed-in accounts. The task runs `koecode service run`, the supervisor
// that starts the engine again when it exits (Supervise); the app's
// (ModeApp) runs `koecode service run --embedded`. It is made from the Task
// Scheduler's XML schema with schtasks.exe, which needs no administrator
// for a task of one's own, and read with the Task Scheduler's API
// (System.ReadTask).
type schtasks struct {
	sys System
}

// NewSchtasks returns the scheduled task manager of sys.
func NewSchtasks(sys System) Manager { return &schtasks{sys: sys} }

func (m *schtasks) Kind() string { return "schtasks" }

// Path is the task's full name, \KoeCode\Engine (<user>): one task per user
// of the machine.
func (m *schtasks) Path() string { return TaskFolder + "Engine (" + m.user() + ")" }

// user is the user's name without its domain or machine.
func (m *schtasks) user() string {
	u := m.sys.User
	if i := strings.LastIndexByte(u, '\\'); i >= 0 {
		u = u[i+1:]
	}
	return u
}

func (m *schtasks) tool(ctx context.Context, args ...string) (string, error) {
	return m.sys.run(ctx, "schtasks", args...)
}

func (m *schtasks) Available(context.Context) error {
	if _, err := m.sys.LookPath("schtasks"); err != nil {
		return &UnavailableError{Reason: Unsupported, Detail: err.Error()}
	}
	if m.sys.SID == "" || m.user() == "" {
		return &UnavailableError{Reason: Unsupported, Detail: "the user's name or security identifier is not known"}
	}
	return nil
}

func (m *schtasks) Install(ctx context.Context, spec Spec) (InstallResult, error) {
	var res InstallResult
	if err := m.Available(ctx); err != nil {
		return res, err
	}
	data, err := TaskXML(spec, m.sys.SID)
	if err != nil {
		return res, err
	}
	words, existed, err := m.command()
	if err != nil {
		return res, err
	}
	if spec.Mode == ModeApp && existed && slices.Equal(words, taskCommand(spec)) && RunActive(m.sys.StateDir) {
		// The app runs the same command on every start: the same task with
		// its supervisor running is left alone, so the user's sessions go
		// on.
		res.Unchanged = true
		return res, nil
	}
	f, err := os.CreateTemp("", "koecode-task-*.xml")
	if err != nil {
		return res, err
	}
	defer func() { _ = os.Remove(f.Name()) }() // a temporary file
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return res, err
	}
	if existed {
		// The running supervisor runs the old binary and arguments: it
		// goes first, so /Run starts the new one (the task ignores a
		// start while an instance runs).
		if err := m.stop(ctx); err != nil {
			return res, err
		}
	}
	if _, err := m.tool(ctx, "/Create", "/TN", m.Path(), "/XML", f.Name(), "/F"); err != nil {
		return res, err
	}
	if _, err := m.tool(ctx, "/Run", "/TN", m.Path()); err != nil {
		if !existed {
			// A first install that failed leaves no task behind.
			_, _ = m.tool(ctx, "/Delete", "/TN", m.Path(), "/F")
		}
		return res, err
	}
	return res, nil
}

// stop ends the task's supervisor, whose engine ends with it (its job),
// and waits until it is gone: an error when it still runs after stopWait
// (the old binary would go on running, or the task be removed from under
// it). A task not running is no error.
func (m *schtasks) stop(ctx context.Context) error {
	_, endErr := m.tool(ctx, "/End", "/TN", m.Path())
	for range stopWait / stopPoll {
		if !RunActive(m.sys.StateDir) {
			return nil
		}
		m.sys.Wait(stopPoll)
	}
	if !RunActive(m.sys.StateDir) {
		return nil
	}
	err := fmt.Errorf("the task's supervisor («koecode service run») still runs %d s after it was ended", int(stopWait.Seconds()))
	if endErr != nil {
		err = fmt.Errorf("%w: %w", err, endErr)
	}
	return err
}

// Installed reads the task's command from the Task Scheduler: the app's
// when EmbeddedFlag follows RunCommand (IsAppCommand).
func (m *schtasks) Installed() (Mode, bool, error) {
	words, ok, err := m.command()
	if err != nil || !ok {
		return ModeHeadless, false, err
	}
	if IsAppCommand(words) {
		return ModeApp, true, nil
	}
	return ModeHeadless, true, nil
}

// command is the installed task's command line, its program and the words
// of its arguments, and whether the task is there.
func (m *schtasks) command() ([]string, bool, error) {
	task, ok, err := m.sys.ReadTask(m.Path())
	if err != nil || !ok {
		return nil, false, err
	}
	return append([]string{task.Command}, windowsWords(task.Arguments)...), true, nil
}

// taskCommand is the command line of spec's task: the binary, RunCommand,
// EmbeddedFlag for the app's, and spec.Args.
func taskCommand(spec Spec) []string {
	return append(append([]string{spec.Binary}, RunCommand...), spec.Mode.args(spec.Args)...)
}

func (m *schtasks) Uninstall(ctx context.Context) (bool, error) {
	_, ok, err := m.Installed()
	if err != nil || !ok {
		return false, err
	}
	if err := m.stop(ctx); err != nil {
		return false, err
	}
	if _, err := m.tool(ctx, "/Delete", "/TN", m.Path(), "/F"); err != nil {
		return false, err
	}
	return true, nil
}

// Status: installed when the task exists, active while its supervisor
// holds its lock in the engine's state folder.
func (m *schtasks) Status(context.Context) Status {
	_, installed, err := m.Installed()
	return Status{Installed: installed, Active: RunActive(m.sys.StateDir), Err: err}
}

// TaskXML is the task of spec, running taskCommand, for the user whose
// security identifier is sid, in the Task Scheduler's schema, as UTF-16
// with its byte order mark (what schtasks /XML reads). Its settings: no
// time limit (the default, 72 hours, would end the engine), no condition
// of battery or idleness, one instance, normal priority (the default, 7,
// is below normal), and a start again if the supervisor fails to start.
// spec.Env is not used: a task sets no environment, and the supervisor
// runs with the user's. A command line with % is refused (ErrPercent).
func TaskXML(spec Spec, sid string) ([]byte, error) {
	words := taskCommand(spec)
	for _, w := range words {
		if strings.Contains(w, "%") {
			return nil, fmt.Errorf("%w: %s", ErrPercent, w)
		}
	}
	args := make([]string, len(words)-1)
	for i, w := range words[1:] {
		args[i] = windowsArg(w)
	}
	t := taskDoc{
		Version:     "1.2",
		Xmlns:       "http://schemas.microsoft.com/windows/2004/02/mit/task",
		Description: "KoeCode engine. Written by «koecode service install»; «koecode service uninstall» removes it.",
		Logon:       logonTrigger{Enabled: true, UserID: sid},
		Principal:   principal{ID: "Author", UserID: sid, LogonType: "InteractiveToken", RunLevel: "LeastPrivilege"},
		Settings: taskSettings{
			MultipleInstancesPolicy:    "IgnoreNew",
			DisallowStartIfOnBatteries: false,
			StopIfGoingOnBatteries:     false,
			AllowHardTerminate:         true,
			StartWhenAvailable:         false,
			RunOnlyIfNetworkAvailable:  false,
			Idle:                       idleSettings{StopOnIdleEnd: false, RestartOnIdle: false},
			AllowStartOnDemand:         true,
			Enabled:                    true,
			Hidden:                     false,
			RunOnlyIfIdle:              false,
			ExecutionTimeLimit:         "PT0S",
			Priority:                   5,
			Restart:                    restartOnFailure{Interval: "PT1M", Count: 3},
		},
		Actions: actions{Context: "Author", Exec: execAction{Command: spec.Binary, Arguments: strings.Join(args, " ")}},
	}
	body, err := xml.MarshalIndent(t, "", "  ")
	if err != nil {
		return nil, err
	}
	doc := []rune(`<?xml version="1.0" encoding="UTF-16"?>` + "\r\n" + strings.ReplaceAll(string(body), "\n", "\r\n") + "\r\n")
	units := utf16.Encode(doc)
	out := make([]byte, 2, 2+2*len(units))
	binary.LittleEndian.PutUint16(out, 0xFEFF)
	for _, u := range units {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out, nil
}

type taskDoc struct {
	XMLName     xml.Name     `xml:"Task"`
	Version     string       `xml:"version,attr"`
	Xmlns       string       `xml:"xmlns,attr"`
	Description string       `xml:"RegistrationInfo>Description"`
	Logon       logonTrigger `xml:"Triggers>LogonTrigger"`
	Principal   principal    `xml:"Principals>Principal"`
	Settings    taskSettings `xml:"Settings"`
	Actions     actions      `xml:"Actions"`
}

type logonTrigger struct {
	Enabled bool   `xml:"Enabled"`
	UserID  string `xml:"UserId"`
}

type principal struct {
	ID        string `xml:"id,attr"`
	UserID    string `xml:"UserId"`
	LogonType string `xml:"LogonType"`
	RunLevel  string `xml:"RunLevel"`
}

type taskSettings struct {
	MultipleInstancesPolicy    string           `xml:"MultipleInstancesPolicy"`
	DisallowStartIfOnBatteries bool             `xml:"DisallowStartIfOnBatteries"`
	StopIfGoingOnBatteries     bool             `xml:"StopIfGoingOnBatteries"`
	AllowHardTerminate         bool             `xml:"AllowHardTerminate"`
	StartWhenAvailable         bool             `xml:"StartWhenAvailable"`
	RunOnlyIfNetworkAvailable  bool             `xml:"RunOnlyIfNetworkAvailable"`
	Idle                       idleSettings     `xml:"IdleSettings"`
	AllowStartOnDemand         bool             `xml:"AllowStartOnDemand"`
	Enabled                    bool             `xml:"Enabled"`
	Hidden                     bool             `xml:"Hidden"`
	RunOnlyIfIdle              bool             `xml:"RunOnlyIfIdle"`
	ExecutionTimeLimit         string           `xml:"ExecutionTimeLimit"`
	Priority                   int              `xml:"Priority"`
	Restart                    restartOnFailure `xml:"RestartOnFailure"`
}

type idleSettings struct {
	StopOnIdleEnd bool `xml:"StopOnIdleEnd"`
	RestartOnIdle bool `xml:"RestartOnIdle"`
}

type restartOnFailure struct {
	Interval string `xml:"Interval"`
	Count    int    `xml:"Count"`
}

type actions struct {
	Context string     `xml:"Context,attr"`
	Exec    execAction `xml:"Exec"`
}

type execAction struct {
	Command   string `xml:"Command"`
	Arguments string `xml:"Arguments,omitempty"`
}

// windowsArg is s as one word of a Windows command line, as the C runtime
// and Go's os.Args read it back (windowsWords): syscall.EscapeArg, which builds only on
// Windows, written here so the task's XML is the same on every system (a
// test on Windows compares them).
func windowsArg(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, "\"\\ \t") {
		return s
	}
	hasSpace := strings.ContainsAny(s, " \t")
	if !strings.ContainsAny(s, `"\`) {
		return `"` + s + `"`
	}
	var b strings.Builder
	if hasSpace {
		b.WriteByte('"')
	}
	slashes := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		default:
			slashes = 0
		case '\\':
			slashes++
		case '"':
			for ; slashes > 0; slashes-- {
				b.WriteByte('\\')
			}
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	if hasSpace {
		for ; slashes > 0; slashes-- {
			b.WriteByte('\\')
		}
		b.WriteByte('"')
	}
	return b.String()
}

// windowsWords splits a Windows command line into its words as Go's
// os.Args reads them on Windows (and the C runtime does), the inverse of
// windowsArg: spaces and tabs outside quotes part words; 2n backslashes
// before a quote are n backslashes and the quote opens or closes a quoted
// part, 2n+1 are n and a quote; a doubled quote inside quotes is one
// quote; other backslashes are themselves.
func windowsWords(line string) []string {
	var words []string
	var b strings.Builder
	inWord, quoted, slashes := false, false, 0
	flushSlashes := func(n int) {
		b.WriteString(strings.Repeat(`\`, n))
		slashes = 0
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\\':
			slashes++
			inWord = true
		case c == '"':
			inWord = true
			odd := slashes%2 == 1
			flushSlashes(slashes / 2)
			switch {
			case odd:
				b.WriteByte('"')
			case quoted && i+1 < len(line) && line[i+1] == '"':
				b.WriteByte('"')
				i++
				quoted = false
			default:
				quoted = !quoted
			}
		case !quoted && (c == ' ' || c == '\t'):
			flushSlashes(slashes)
			if inWord {
				words = append(words, b.String())
				b.Reset()
				inWord = false
			}
		default:
			flushSlashes(slashes)
			b.WriteByte(c)
			inWord = true
		}
	}
	flushSlashes(slashes)
	if inWord {
		words = append(words, b.String())
	}
	return words
}
