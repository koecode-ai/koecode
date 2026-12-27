// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package doctor

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"koecode.ai/engine/internal/platform"
)

// The fixes several results of a check share.
const (
	gitFix = "install git with the system's package manager (on a Mac, «xcode-select --install»)"
	// gitFixWindows: Git for Windows also brings Git Bash, the shell
	// Claude Code runs its hooks and status line in.
	gitFixWindows = "install Git for Windows (git-scm.com, or «winget install --id Git.Git -e»)"
	// longPathsFix needs an administrator's PowerShell.
	longPathsFix = "as an administrator, in PowerShell: «New-ItemProperty -Path 'HKLM:\\SYSTEM\\CurrentControlSet\\Control\\FileSystem' -Name LongPathsEnabled -Value 1 -PropertyType DWORD -Force»"
	portFix      = "stop that process or choose another port with --listen (also in «koecode service install --listen»)"
	clockFix     = "turn on the system's automatic time (NTP)"
	diskFix      = "free space on that disk (the engine needs at least 1 GiB)"
)

// Limits of the clock and disk checks.
const (
	maxClockSkew = 5 * time.Minute
	diskWarn     = 1 << 30   // 1 GiB
	diskFail     = 200 << 20 // 200 MiB
)

// checkUser: the engine runs as a normal user, not root on Unix, which is
// another user. On Windows an elevated process is the same user, and the
// engine admits it: it only says which it is.
func checkUser(_ context.Context, cfg Config) Result {
	r := Result{Name: "user"}
	switch {
	case cfg.Windows && cfg.Elevated:
		r.Detail = fmt.Sprintf("elevated (%s)", cfg.User)
	case cfg.Windows:
		r.Detail = fmt.Sprintf("not elevated (%s)", cfg.User)
	case cfg.Elevated:
		r.Status, r.Detail, r.Fix = Fail, "running as root", "the engine runs as a normal user: run koecode without sudo, as your user"
	default:
		r.Detail = fmt.Sprintf("not running as root (%s)", cfg.User)
	}
	return r
}

func checkGit(ctx context.Context, cfg Config) Result {
	r := Result{Name: "git"}
	gitFix := gitFix
	if cfg.Windows {
		gitFix = gitFixWindows
	}
	exe := lookPath(ctx, cfg, "git")
	if exe == "" {
		r.Status, r.Detail, r.Fix = Fail, "not installed", gitFix
		return r
	}
	// On a Mac without the command line tools /usr/bin/git is there but
	// only offers to install them.
	cctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	out, err := cfg.Version(cctx, cfg.ServiceEnv, exe)
	if err != nil {
		r.Status, r.Detail, r.Fix = Fail, fmt.Sprintf("%s does not work: %s", exe, firstLine(out, err)), gitFix
		return r
	}
	r.Detail = fmt.Sprintf("%s (%s)", strings.TrimSpace(firstLine(out, nil)), exe)
	return r
}

// checkLongPaths is the Windows line of paths past 260 characters: git
// takes them (the engine turns core.longpaths on for every git it runs),
// and the system lets the programs that declare it use them once
// LongPathsEnabled is set. Without it a plan's worktree in a deep project
// may fail in a build tool: a warning, not a failure.
func checkLongPaths(_ context.Context, cfg Config) []Result {
	if cfg.LongPaths == nil {
		return nil
	}
	r := Result{Name: "long paths"}
	on, err := cfg.LongPaths()
	switch {
	case err != nil:
		r.Status, r.Detail, r.Fix = Warn, "could not read LongPathsEnabled: "+err.Error(), longPathsFix
	case !on:
		r.Status, r.Detail, r.Fix = Warn, "off: paths past 260 characters fail in the programs that do not handle them themselves", longPathsFix
	default:
		r.Detail = "on (LongPathsEnabled), and git's core.longpaths for the engine's git"
	}
	return []Result{r}
}

func lookPath(ctx context.Context, cfg Config, name string) string {
	ctx, cancel := context.WithTimeout(ctx, lookPathTimeout)
	defer cancel()
	return cfg.LookPath(ctx, name, cfg.ServiceEnv)
}

func checkPort(ctx context.Context, cfg Config) Result {
	r := Result{Name: "port"}
	addr := cfg.ListenAddr
	if addr == "none" {
		r.Status, r.Detail = Info, "the engine listens on no TCP port (--listen none)"
		return r
	}
	l, err := cfg.Listen("tcp", addr)
	if err == nil {
		l.Close()
		r.Detail = fmt.Sprintf("%s free", addr)
		return r
	}
	if !platform.AddrInUse(err) {
		r.Status, r.Detail, r.Fix = Fail, fmt.Sprintf("cannot listen on %s: %v", addr, err), portFix
		return r
	}
	// Taken: by this machine's engine, or by someone else.
	pctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if id, err := cfg.ProbeEngine(pctx, dialAddr(addr)); err == nil && cfg.EngineID != "" && id == cfg.EngineID {
		r.Detail = fmt.Sprintf("%s is used by this engine, which is running", addr)
		return r
	}
	r.Status, r.Detail, r.Fix = Fail, fmt.Sprintf("%s is taken by another process", addr), portFix
	return r
}

// dialAddr is where to reach a listener on addr: an empty or unspecified
// host is this machine.
func dialAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

func checkClock(ctx context.Context, cfg Config) Result {
	r := Result{Name: "clock"}
	cctx, cancel := context.WithTimeout(ctx, clockTimeout)
	defer cancel()
	start := cfg.Now()
	ref, err := cfg.ReferenceTime(cctx)
	if err != nil {
		// A certificate that is not valid now usually means the clock is
		// wrong, not the certificate.
		if ce, ok := errors.AsType[x509.CertificateInvalidError](err); ok && ce.Reason == x509.Expired {
			r.Status, r.Detail, r.Fix = Fail, "get.koecode.ai's certificate is not valid at this clock's time: the clock looks wrong", clockFix
			return r
		}
		r.Status, r.Detail, r.Fix = Warn, fmt.Sprintf("could not be checked (%v)", err), "check the Internet connection and run «koecode doctor» again"
		return r
	}
	// The reference was taken somewhere during the request: its middle.
	end := cfg.Now()
	local := start.Add(end.Sub(start) / 2)
	skew := local.Sub(ref)
	if skew < 0 {
		skew = -skew
	}
	text := skew.Round(time.Second).String()
	if skew > maxClockSkew {
		r.Status, r.Detail, r.Fix = Fail, fmt.Sprintf("%s off get.koecode.ai's time (more than 5 min)", text), clockFix
		return r
	}
	r.Detail = fmt.Sprintf("%s off get.koecode.ai's time", text)
	return r
}

func checkDisk(_ context.Context, cfg Config) Result {
	r := Result{Name: "disk"}
	dir := existingParent(cfg.DataDir)
	free, err := cfg.FreeSpace(dir)
	if err != nil {
		r.Status, r.Detail, r.Fix = Warn, fmt.Sprintf("could not measure the free space of %s (%v)", dir, err), "check that the engine's data folder can be read"
		return r
	}
	size := formatSize(free)
	switch {
	case free < diskFail:
		r.Status, r.Detail, r.Fix = Fail, fmt.Sprintf("only %s free on %s", size, dir), diskFix
	case free < diskWarn:
		r.Status, r.Detail, r.Fix = Warn, fmt.Sprintf("only %s free on %s", size, dir), diskFix
	default:
		r.Detail = fmt.Sprintf("%s free on %s", size, dir)
	}
	return r
}

// existingParent is dir, or its nearest parent that exists: before the
// first `koecode serve` the data folder is not there yet.
func existingParent(dir string) string {
	dir = filepath.Clean(dir)
	for {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

func formatSize(n uint64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MiB", n>>20)
}

// firstLine is the first non-empty line of a command's output, or its
// error when it printed nothing.
func firstLine(out string, err error) string {
	if line := platform.FirstLine(out); line != "" {
		return line
	}
	if err != nil {
		return err.Error()
	}
	return ""
}
