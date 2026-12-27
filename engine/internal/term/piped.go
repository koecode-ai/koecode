// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"io"
	"os"
	"os/exec"

	"koecode.ai/engine/internal/platform"
)

// Piped is a program running without a terminal, in a session and process
// group of its own (pgid == sid == pid), its stdin /dev/null (or a pipe the
// caller writes, Spec.Stdin) and its stdout and stderr pipes the caller
// reads until EOF: a headless agent (`claude -p`), an agent's server spoken
// to over stdio (`codex app-server`). Ending it signals its group, its
// session and the groups of its descendants that left them: SIGTERM, then
// SIGKILL after the grace period. When the leader exits by itself, whatever
// is left of its group and session gets the same. It is reaped by Piped
// itself.
type Piped struct {
	leader

	stdout, stderr *os.File
	// stdin is the write end of the program's stdin (Spec.Stdin), nil
	// otherwise.
	stdin *os.File
}

// StartPiped runs spec (Path, Args, Dir, Env, Grace, Label, Cgroup, Stdin,
// Started;
// the rest is ignored) with pipes. Env is used as given (os.Environ() when
// nil): no terminal variables. rec, when not nil, records the group before
// the program runs.
func StartPiped(spec Spec, rec Recorder) (*Piped, error) {
	if spec.Grace <= 0 {
		spec.Grace = DefaultGrace
	}
	spec.guard()
	if err := prepareSpec(&spec); err != nil {
		return nil, err
	}
	p, cmd, err := startPiped(spec, spec.Cgroup, rec)
	if err != nil && spec.Cgroup != "" {
		p, cmd, err = startPiped(spec, "", rec)
	}
	if err != nil {
		return nil, err
	}
	if spec.Started != nil {
		spec.Started(p.root.Pid())
	}
	p.leader = newLeader(p.root, spec, rec, true)
	go p.wait(cmd)
	return p, nil
}

func startPiped(spec Spec, cgroup string, rec Recorder) (*Piped, *exec.Cmd, error) {
	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	// Files, not cmd.StdoutPipe: Wait closes those once the leader exits,
	// and the caller must read until EOF, which a descendant holding the
	// write end may delay.
	outR, outW, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		return nil, nil, err
	}
	var inR, inW *os.File
	if spec.Stdin {
		if inR, inW, err = os.Pipe(); err != nil {
			outR.Close()
			outW.Close()
			errR.Close()
			errW.Close()
			return nil, nil, err
		}
		cmd.Stdin = inR
	}
	cmd.Stdout, cmd.Stderr = outW, errW
	tree, err := platform.StartTree(cmd, platform.TreeSpec{Cgroup: cgroup, Admit: admit(rec, spec.Label)}, nil)
	outW.Close()
	errW.Close()
	if inR != nil {
		inR.Close()
	}
	if err != nil {
		outR.Close()
		errR.Close()
		if inW != nil {
			inW.Close()
		}
		return nil, nil, err
	}
	return &Piped{
		leader: leader{tree: tree, root: tree},
		stdout: outR,
		stderr: errR,
		stdin:  inW,
	}, cmd, nil
}

// Stdout is the read end of the program's stdout. The caller reads it until
// EOF (or closes it to stop reading) and closes it.
func (p *Piped) Stdout() io.ReadCloser { return p.stdout }

// Stderr is the read end of the program's stderr, as Stdout.
func (p *Piped) Stderr() io.ReadCloser { return p.stderr }

// Stdin is the write end of the program's stdin when the spec asked for it
// (Spec.Stdin), nil otherwise. The caller writes it and closes it (an EOF
// for the program); Close closes it too.
func (p *Piped) Stdin() io.WriteCloser {
	if p.stdin == nil {
		return nil
	}
	return p.stdin
}

// Closed reports whether Close or Kill was called: the program was ended,
// not gone by itself.
func (p *Piped) Closed() bool { return p.closing.Load() }

// Close ends the program and what it started: SIGTERM to its group, its
// session and the groups (and sessions) of its descendants that left them,
// SIGKILL to them after the grace period. It returns once the group is
// gone. It is safe to call more than once and after the program exited.
// Its stdin closes only once Close is recorded and the descendants are
// found: a program that ends on its stdin's EOF (codex app-server) would
// otherwise leave the ones in a session of their own reparented to init,
// out of reach, and its exit would look like one of its own (Closed).
//
// It returns the ending's error: trees still there after SIGKILL
// (platform.SurvivorsError), also when the program had exited by itself
// and its group was ended then.
func (p *Piped) Close() error {
	p.end(false)
	return p.closeErr
}

// Kill ends the program now: it is marked closed (Closed), the
// descendants that left its group are found, and the program itself gets
// SIGKILL as the first signal, before its stdin closes; the rest of its
// tree and the detached ones end as with Close. A program that still ran
// therefore exits with the status «killed by SIGKILL» (ExitCode is
// -SIGKILL), which it cannot catch or turn into another; one that was
// already exiting keeps its own. It returns once the group is gone, and
// does nothing after Close or another Kill (their first call decides).
func (p *Piped) Kill() { p.end(true) }

func (p *Piped) end(killFirst bool) {
	p.closeOnce.Do(func() {
		p.closeErr = p.stop(true, killFirst, func() {
			if p.stdin != nil {
				_ = p.stdin.Close()
			}
		})
	})
}
