// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"koecode.ai/engine/internal/platform"
)

const testSID = "S-1-5-21-1-2-3-1001"

func schtasksSystem(t *testing.T, f *taskTools) System {
	t.Helper()
	sys := testSystem(t, f.fakeTools, nil)
	sys.User = `DEMO-PC\koe`
	sys.SID = testSID
	sys.StateDir = t.TempDir()
	sys.ReadTask = func(path string) (platform.ScheduledTask, bool, error) {
		if path != `\KoeCode\Engine (koe)` {
			t.Errorf("ReadTask(%s)", path)
		}
		if f.queryErr != nil {
			return platform.ScheduledTask{}, false, f.queryErr
		}
		return f.task, f.installed, nil
	}
	f.lockPath = filepath.Join(sys.StateDir, RunLockName)
	// Before the state folder is removed (cleanups run last first).
	t.Cleanup(f.end)
	return sys
}

// decodeTask reads TaskXML's bytes back: UTF-16 little endian after its
// byte order mark.
func decodeTask(t *testing.T, data []byte) (string, taskDoc) {
	t.Helper()
	if len(data) < 2 || len(data)%2 != 0 || binary.LittleEndian.Uint16(data) != 0xFEFF {
		t.Fatalf("not UTF-16 LE with a byte order mark: % x", data[:min(len(data), 8)])
	}
	units := make([]uint16, 0, len(data)/2-1)
	for i := 2; i < len(data); i += 2 {
		units = append(units, binary.LittleEndian.Uint16(data[i:]))
	}
	text := string(utf16.Decode(units))
	body := text[strings.Index(text, "<Task"):]
	var doc taskDoc
	if err := xml.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("%v:\n%s", err, text)
	}
	return text, doc
}

func TestTaskXML(t *testing.T) {
	spec := Spec{
		Binary: `C:\Users\Ana María\AppData\Local\KoeCode\bin\koecode.exe`,
		Args:   []string{"--listen", ":18765", "--data-dir", `C:\Datos con espacio\`},
		Env:    map[string]string{"HOME": `C:\Users\Ana María`},
	}
	data, err := TaskXML(spec, testSID)
	if err != nil {
		t.Fatal(err)
	}
	text, doc := decodeTask(t, data)
	if !strings.HasPrefix(text, `<?xml version="1.0" encoding="UTF-16"?>`) {
		t.Errorf("declaration: %q", text[:40])
	}
	s := doc.Settings
	for _, c := range []struct {
		name      string
		got, want any
	}{
		{"command", doc.Actions.Exec.Command, spec.Binary},
		{"arguments", doc.Actions.Exec.Arguments, `service run --listen :18765 --data-dir "C:\Datos con espacio\\"`},
		{"trigger user", doc.Logon.UserID, testSID},
		{"principal", doc.Principal.UserID, testSID},
		{"logon type", doc.Principal.LogonType, "InteractiveToken"},
		{"run level", doc.Principal.RunLevel, "LeastPrivilege"},
		{"time limit", s.ExecutionTimeLimit, "PT0S"},
		{"instances", s.MultipleInstancesPolicy, "IgnoreNew"},
		{"battery", s.DisallowStartIfOnBatteries || s.StopIfGoingOnBatteries, false},
		{"idle", s.RunOnlyIfIdle || s.Idle.StopOnIdleEnd, false},
		{"priority", s.Priority, 5},
		{"restart", s.Restart, restartOnFailure{Interval: "PT1M", Count: 3}},
		{"enabled", s.Enabled && doc.Logon.Enabled, true},
	} {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	// A task sets no environment.
	if strings.Contains(text, "HOME") {
		t.Errorf("the task names the environment:\n%s", text)
	}
}

// A path with a % is refused, not written for the Task Scheduler to
// expand into another: in the binary's folder or in an argument.
// TestTaskXMLApp: the app's task puts EmbeddedFlag right after RunCommand,
// and its arguments read back as the words written.
func TestTaskXMLApp(t *testing.T) {
	spec := Spec{
		Mode:   ModeApp,
		Binary: `C:\Users\Ana María\koecode.exe`,
		Args:   []string{"--listen", ":8765", "--socket", `C:\a "b"\engine.sock`},
	}
	data, err := TaskXML(spec, testSID)
	if err != nil {
		t.Fatal(err)
	}
	_, doc := decodeTask(t, data)
	if want := `service run --embedded --listen :8765 --socket "C:\a \"b\"\engine.sock"`; doc.Actions.Exec.Arguments != want {
		t.Errorf("arguments %s, want %s", doc.Actions.Exec.Arguments, want)
	}
	words := append([]string{doc.Actions.Exec.Command}, windowsWords(doc.Actions.Exec.Arguments)...)
	if !slices.Equal(words, taskCommand(spec)) || !IsAppCommand(words) {
		t.Errorf("words %q, want %q", words, taskCommand(spec))
	}
	// The rest of the task is the headless one's.
	headless := spec
	headless.Mode = ModeHeadless
	hdata, err := TaskXML(headless, testSID)
	if err != nil {
		t.Fatal(err)
	}
	_, hdoc := decodeTask(t, hdata)
	hdoc.Actions.Exec.Arguments = doc.Actions.Exec.Arguments
	if hdoc != doc {
		t.Errorf("the app's task differs beyond its arguments:\n%+v\n%+v", doc, hdoc)
	}
}

func TestTaskXMLRefusesAPercent(t *testing.T) {
	for _, spec := range []Spec{
		{Binary: `C:\Users\a%USERNAME%b\AppData\Local\KoeCode\bin\koecode.exe`},
		{Binary: `C:\koecode.exe`, Args: []string{"--data-dir", `C:\100%\datos`}},
	} {
		if _, err := TaskXML(spec, testSID); !errors.Is(err, ErrPercent) || !strings.Contains(err.Error(), `%\`) && !strings.Contains(err.Error(), `%b`) {
			t.Errorf("%+v: %v, want ErrPercent naming the path", spec, err)
		}
	}
}

// windowsArg is what syscall.EscapeArg gives (compared with it on
// Windows, windowsarg_windows_test.go).
var windowsArgCases = []struct{ in, want string }{
	{"", `""`},
	{"serve", "serve"},
	{`C:\a\b`, `C:\a\b`},
	{"a b", `"a b"`},
	{`C:\a b\`, `"C:\a b\\"`},
	{`say "hi"`, `"say \"hi\""`},
	{`a\"b`, `a\\\"b`},
	{"tab\there", "\"tab\there\""},
	{"Ana María", `"Ana María"`},
}

func TestWindowsArg(t *testing.T) {
	for _, c := range windowsArgCases {
		if got := windowsArg(c.in); got != c.want {
			t.Errorf("windowsArg(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

// windowsWordsCases are command lines and their words as Go's os.Args has
// them on Windows (compared with the system's split there,
// windowsarg_windows_test.go).
var windowsWordsCases = []struct {
	line string
	want []string
}{
	{"", nil},
	{"  \t ", nil},
	{"service run", []string{"service", "run"}},
	{"a  \t b ", []string{"a", "b"}},
	{`""`, []string{""}},
	{`a "" b`, []string{"a", "", "b"}},
	{`"a b"c d`, []string{"a bc", "d"}},
	{`C:\a\b`, []string{`C:\a\b`}},
	{`"C:\a b\\"`, []string{`C:\a b\`}},
	{`a\\\"b`, []string{`a\"b`}},
	{`a\\"b c"`, []string{`a\b c`}},
	{`"a""b"`, []string{`a"b`}},
	{`"a b`, []string{"a b"}},
	{`a\`, []string{`a\`}},
}

func TestWindowsWords(t *testing.T) {
	for _, c := range windowsWordsCases {
		if got := windowsWords(c.line); !slices.Equal(got, c.want) {
			t.Errorf("windowsWords(%s) = %q, want %q", c.line, got, c.want)
		}
	}
	// It reads back what windowsArg writes.
	var line []string
	var want []string
	for _, c := range windowsArgCases {
		line = append(line, windowsArg(c.in))
		want = append(want, c.in)
	}
	if got := windowsWords(strings.Join(line, " ")); !slices.Equal(got, want) {
		t.Errorf("windowsWords(%s) = %q, want %q", strings.Join(line, " "), got, want)
	}
}

func TestSchtasksPath(t *testing.T) {
	m := NewSchtasks(schtasksSystem(t, newTaskTools(t, false, "")))
	if got := m.Path(); got != `\KoeCode\Engine (koe)` {
		t.Errorf("Path = %s", got)
	}
}

// taskTools plays schtasks and the Task Scheduler: the task exists once
// created, with the action of the XML /Create read, until deleted; /Run
// starts its supervisor (holds its lock) and /End ends it.
type taskTools struct {
	*fakeTools
	t         *testing.T
	installed bool
	task      platform.ScheduledTask
	// queryErr is what asking the Task Scheduler for the task fails with.
	queryErr error
	// lockPath is the supervisor's lock, held by supervisor while it runs.
	lockPath   string
	supervisor *platform.FileLock
}

// headlessTask is the action of a headless task installed before a test.
var headlessTask = platform.ScheduledTask{Command: `C:\k\koecode.exe`, Arguments: "service run --listen :18765"}

func newTaskTools(t *testing.T, installed bool, fail string) *taskTools {
	f := &taskTools{fakeTools: &fakeTools{}, t: t, installed: installed}
	if installed {
		f.task = headlessTask
	}
	f.answer = func(line string) (string, error) {
		switch {
		case fail != "" && strings.HasPrefix(line, "schtasks "+fail):
			return "ERROR: Access is denied.", errExit
		case strings.HasPrefix(line, "schtasks /Create"):
			xmlPath := strings.TrimSuffix(strings.SplitN(line, " /XML ", 2)[1], " /F")
			data, err := os.ReadFile(xmlPath)
			if err != nil {
				t.Fatalf("the task's XML: %v", err)
			}
			_, doc := decodeTask(t, data)
			f.installed = true
			f.task = platform.ScheduledTask{Command: doc.Actions.Exec.Command, Arguments: doc.Actions.Exec.Arguments}
		case strings.HasPrefix(line, "schtasks /Delete"):
			f.installed, f.task = false, platform.ScheduledTask{}
		case strings.HasPrefix(line, "schtasks /Run"):
			f.start()
		case strings.HasPrefix(line, "schtasks /End"):
			f.end()
		}
		return "SUCCESS", nil
	}
	return f
}

// start takes the supervisor's lock, as a running `service run` holds it.
func (f *taskTools) start() {
	if f.supervisor != nil {
		return
	}
	lock, err := platform.LockFile(f.lockPath)
	if err != nil {
		f.t.Fatal(err)
	}
	f.supervisor = lock
}

// end lets the lock go, as an ended supervisor does.
func (f *taskTools) end() {
	if f.supervisor != nil {
		_ = f.supervisor.Unlock()
		f.supervisor = nil
	}
}

// verbs are the schtasks calls, without their arguments after /TN's.
func verbs(calls []string) []string {
	var out []string
	for _, c := range calls {
		f := strings.Fields(c)
		out = append(out, f[1])
	}
	return out
}

func TestSchtasksInstall(t *testing.T) {
	f := newTaskTools(t, false, "")
	sys := schtasksSystem(t, f)
	m := NewSchtasks(sys)
	spec := Spec{Binary: `C:\k\koecode.exe`, Args: []string{"--listen", ":18765"}}
	if _, err := m.Install(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if got := verbs(f.calls); !slices.Equal(got, []string{"/Create", "/Run"}) {
		t.Errorf("first install: %v", f.calls)
	}
	if !strings.Contains(f.calls[0], `/TN \KoeCode\Engine (koe) /XML `) || !strings.HasSuffix(f.calls[0], " /F") {
		t.Errorf("create: %s", f.calls[0])
	}
	// The XML file is temporary.
	xmlPath := strings.TrimSuffix(strings.SplitN(f.calls[0], " /XML ", 2)[1], " /F")
	if platform.FileExists(xmlPath) {
		t.Errorf("the task's XML %s was left behind", xmlPath)
	}
	// A reinstall ends the running task first, so /Run starts the new one.
	f.calls = nil
	if _, err := m.Install(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if got := verbs(f.calls); !slices.Equal(got, []string{"/End", "/Create", "/Run"}) {
		t.Errorf("reinstall: %v", f.calls)
	}
	if mode, ok, err := m.Installed(); !ok || err != nil || mode != ModeHeadless {
		t.Errorf("Installed = %v, %v", mode, ok)
	}
}

func TestSchtasksFirstInstallFailsCleanly(t *testing.T) {
	f := newTaskTools(t, false, "/Run")
	m := NewSchtasks(schtasksSystem(t, f))
	if _, err := m.Install(context.Background(), Spec{Binary: `C:\k\koecode.exe`}); err == nil {
		t.Fatal("a failed /Run installed")
	}
	if !f.called(`schtasks /Delete /TN \KoeCode\Engine (koe) /F`) {
		t.Errorf("the task was not removed: %v", f.calls)
	}
	if _, ok, err := m.Installed(); ok || err != nil {
		t.Error("a task is left")
	}
}

// TestSchtasksInstallApp: the app's task runs `service run --embedded`;
// installed again with the same command while its supervisor runs, it is
// neither written nor restarted; otherwise (stopped, another command) it
// is ended, written and started, as the headless task always is.
func TestSchtasksInstallApp(t *testing.T) {
	f := newTaskTools(t, false, "")
	m := NewSchtasks(schtasksSystem(t, f))
	spec := Spec{Mode: ModeApp, Binary: `C:\Users\Ana María\AppData\Local\KoeCode\koecode.exe`, Args: []string{"--listen", ":8765", "--data-dir", `C:\Datos con espacio\`}}
	ctx := context.Background()

	res, err := m.Install(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Unchanged || !slices.Equal(verbs(f.calls), []string{"/Create", "/Run"}) {
		t.Errorf("first install: %+v, %v", res, f.calls)
	}
	if f.task.Command != spec.Binary || f.task.Arguments != `service run --embedded --listen :8765 --data-dir "C:\Datos con espacio\\"` {
		t.Errorf("task %+v", f.task)
	}
	if mode, ok, err := m.Installed(); mode != ModeApp || !ok || err != nil {
		t.Errorf("Installed = %v, %v, %v; want the app's", mode, ok, err)
	}

	// The same command, its supervisor running: nothing is run.
	f.calls = nil
	if res, err = m.Install(ctx, spec); err != nil || !res.Unchanged || len(f.calls) != 0 {
		t.Errorf("unchanged: %+v, %v, %v", res, err, f.calls)
	}

	// The same command, the supervisor not running (the engine was shut
	// down): written again and started.
	f.end()
	if res, err = m.Install(ctx, spec); err != nil || res.Unchanged || !slices.Equal(verbs(f.calls), []string{"/End", "/Create", "/Run"}) {
		t.Errorf("stopped: %+v, %v, %v", res, err, f.calls)
	}

	// Another command while it runs: ended, written and started.
	for _, other := range []Spec{
		{Mode: ModeApp, Binary: spec.Binary, Args: []string{"--listen", ":8766"}},
		{Mode: ModeApp, Binary: `C:\other\koecode.exe`, Args: spec.Args},
	} {
		f.calls = nil
		if res, err = m.Install(ctx, other); err != nil || res.Unchanged || !slices.Equal(verbs(f.calls), []string{"/End", "/Create", "/Run"}) {
			t.Errorf("%+v: %+v, %v, %v", other, res, err, f.calls)
		}
	}

	// The headless task over the app's (the CLI refuses it first): the
	// same rule as any change; and a headless reinstall restarts even
	// with the same command.
	headless := Spec{Binary: spec.Binary, Args: spec.Args}
	for range 2 {
		f.calls = nil
		if res, err = m.Install(ctx, headless); err != nil || res.Unchanged || !slices.Equal(verbs(f.calls), []string{"/End", "/Create", "/Run"}) {
			t.Errorf("headless: %+v, %v, %v", res, err, f.calls)
		}
		if mode, ok, _ := m.Installed(); mode != ModeHeadless || !ok {
			t.Errorf("Installed = %v, %v; want headless", mode, ok)
		}
	}

	// The app's over the headless task, running: replaced.
	f.calls = nil
	if res, err = m.Install(ctx, spec); err != nil || res.Unchanged || !slices.Equal(verbs(f.calls), []string{"/End", "/Create", "/Run"}) {
		t.Errorf("over the headless task: %+v, %v, %v", res, err, f.calls)
	}
}

// TestSchtasksInstalledMode: the task's kind is read from its action, a
// task written by hand or by another version too.
func TestSchtasksInstalledMode(t *testing.T) {
	f := newTaskTools(t, true, "")
	m := NewSchtasks(schtasksSystem(t, f))
	for _, c := range []struct {
		task platform.ScheduledTask
		want Mode
	}{
		{headlessTask, ModeHeadless},
		{platform.ScheduledTask{Command: `C:\k\koecode.exe`, Arguments: "service run --embedded"}, ModeApp},
		{platform.ScheduledTask{Command: `C:\a b\koecode.exe`, Arguments: `service  run --data-dir "C:\x y\\" --embedded`}, ModeApp},
		{platform.ScheduledTask{Command: `C:\k\koecode.exe`, Arguments: "service run --embedded=true"}, ModeApp},
		{platform.ScheduledTask{Command: `C:\k\koecode.exe`, Arguments: `service run --data-dir "C:\--embedded"`}, ModeHeadless},
		{platform.ScheduledTask{Command: `C:\k\koecode.exe`, Arguments: "--embedded service run"}, ModeHeadless},
		// A task whose first action starts no program.
		{platform.ScheduledTask{}, ModeHeadless},
	} {
		f.task = c.task
		if mode, ok, err := m.Installed(); mode != c.want || !ok || err != nil {
			t.Errorf("%+v: %v, %v, %v; want %v", c.task, mode, ok, err, c.want)
		}
	}
}

func TestSchtasksUnavailable(t *testing.T) {
	sys := schtasksSystem(t, newTaskTools(t, false, ""))
	sys.SID = ""
	var ue *UnavailableError
	if err := NewSchtasks(sys).Available(context.Background()); !errors.As(err, &ue) || ue.Reason != Unsupported {
		t.Errorf("no SID: %v", err)
	}
}

func TestSchtasksUninstallAndStatus(t *testing.T) {
	f := newTaskTools(t, false, "")
	sys := schtasksSystem(t, f)
	m := NewSchtasks(sys)
	if removed, err := m.Uninstall(context.Background()); removed || err != nil {
		t.Errorf("nothing installed: %v, %v", removed, err)
	}
	if st := m.Status(context.Background()); st.Installed || st.Active {
		t.Errorf("status = %+v", st)
	}
	if _, err := m.Install(context.Background(), Spec{Binary: `C:\k\koecode.exe`}); err != nil {
		t.Fatal(err)
	}
	// The supervisor's lock is what says it runs.
	if st := m.Status(context.Background()); !st.Installed || !st.Active {
		t.Errorf("with the supervisor's lock held: %+v", st)
	}
	f.end()
	if st := m.Status(context.Background()); !st.Installed || st.Active {
		t.Errorf("installed, no supervisor: %+v", st)
	}
	f.calls = nil
	if removed, err := m.Uninstall(context.Background()); !removed || err != nil {
		t.Errorf("uninstall: %v, %v", removed, err)
	}
	if got := verbs(f.calls); !slices.Equal(got, []string{"/End", "/Delete"}) {
		t.Errorf("uninstall: %v", f.calls)
	}
}

// TestSchtasksCannotTell: a Task Scheduler that refuses the question
// (access denied, not answering) is not «not installed»: status says it
// cannot tell, and install and uninstall fail without touching the task.
func TestSchtasksCannotTell(t *testing.T) {
	f := newTaskTools(t, true, "")
	f.queryErr = errors.New("Access is denied.")
	m := NewSchtasks(schtasksSystem(t, f))
	if _, ok, err := m.Installed(); ok || !errors.Is(err, f.queryErr) {
		t.Errorf("Installed = %v, %v", ok, err)
	}
	if st := m.Status(context.Background()); st.Installed || !errors.Is(st.Err, f.queryErr) {
		t.Errorf("status = %+v", st)
	}
	if removed, err := m.Uninstall(context.Background()); removed || !errors.Is(err, f.queryErr) {
		t.Errorf("uninstall: %v, %v", removed, err)
	}
	if _, err := m.Install(context.Background(), Spec{Binary: `C:\k\koecode.exe`}); !errors.Is(err, f.queryErr) {
		t.Errorf("install: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("ran %v", f.calls)
	}
}

// TestSchtasksSupervisorThatDoesNotStop: a supervisor that still holds its
// lock after /End fails a reinstall and an uninstall, which leave the task
// as it was: the old binary would go on running, or the task be removed
// from under it.
func TestSchtasksSupervisorThatDoesNotStop(t *testing.T) {
	f := newTaskTools(t, true, "")
	sys := schtasksSystem(t, f)
	waited := time.Duration(0)
	sys.Wait = func(d time.Duration) { waited += d }
	m := NewSchtasks(sys)
	lock, err := platform.LockFile(filepath.Join(sys.StateDir, RunLockName))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Unlock() }()
	if _, err := m.Install(context.Background(), Spec{Binary: `C:\k\koecode.exe`}); err == nil || !strings.Contains(err.Error(), "still runs") {
		t.Errorf("reinstall: %v", err)
	}
	if removed, err := m.Uninstall(context.Background()); removed || err == nil {
		t.Errorf("uninstall: %v, %v", removed, err)
	}
	if got := verbs(f.calls); !slices.Equal(got, []string{"/End", "/End"}) {
		t.Errorf("calls: %v", f.calls)
	}
	if waited != 2*stopWait {
		t.Errorf("waited %v, want %v twice", waited, stopWait)
	}
	if !f.installed {
		t.Error("the task was removed")
	}
}
