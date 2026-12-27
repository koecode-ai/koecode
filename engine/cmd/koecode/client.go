// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// koecode client: the engine's own test client. It connects by
// the local socket (by default) or by TCP with mTLS to a paired engine
// (--engine), pairs, and drives sessions with non-interactive subcommands
// for scripts and tests (--json on all of them).
//
// Its texts are in English and not localized: it is a development tool.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/wire/koewire"
)

// Default deadlines of the client's subcommands.
const (
	clientTimeout     = 30 * time.Second
	clientWaitTimeout = 10 * time.Minute
)

type clientSub struct {
	name, args, summary string
	run                 func(cc *cliRun, args []string) int
}

func clientSubcommands() []clientSub {
	return []clientSub{
		{"pair", "<koecode://pair?...> | --host <host[:port]> --pin <pin>", "pair with an engine (link or PIN)", clientPair},
		{"engines", "", "list the paired engines", clientEngines},
		{"info", "[--debug]", "engine.info; --debug adds goroutines, memory, descriptors and child processes", clientInfo},
		{"sessions", "", "list the sessions", clientSessions},
		{"projects", "", "list the projects", clientProjects},
		{"project", "create <name> <path>", "create a project", clientProject},
		{"session", "create <project> [--name] [--cwd] [--permission-mode] [--provider] [--model] | show <session>", "create and start a session; show prints its provider, model and capabilities", clientSession},
		{"send", "<session> <text> [--wait]", "send a prompt; --wait prints the reply", clientSend},
		{"permission", "<session> allow|deny [--always]", "answer the open permission prompt", clientPermission},
		{"answer", "<session> <option>", "answer the open question (0-based option)", clientAnswer},
		{"cancel", "<session>", "interrupt the session's turn", cancelCall.run},
		{"close", "<session>", "stop the session's agent (it stays saved)", closeCall.run},
		{"restart", "<session>", "start the session's agent again, resuming its conversation", restartCall.run},
		{"clear", "<session>", "clear the agent's context (/clear): a new conversation in the same agent", clearCall.run},
		{"history", "<session> [--before <cursor>] [--after <cursor>] [--limit <n>]", "print a page of the session's chat (chat.history)", clientHistory},
		{"attach", "<session> [--terminal] | --watch [<session>]", "interactive: the session's chat and terminal; --watch follows the engine's events", clientAttach},
		{"devices", "", "list the paired devices", clientDevices},
		{"revoke", "<device id>", "revoke a paired device", clientRevoke},
		{"rpc", "<method> [<params as a JSON object>]", "call any KoeWire method; prints its result as JSON", clientRPC},
	}
}

// clientCommand is `koecode client <subcommand>`.
func clientCommand(env *cliEnv, args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		w := env.stdout
		code := 0
		if len(args) == 0 {
			w, code = env.stderr, 2
		}
		clientUsage(w)
		return code
	}
	for _, s := range clientSubcommands() {
		if s.name == args[0] {
			cc := &cliRun{env: env}
			return s.run(cc, args[1:])
		}
	}
	fmt.Fprintf(env.stderr, "unknown client command %q\n", args[0])
	clientUsage(env.stderr)
	return 2
}

func clientUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: koecode client <command> [arguments] [flags]")
	fmt.Fprintln(w, "\nCommands:")
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	for _, s := range clientSubcommands() {
		fmt.Fprintf(tw, "  %s %s\t%s\n", s.name, s.args, s.summary)
	}
	tw.Flush()
	fmt.Fprintln(w, "\nFlags of every command:")
	fmt.Fprintln(w, "  --engine <name|engine_id|host:port>  a paired engine over TCP+mTLS (default: the local socket)")
	fmt.Fprintln(w, "  --socket <path>, --data-dir <dir>    where the local engine's socket is")
	fmt.Fprintln(w, "  --config-dir <dir>                   the client's configuration (default koecode-client in the user's config dir, or $"+client.EnvConfigDir+")")
	fmt.Fprintln(w, "  --json                               print JSON on stdout")
	fmt.Fprintln(w, "  --timeout <duration>                 deadline of the command")
	fmt.Fprintln(w, "\nattach:")
	fmt.Fprintln(w, "  "+attachKeysHelp)
	fmt.Fprintln(w, "  --terminal starts in the agent's terminal, as a driver among several viewers. --json prints every")
	fmt.Fprintln(w, "  event as a JSON line. The connection comes back by itself and resyncs by seq and boot_id (after a")
	fmt.Fprintln(w, "  gap it reloads the session and its latest chat items); SIGUSR1 cuts it, to test that.")
}

// flags makes the subcommand's flag set with the common flags.
func (cc *cliRun) flags(name string) *flag.FlagSet {
	fs := newFlagSet(cc.env, "client "+name)
	cc.o.define(fs, clientFlagUsage)
	fs.BoolVar(&cc.o.json, "json", false, "print JSON on stdout")
	fs.StringVar(&cc.o.engine, "engine", "", "paired engine to use over TCP+mTLS: name, engine_id or host:port")
	fs.StringVar(&cc.o.configDir, "config-dir", "", "client's configuration directory")
	fs.StringVar(&cc.o.deviceName, "device-name", "", "name this client gives itself")
	fs.DurationVar(&cc.o.timeout, "timeout", 0, "deadline of the command")
	return fs
}

// parse reads flags anywhere among the arguments (parseArgs) and checks
// the argument count (max < 0: any).
func (cc *cliRun) parse(fs *flag.FlagSet, args []string, minArgs, maxArgs int) ([]string, bool) {
	pos, err := parseArgs(fs, args)
	if err != nil {
		return nil, false
	}
	if len(pos) < minArgs || (maxArgs >= 0 && len(pos) > maxArgs) {
		fmt.Fprintf(cc.env.stderr, "wrong arguments for `koecode %s`\n", fs.Name())
		for _, s := range clientSubcommands() {
			if "client "+s.name == fs.Name() {
				fmt.Fprintf(cc.env.stderr, "usage: koecode client %s %s\n", s.name, s.args)
			}
		}
		return nil, false
	}
	return pos, true
}

// output prints v as JSON with --json, or calls human.
func (cc *cliRun) output(v any, human func(w io.Writer)) int {
	if cc.o.json {
		enc := json.NewEncoder(cc.env.stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(v); err != nil {
			return cc.fail(err)
		}
		return 0
	}
	human(cc.env.stdout)
	return 0
}

// withSession resolves the session argument and runs fn with it.
func (cc *cliRun) withSession(def time.Duration, ref string, fn func(ctx context.Context, conn *client.Conn, s koewire.Session) int) int {
	return cc.withEngine(def, func(ctx context.Context, conn *client.Conn) int {
		s, err := conn.ResolveSession(ctx, ref)
		if err != nil {
			return cc.fail(err)
		}
		return fn(ctx, conn, s)
	})
}

func clientInfo(cc *cliRun, args []string) int {
	fs := cc.flags("info")
	debug := fs.Bool("debug", false, "add the engine's process figures: goroutines, resident memory, open descriptors, child processes")
	if _, ok := cc.parse(fs, args, 0, 0); !ok {
		return 2
	}
	return cc.withEngine(clientTimeout, func(ctx context.Context, conn *client.Conn) int {
		get := conn.Info
		if *debug {
			get = conn.InfoDebug
		}
		info, err := get(ctx)
		if err != nil {
			return cc.fail(err)
		}
		return cc.output(info, func(w io.Writer) {
			e := info.Engine
			fmt.Fprintf(w, "Engine: %s (engine_id %s)\n", e.EngineName, e.EngineID)
			fmt.Fprintf(w, "Kind: %s, %s %s\n", e.Kind, e.OS, e.Arch)
			fmt.Fprintf(w, "Version: %s\n", e.EngineVersion)
			fmt.Fprintf(w, "Protocol: %d (min %d)\n", conn.Auth.ProtocolVersion, conn.Auth.MinProtocolVersion)
			caps := make([]string, 0, len(info.Capabilities))
			for _, c := range info.Capabilities {
				caps = append(caps, string(c))
			}
			fmt.Fprintf(w, "Capabilities: %s\n", strings.Join(caps, ", "))
			if d := info.Debug; d != nil {
				fmt.Fprintf(w, "Goroutines: %d\n", d.Goroutines)
				fmt.Fprintf(w, "Resident memory: %.1f MiB (%d bytes)\n", float64(d.RssBytes)/(1<<20), d.RssBytes)
				fmt.Fprintf(w, "Open descriptors: %d\n", d.OpenFds)
				fmt.Fprintf(w, "Child processes: %d\n", d.ChildProcesses)
			}
			if conn.Addr == client.ViaTailcat {
				fmt.Fprintln(w, "Connected over Tailcat+mTLS")
			} else if conn.Addr != "" {
				fmt.Fprintf(w, "Connected over TCP+mTLS to %s\n", conn.Addr)
			} else {
				fmt.Fprintln(w, "Connected over the local socket")
			}
		})
	})
}
