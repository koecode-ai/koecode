// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package term

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testguard"
)

// The user's environment is the one their terminal has: what an
// interactive login shell gets from the profile and the rc files
// (~/.zprofile and ~/.zshrc, ~/.bash_profile and ~/.bashrc). Most
// installers put their folder on PATH in the rc file, which only an
// interactive shell reads, so a login shell that is not interactive
// (`$SHELL -l -c`) misses it: an engine started from the GUI, which has no
// terminal's environment to inherit, would not find those CLIs.
//
// The engine reads it as VS Code does: `$SHELL -l -i -c` prints the
// environment between two markers made for that run, so what the profile
// prints (a prompt, a motd, a plugin's notice) is not taken for it. Its
// stdin is /dev/null, so a profile that reads stdin reads nothing, and it
// runs in a tree of its own, so it takes no terminal of the engine's. An rc
// file that hangs costs interactiveTimeout: then the login shell that is
// not interactive tells it, and when no shell can, the caller keeps the
// engine's.

// interactiveTimeout bounds each shell that tells the environment: the
// interactive one, and then the one that is not.
var interactiveTimeout = 5 * time.Second

// LoginEnv is the user's environment (above) in dir, the shell started
// with env (nil is the engine's), read now: for a program spoken to over
// its stdin, started with this environment instead of through the shell (a
// profile that execs tmux would replace only this shell). shell empty is
// the user's. ctx bounds it all.
func LoginEnv(ctx context.Context, shell, dir string, env []string) ([]string, error) {
	vars, _, err := loginEnv(ctx, shell, dir, env)
	return vars, err
}

// loginEnv is LoginEnv, and whether the interactive shell told it: the
// other one does not read the rc file, so its PATH may miss folders.
func loginEnv(ctx context.Context, shell, dir string, env []string) (vars []string, interactive bool, err error) {
	if shell == "" {
		shell = platform.UserShell()
	}
	ictx, cancel := context.WithTimeout(ctx, interactiveTimeout)
	vars, err = shellEnv(ictx, shell, dir, env, true)
	cancel()
	if err == nil {
		return vars, true, nil
	}
	lctx, cancel := context.WithTimeout(ctx, interactiveTimeout)
	defer cancel()
	vars, lerr := shellEnv(lctx, shell, dir, env, false)
	if lerr != nil {
		return nil, false, errors.Join(err, lerr)
	}
	return vars, false, nil
}

// shellEnv runs shell as a login shell (interactive or not) and reads the
// environment it prints between its markers.
func shellEnv(ctx context.Context, shell, dir string, env []string, interactive bool) ([]string, error) {
	var nonce [12]byte
	_, _ = rand.Read(nonce[:])
	tag := hex.EncodeToString(nonce[:])
	begin, end := "koecode-env-"+tag+"-begin", "koecode-env-"+tag+"-end"
	line := "printf '%s' '" + begin + "'; env -0; printf '%s' '" + end + "'"
	args := []string{"-l", "-c", line}
	if interactive {
		args = LoginShell(shell, line).Args
	}
	cmd := exec.CommandContext(ctx, shell, args...) //nolint:gosec // the user's own shell
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdin = nil
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	// The whole tree goes on a timeout: a child the rc file started (a
	// plugin's updater) would hold stdout open.
	cmd.Cancel = func() error {
		platform.AdoptTree(cmd.Process.Pid).Kill()
		return nil
	}
	cmd.WaitDelay = time.Second
	if _, err := platform.StartTree(cmd, platform.TreeSpec{}, nil); err != nil {
		return nil, err
	}
	werr := cmd.Wait()
	// The markers count, not the exit status: an rc file's last command
	// that failed is the shell's status.
	out := stdout.Bytes()
	i := bytes.Index(out, []byte(begin))
	if i < 0 {
		return nil, errors.Join(errors.New("term: the login shell printed no environment"), werr)
	}
	out = out[i+len(begin):]
	j := bytes.Index(out, []byte(end))
	if j < 0 {
		return nil, errors.Join(errors.New("term: the login shell's environment is cut short"), werr)
	}
	var vars []string
	for _, kv := range bytes.Split(out[:j], []byte{0}) {
		if bytes.IndexByte(kv, '=') > 0 {
			vars = append(vars, string(kv))
		}
	}
	if len(vars) == 0 {
		return nil, errors.New("term: the login shell printed no environment")
	}
	return vars, nil
}

// userEnv is the user's environment kept for the engine's life, one per
// shell and starting environment. reads counts how many times it was read:
// a lookup that missed reads it again only when nobody did since it looked,
// so lookups that miss together start one shell.
type userEnv struct {
	mu   sync.Mutex
	vars []string
	// interactive: the interactive shell told vars (loginEnv).
	interactive bool
	reads       int
}

var userEnvs sync.Map // shell and env, joined → *userEnv

func userEnvFor(shell string, env []string) *userEnv {
	key := shell + "\x00" + strings.Join(env, "\x00")
	if env == nil {
		key = shell + "\x01"
	}
	e, _ := userEnvs.LoadOrStore(key, &userEnv{})
	return e.(*userEnv)
}

// get is the environment as of a read newer than seen (0 for any), reading
// it when there is none, and whether the interactive shell told it. A read
// that fails keeps the one before.
func (u *userEnv) get(ctx context.Context, shell string, env []string, seen int) (vars []string, interactive bool, reads int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.reads > seen {
		return u.vars, u.interactive, u.reads
	}
	if vars, interactive, err := loginEnv(ctx, shell, "", env); err == nil {
		u.vars, u.interactive = vars, interactive
	}
	u.reads++
	return u.vars, u.interactive, u.reads
}

// UserEnv is the user's environment (above), the shell (empty is the
// user's) started with env (nil is the engine's), read once for the
// engine's life; nil when no shell could tell it. A CLI looked up in it
// that is not there reads it again (LookPath).
func UserEnv(ctx context.Context, shell string, env []string) []string {
	if shell == "" {
		shell = platform.UserShell()
	}
	vars, _, _ := userEnvFor(shell, env).get(ctx, shell, env, 0)
	return vars
}

// Find finds the executable name as the user's terminal would: in the
// PATH of the user's environment (UserEnv: shell, empty the user's, started
// with env, nil the engine's), else in the engine's PATH, and only then in
// the folder its official installer uses (installDirs). It is the one
// search of what the engine runs, so what checks a CLI and what starts it
// agree. The environment is kept, a miss is not: a
// name not found anywhere reads it again, so a CLI installed later is
// found, also one whose installer added its folder to the rc file. ctx
// bounds the shells.
func Find(ctx context.Context, shell, name string, env []string) Found {
	if shell == "" {
		shell = platform.UserShell()
	}
	u := userEnvFor(shell, env)
	vars, interactive, reads := u.get(ctx, shell, env, 0)
	if exe, path := lookIn(name, vars); exe != "" {
		return Found{Exe: exe, LoginPath: path}
	}
	// One in its installer's folder starts no shell at each lookup once the
	// interactive shell told the user's PATH, which goes first. Until then
	// (an rc file that took too long) the PATH may hold another.
	installed := findInstalled(name, vars, env)
	if installed == "" || !interactive {
		vars, _, _ = u.get(ctx, shell, env, reads)
		if exe, path := lookIn(name, vars); exe != "" {
			return Found{Exe: exe, LoginPath: path}
		}
	}
	if found, err := exec.LookPath(name); err == nil && !testguard.Hidden(found) {
		return Found{Exe: found}
	}
	return Found{Exe: installed, Installer: installed != ""}
}

// findInstalled is name in its installer's folder (installDirs), "" when it
// is not there. The home is the one of vars, the user's environment, else
// of env, what their shell starts with (nil is the engine's).
func findInstalled(name string, vars, env []string) string {
	if vars == nil {
		vars = env
	}
	if vars == nil {
		vars = os.Environ()
	}
	return FindIn([]string{installedIn(name, vars)}, name)
}

// FindIn is the program name in the first of dirs (absolute folders only)
// that has it, by LookPath's rule; "" when none.
func FindIn(dirs []string, name string) string {
	for _, dir := range dirs {
		if p := filepath.Join(dir, name); filepath.IsAbs(dir) && executable(p) {
			return p
		}
	}
	return ""
}

// lookIn is name's path in vars' PATH (absolute folders only) and that
// PATH, or "" twice.
func lookIn(name string, vars []string) (exe, path string) {
	for i := len(vars) - 1; i >= 0; i-- {
		if p, ok := strings.CutPrefix(vars[i], "PATH="); ok {
			path = p
			break
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if p := filepath.Join(dir, name); executable(p) {
			return p, path
		}
	}
	return "", ""
}

// executable reports whether p is a program LookPath finds: in a test,
// never a real agent CLI (testguard.Hidden), so the lookup goes on as on a
// machine without it.
func executable(p string) bool {
	return platform.IsExecutable(p) && !testguard.Hidden(p)
}
