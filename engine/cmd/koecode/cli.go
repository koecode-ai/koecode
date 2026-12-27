// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The plumbing the commands share: their flags and how they are read, the
// context a command runs in, where the local engine's data and socket are,
// and how a command connects to an engine and says what went wrong.
//
// Two families of commands talk to an engine: the administration commands
// (status, devices, pair, alerts, update), always on the local socket, and
// `koecode client`, on the local socket or over TCP+mTLS. Both run as a
// cliRun; admin picks the words the administration commands have always
// used for a missing engine and a refused caller.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/wire/koewire"
)

// localFlags are where the local engine's data and socket are: --data-dir
// and --socket.
type localFlags struct {
	dataDir string
	socket  string
}

// localUsage is how a command describes --data-dir and --socket.
type localUsage struct {
	dataDir, socket string
}

var (
	// engineFlagUsage: the engine's own and the administration commands'.
	engineFlagUsage = localUsage{
		dataDir: "engine data directory (overrides the default)",
		socket:  "path of the engine's local socket (on Windows, or the name of its pipe)",
	}
	// clientFlagUsage: koecode client's, which looks for an engine.
	clientFlagUsage = localUsage{
		dataDir: "engine's data directory (to find its local socket)",
		socket:  "engine's local socket (on Windows, a path or a pipe's name)",
	}
)

// newFlagSet is a command's flag set: errors and -help go to stderr, and
// the command returns instead of exiting.
func newFlagSet(env *cliEnv, name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(env.stderr)
	return fs
}

// define adds --data-dir and --socket to fs.
func (o *localFlags) define(fs *flag.FlagSet, u localUsage) {
	fs.StringVar(&o.dataDir, "data-dir", "", u.dataDir)
	fs.StringVar(&o.socket, "socket", "", u.socket)
}

// newLocalFlagSet is the flag set of a command of the local engine, with
// --data-dir and --socket.
func newLocalFlagSet(env *cliEnv, name string, o *localFlags) *flag.FlagSet {
	fs := newFlagSet(env, name)
	o.define(fs, engineFlagUsage)
	return fs
}

// parseArgs parses fs from args with flags anywhere among the positional
// arguments, which it returns in order. After a "--" everything is a
// positional argument.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var tail []string
	for i, a := range args {
		if a == "--" {
			args, tail = args[:i], args[i+1:]
			break
		}
	}
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
	return append(pos, tail...), nil
}

// noArgs reports whether fs was given no positional arguments, and says
// so when it was.
func noArgs(env *cliEnv, fs *flag.FlagSet) bool {
	if fs.NArg() > 0 {
		fmt.Fprintf(env.stderr, "unexpected arguments: %s\n", strings.Join(fs.Args(), " "))
		return false
	}
	return true
}

// subcommandUsage is the -help of a command with subcommands: its usage line,
// which names them, then its flags.
func subcommandUsage(fs *flag.FlagSet, usage string) func() {
	return func() {
		fmt.Fprintln(fs.Output(), usage)
		fs.PrintDefaults()
	}
}

// signalContext is a context ended by SIGINT/SIGTERM.
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
}

// failWith prints err as the command's error and returns 1.
func failWith(env *cliEnv, err error) int {
	fmt.Fprintf(env.stderr, "error: %v\n", err)
	return 1
}

// dataDirs are the engine's folders by --data-dir; with ensure they are
// made when missing.
func dataDirs(dataDir string, ensure bool) (platform.Dirs, error) {
	dirs, err := platform.DefaultDirs(dataDir)
	if err == nil && ensure {
		err = dirs.Ensure()
	}
	if err != nil {
		return dirs, fmt.Errorf("cannot determine the data directory: %v", err)
	}
	return dirs, nil
}

// localPaths are the engine's folders and its local socket by the flags.
func localPaths(o localFlags) (platform.Dirs, string, error) {
	dirs, err := dataDirs(o.dataDir, false)
	if err != nil {
		return dirs, "", err
	}
	sock, err := socketPath(o.socket, dirs)
	return dirs, sock, err
}

// socketPath is the local socket: --socket, or the default of the state
// directory (engine.sock there; on Windows, the named pipe of that path),
// as platform.LocalAddress decides. A path too long for a Unix socket (a
// long --data-dir) fails there with an error that says so.
func socketPath(flagValue string, dirs platform.Dirs) (string, error) {
	return platform.LocalAddress(flagValue, filepath.Join(dirs.State, SocketName))
}

// cliOptions are the flags of a command that talks to an engine. The
// administration commands have the local ones only.
type cliOptions struct {
	localFlags
	json       bool
	engine     string
	configDir  string
	deviceName string
	timeout    time.Duration
}

// cliRun is one run of a command that talks to an engine.
type cliRun struct {
	env *cliEnv
	o   cliOptions
	cfg *client.Config
	// admin: an administration command, with their words for a missing
	// engine and a refused caller.
	admin bool
	// sock is the local socket the run connected to.
	sock string
}

// adminRun is a run of an administration command.
func adminRun(env *cliEnv) *cliRun { return &cliRun{env: env, admin: true} }

// context is the command's context: ended by SIGINT/SIGTERM and by
// --timeout (def when not given; no deadline when def is 0).
func (r *cliRun) context(def time.Duration) (context.Context, context.CancelFunc) {
	ctx, stop := signalContext()
	d := r.o.timeout
	if d == 0 {
		d = def
	}
	if d <= 0 {
		return ctx, stop
	}
	tctx, cancel := context.WithTimeout(ctx, d)
	return tctx, func() { cancel(); stop() }
}

func (r *cliRun) config() (*client.Config, error) {
	if r.cfg == nil {
		cfg, err := client.OpenConfig(r.o.configDir)
		if err != nil {
			return nil, err
		}
		// The Tailcat dial uses this machine's relay map, as its engine's
		// forwards do.
		if dirs, err := dataDirs(r.o.dataDir, false); err == nil {
			if set, err := remote.ReadSettings(dirs.Config); err == nil {
				cfg.DERPMapURL = set.DERPMapURL
			}
		}
		r.cfg = cfg
	}
	return r.cfg, nil
}

// dialOptions are the client options the flags ask for: the local socket,
// or a paired engine (--engine).
func (r *cliRun) dialOptions() (client.Options, error) {
	o := client.Options{DeviceName: r.o.deviceName, AppVersion: version}
	if r.o.engine == "" {
		_, sock, err := localPaths(r.o.localFlags)
		o.Socket = sock
		return o, err
	}
	cfg, err := r.config()
	if err != nil {
		return o, err
	}
	e, err := cfg.FindEngine(r.o.engine)
	if err != nil {
		return o, err
	}
	cert, err := cfg.Identity(r.o.deviceName)
	if err != nil {
		return o, err
	}
	o.Engine, o.Certificate = &e, &cert
	if e.Tailcat != "" {
		// Paired with an engine that has remote access: through Tailcat
		// as well, with this client's stable node key.
		if o.NodeKey, err = cfg.NodeKey(); err != nil {
			return o, err
		}
		o.DERPMapURL = cfg.DERPMapURL
	}
	return o, nil
}

// connect opens the KoeWire connection the flags ask for, announcing caps.
func (r *cliRun) connect(ctx context.Context, caps ...koewire.Capability) (*client.Conn, error) {
	o, err := r.dialOptions()
	if err != nil {
		return nil, err
	}
	o.Capabilities = append(o.Capabilities, caps...)
	r.sock = o.Socket
	if !r.admin {
		return client.Dial(ctx, o)
	}
	// An administration command gives up on a socket that does not answer
	// within adminTimeout, even when its calls may take longer.
	dctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	conn, err := client.Dial(dctx, o)
	if err == nil {
		return conn, nil
	}
	if re, ok := errors.AsType[*client.RejectedError](err); ok {
		return nil, fmt.Errorf("the engine refused the connection: %s", re.Reason)
	}
	// client.Dial's own words around the cause are said here, with how to
	// start an engine.
	if cause := errors.Unwrap(err); cause != nil {
		err = cause
	}
	return nil, r.noEngine(err)
}

// noEngine is an administration command's error when there is no engine
// on the socket, or it went away.
func (r *cliRun) noEngine(cause error) error {
	return fmt.Errorf("no engine is running at %s (start it with «koecode serve»): %v", r.sock, cause)
}

// withEngine runs fn on a connection, with the command's
// deadline (def unless --timeout says otherwise), and closes it
// after.
func (r *cliRun) withEngine(def time.Duration, fn func(ctx context.Context, conn *client.Conn) int) int {
	ctx, cancel := r.context(def)
	defer cancel()
	conn, err := r.connect(ctx)
	if err != nil {
		return r.fail(err)
	}
	defer conn.Close()
	return fn(ctx, conn)
}

// fail prints err as the command's error and returns 1.
func (r *cliRun) fail(err error) int {
	return failWith(r.env, errors.New(r.errorText(err)))
}

// errorText is the text of an error of a command that talks to an engine.
// On the local socket the engine refuses the client methods only to a
// process of one of its own sessions (the session role).
func (r *cliRun) errorText(err error) string {
	re, ok := errors.AsType[*koewire.RPCError](err)
	switch {
	case ok && re.Code == koewire.RPCErrorCodeUnauthorized && r.o.engine == "" && r.admin:
		return "the engine does not accept a process of its own sessions as a client"
	case ok && re.Code == koewire.RPCErrorCodeUnauthorized && r.o.engine == "":
		return rpcErrorText(re) + "; the engine refuses clients started inside one of its sessions (session_process)"
	}
	// The administration commands have no --timeout to raise.
	return errorText(err, !r.admin)
}

// errorText is the text of an error talking to an engine: an error the
// engine answered as its answer and, with timeoutHint, a deadline with how
// to raise it.
func errorText(err error, timeoutHint bool) string {
	if re, ok := errors.AsType[*koewire.RPCError](err); ok {
		return rpcErrorText(re)
	}
	if timeoutHint && errors.Is(err, context.DeadlineExceeded) {
		return err.Error() + " (raise it with --timeout)"
	}
	return err.Error()
}

// rpcErrorText is an error the engine answered with: its code and the
// reason a person reads (detail) when it has one, else its message.
func rpcErrorText(re *koewire.RPCError) string {
	why := re.Message
	if re.Detail != nil && re.Detail.Text != "" {
		why = re.Detail.Text
	}
	return "the engine answered " + string(re.Code) + ": " + why
}
