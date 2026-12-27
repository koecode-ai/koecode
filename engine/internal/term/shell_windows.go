// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testguard"
)

// On Windows no login shell tells the user's environment: Windows builds
// it from the registry (platform.UserEnviron), as for a terminal opened
// now. The engine takes its PATH from there, read again for each start, so
// a CLI an installer just put on PATH is found; the rest of a program's
// environment is the one the caller gives (Spec.Env), as on Unix.

// UserCommand is a spec running argv as the user's terminal would: the
// program argv[0] names, found on the user's PATH (LookPath's rule: a
// program, or npm's shim of one, never a batch file), with the user's PATH
// and then after, without a shell between. It is the one way the engine
// launches a CLI for the user. shell is not used on Windows. The caller
// sets the rest of the spec (Dir, Env, size, label).
func UserCommand(_ string, argv []string, after AfterProfile) Spec {
	if len(argv) == 0 {
		return Spec{user: &after}
	}
	return Spec{Path: argv[0], Args: argv[1:], user: &after}
}

// LoginShell is a spec running the user's shell (shell empty is
// platform.UserShell), interactive, with the user's profile and PATH, as
// their terminal opens it; line, when not empty, is what it runs. It is for
// what is a shell line by definition (a project's process, the session's
// terminal); a program goes through UserCommand. The caller sets the rest
// of the spec (Dir, Env, size, label).
//
// PowerShell (pwsh.exe, powershell.exe) gets -NoLogo, and the line as
// -EncodedCommand, which no quoting can change; any other shell (Git Bash's
// bash.exe) is taken for a POSIX one: -l -i, and -c line. cmd.exe is not
// offered: no program can compose its command line safely.
func LoginShell(shell, line string) Spec {
	if shell == "" {
		shell = platform.UserShell()
	}
	var args []string
	if isPowerShell(shell) {
		args = []string{"-NoLogo"}
		if line != "" {
			args = append(args, "-EncodedCommand", encodedCommand(line))
		}
	} else {
		args = []string{"-l", "-i"}
		if line != "" {
			args = append(args, "-c", line)
		}
	}
	return Spec{Path: shell, Args: args, user: &AfterProfile{}}
}

// CommandLine is a spec running line with PowerShell, without the user's
// profile, for a command line given whole by a program whose environment is
// set already (an ACP agent's terminal/create with no args). The caller
// sets the rest of the spec (Dir, Env, label).
func CommandLine(line string) Spec {
	shell := platform.UserShell()
	if !isPowerShell(shell) {
		return Spec{Path: shell, Args: []string{"-c", line}}
	}
	return Spec{Path: shell, Args: []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", encodedCommand(line)}}
}

// isPowerShell reports whether shell is PowerShell, by its program's name.
func isPowerShell(shell string) bool {
	switch strings.ToLower(strings.TrimSuffix(filepath.Base(shell), filepath.Ext(shell))) {
	case "pwsh", "powershell":
		return true
	}
	return false
}

// encodedCommand is line as PowerShell's -EncodedCommand takes it: UTF-16LE
// in base64.
func encodedCommand(line string) string {
	u := utf16.Encode([]rune(line))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// A command line an agent runs on Windows is read by one of two shells:
// Claude Code runs its statusLine and command hooks with Git Bash when
// Git for Windows is installed, else with PowerShell
// (code.claude.com/docs/en/hooks, «shell»), and the engine cannot know
// which. No quoting means the same in both (bash's '…' keeps a backslash
// PowerShell's doubles a quote in; a quoted program needs PowerShell's &,
// which bash refuses), so a line is made only of words that need none, and
// the engine's binary is named by its name, its folder put first on the
// agent's PATH (CommandWord).

// QuotesAnyWord: QuotedLine takes bare words only.
const QuotesAnyWord = false

// CommandWord is how a command line names the program at path: its file
// name, which both shells find on PATH (bash with the .exe or without),
// and pathDir, its folder, which the agent's PATH needs first.
func CommandWord(path string) (word, pathDir string) {
	return filepath.Base(path), filepath.Dir(path)
}

// QuotedLine is the text of a command line that Git Bash and PowerShell
// both run as argv: the words as they are, each one a bare word of both
// (bareWord). A word that would need quoting fails.
func QuotedLine(argv []string) (string, error) {
	if len(argv) == 0 {
		return "", errors.New("term: an empty command line")
	}
	for _, w := range argv {
		if !bareWord(w) {
			return "", fmt.Errorf("term: %q is not a word Git Bash and PowerShell read alike", w)
		}
	}
	return strings.Join(argv, " "), nil
}

// bareWord reports whether w means itself, unquoted, in Git Bash and in
// PowerShell: ASCII letters and digits and . _ - / : = + only, and not
// empty. Nothing of it expands, globs, splits, splats or ends a command
// in either (no $ ` ' " \ ; | & < > ( ) { } [ ] * ? ~ # @ , or space).
// Nor is it a word PowerShell changes when it passes it to a program: one
// that starts with - and holds . or : (-Dfoo.bar reaches it as -Dfoo and
// .bar), or -- alone, which Windows PowerShell 5.1 drops.
func bareWord(w string) bool {
	if w == "" || w == "--" || strings.HasPrefix(w, "-") && strings.ContainsAny(w, ".:") {
		return false
	}
	for _, c := range w {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.ContainsRune("._-/:=+", c):
		default:
			return false
		}
	}
	return true
}

// UserEnv is the user's environment: env (nil is the engine's) with the
// user's PATH (above). shell is not used on Windows.
func UserEnv(_ context.Context, _ string, env []string) []string {
	return userEnviron(env, AfterProfile{})
}

// LoginEnv is UserEnv, for a program spoken to over its stdin. dir and
// shell are not used on Windows: no profile runs.
func LoginEnv(ctx context.Context, shell, _ string, env []string) ([]string, error) {
	return UserEnv(ctx, shell, env), nil
}

// Find finds the program name as the user's terminal would: on the
// user's PATH (UserEnv of env), else on the engine's, and only then in the
// folder its official installer uses (installDirs), with the extensions of
// PATHEXT, by launch's rule (a program, or npm's shim of one; a batch or
// PowerShell file alone is not found). It is the one search of what the
// engine runs, so what checks a CLI and what starts it agree. The user's
// PATH is read for each call, so a CLI installed later is found.
func Find(_ context.Context, _ string, name string, env []string) Found {
	user := userEnviron(env, AfterProfile{})
	path := platform.EnvValue(user, "PATH")
	if exe := findProgram(name, path, user); exe != "" {
		return Found{Exe: exe, LoginPath: path}
	}
	if exe := findProgram(name, os.Getenv("PATH"), user); exe != "" {
		return Found{Exe: exe}
	}
	exe := findProgram(name, installedIn(name, user), user)
	return Found{Exe: exe, Installer: exe != ""}
}

// FindIn is the program name in the first of dirs (absolute folders only)
// that has it, by LookPath's rule; "" when none.
func FindIn(dirs []string, name string) string {
	return findProgram(name, strings.Join(dirs, string(os.PathListSeparator)), userEnviron(nil, AfterProfile{PathPrepend: dirs}))
}

// findProgram is name on path (or name itself, when it is a path) by
// LookPath's rule, "" when none.
func findProgram(name, path string, env []string) string {
	found := lookIn(name, path, platform.EnvValue(env, "PATHEXT"))
	if found == "" {
		return ""
	}
	if _, _, err := launch(found, env); err != nil && !errors.Is(err, errNoNode) {
		return ""
	}
	return found
}

// userEnviron is env (nil is the engine's) with the user's PATH, read from
// the registry now, and then after: its Env set and its PathPrepend first
// in PATH. Without the registry's, the PATH of env stays.
func userEnviron(env []string, after AfterProfile) []string {
	if env == nil {
		env = os.Environ()
	}
	path := platform.EnvValue(env, "PATH")
	if reg, err := platform.UserEnviron(); err == nil {
		if p := platform.EnvValue(reg, "PATH"); p != "" {
			path = p
		}
	}
	if len(after.PathPrepend) > 0 {
		path = strings.Join(append(append([]string{}, after.PathPrepend...), path), string(os.PathListSeparator))
	}
	out := platform.ReplaceEnv(env, "PATH="+path)
	for _, kv := range after.Env {
		if name, value, ok := strings.Cut(kv, "="); ok && validEnvName(name) {
			out = platform.ReplaceEnv(out, name+"="+value)
		}
	}
	return out
}

// prepareSpec makes spec what Windows starts: the user's PATH when
// UserCommand or LoginShell made it, and the program found by launch's
// rule (an npm shim becomes the program it stands for). A program not
// found, or one that is not started (a batch file), fails here.
func prepareSpec(spec *Spec) error {
	env := spec.Env
	if spec.user != nil {
		env = userEnviron(env, *spec.user)
		spec.Env = env
	} else if env == nil {
		env = os.Environ()
	}
	exe := spec.Path
	if !strings.ContainsAny(exe, `\/`) {
		exe = lookIn(exe, platform.EnvValue(env, "PATH"), platform.EnvValue(env, "PATHEXT"))
		if exe == "" {
			return &os.PathError{Op: "start", Path: spec.Path, Err: os.ErrNotExist}
		}
	}
	program, prefix, err := launch(exe, env)
	if err != nil {
		return err
	}
	spec.Path, spec.Args = program, append(prefix, spec.Args...)
	return nil
}

// lookIn is the file name names on path (absolute folders only), or name
// itself when it has a folder: as it is when it ends in one of pathExt's
// extensions, else with the first of them that makes a file; "" when none.
// In a test a real agent CLI is none (testguard.Hidden), so the lookup goes
// on as on a machine without it.
func lookIn(name, path, pathExt string) string {
	if strings.ContainsAny(name, `\/`) {
		if p := withExt(name, pathExt); !testguard.Hidden(p) {
			return p
		}
		return ""
	}
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if p := withExt(filepath.Join(dir, name), pathExt); p != "" && !testguard.Hidden(p) {
			return p
		}
	}
	return ""
}

func withExt(base, pathExt string) string {
	if platform.HasExecutableExt(base, pathExt) && platform.IsFile(base) {
		return base
	}
	for _, ext := range platform.PathExts(pathExt) {
		if p := base + ext; platform.IsFile(p) {
			return p
		}
	}
	return ""
}

// droppedPath is path between quotes, as Windows Terminal writes a dropped
// file with a space, so the shell reads it whole whichever it is: bash
// takes the backslashes of a bare path for escapes. An agent drops the
// quotes. Between double quotes PowerShell or bash still reads $ and `,
// bash \\ and !, and PowerShell a curly double quote: a path with one goes
// between single quotes, a single quote inside doubled as PowerShell wants
// it (bash has no spelling both share).
func droppedPath(path string) string {
	if !strings.ContainsAny(path, "$`!\u201c\u201d\u201e") && !strings.Contains(path, `\\`) {
		return `"` + path + `"`
	}
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range path {
		b.WriteRune(r)
		if strings.ContainsRune("'\u2018\u2019\u201a\u201b", r) { // each one is a single quote to PowerShell
			b.WriteRune(r)
		}
	}
	b.WriteByte('\'')
	return b.String()
}
