// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command koecode is the KoeCode engine binary. One binary, several roles:
// serve, pair, status, doctor, devices, remote, alerts, pro, mcp,
// update, service, run, client and version, and the commands the programs
// the engine launches run of it (selfcmd: statusline, hook, attach-agent).
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/selfcmd"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire"
)

// version is set at build time with -ldflags "-X main.version=…".
var version = "dev"

// Only engines packaged with an app receive a build number.
var appBuild string

func engineBuild() *int64 {
	n, err := strconv.ParseInt(appBuild, 10, 64)
	if err != nil || n <= 0 {
		return nil
	}
	return &n
}

// command is one subcommand of the binary.
type command struct {
	name    string
	summary string
	// run executes the command.
	run func(env *cliEnv, args []string) int
}

// cliEnv is what a command needs from the process, so tests can run
// commands without touching the real terminal.
type cliEnv struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	// hooks replace what the commands take from the machine; only tests
	// set them.
	hooks cliHooks
	// relays is the relay map of the engine's remote access when the user
	// names none: KoeCode's, which main gives. A test's cliEnv has none,
	// so its engine reaches a relay only through what the test brings
	// (serveHooks.tailcatRegion, --tailcat-derp, --tailcat-derp-map) and
	// otherwise fails to start remote access (tailcatnet.ErrNoRelayMap).
	relays tailcatnet.RelayMap
}

// cliHooks are the tests' replacements of what the commands take from the
// machine, one field per command; nil is the machine's own.
type cliHooks struct {
	serve   *serveHooks
	run     *runHooks
	service *serviceHooks
	doctor  *doctorHooks
	update  *updateCmdHooks
}

// serveHooks is what serve runs with: the tests', or none, then the
// build's own (e2eServeHooks, testAppServeHooks).
func (env *cliEnv) serveHooks() serveHooks {
	var h serveHooks
	if env.hooks.serve != nil {
		h = *env.hooks.serve
	}
	e2eServeHooks(&h)
	testAppServeHooks(&h)
	return h
}

// runHooks is what run runs with: the tests', or none.
func (env *cliEnv) runHooks() runHooks {
	if env.hooks.run != nil {
		return *env.hooks.run
	}
	return runHooks{}
}

// serviceHooks is what service and doctor take from the machine.
func (env *cliEnv) serviceHooks() serviceHooks {
	if env.hooks.service != nil {
		return *env.hooks.service
	}
	return machineServiceHooks()
}

// doctorHooks is what doctor takes from the machine.
func (env *cliEnv) doctorHooks() doctorHooks {
	if env.hooks.doctor != nil {
		return *env.hooks.doctor
	}
	return machineDoctorHooks()
}

func commands() []command {
	return append([]command{
		{name: "serve", summary: "Run the engine", run: serveCommand},
		{name: "pair", summary: "Open the pairing window", run: pairCommand},
		{name: "status", summary: "Show the engine's state", run: statusCommand},
		{name: "doctor", summary: "Check the prerequisites", run: doctorCommand},
		{name: "devices", summary: "List or revoke paired devices", run: devicesCommand},
		{name: "remote", summary: "Remote access: status, on, off, relay, rotate the address", run: remoteCommand},
		{name: "local-network", summary: "Connections from the local network: status, on, off, address", run: localNetworkCommand},
		{name: "alerts", summary: "Check and test the alerts to your devices", run: alertsCommand},
		{name: "mcp", summary: "MCP server launched by the agent", run: mcpCommand},
		{name: "update", summary: "Check for and apply updates", run: updateCommand},
		{name: "service", summary: "Install, uninstall or inspect the service", run: serviceCommand},
		{name: "run", summary: "Debug: one session in this terminal", run: runCommand},
		{name: "client", summary: "Command-line client of an engine", run: clientCommand},
		{name: "version", summary: "Show the version", run: versionCommand},
	}, selfCommands()...)
}

// selfCommands are the commands the programs the engine launches run of
// its binary (selfcmd), with the command's streams.
func selfCommands() []command {
	var out []command
	for _, c := range selfcmd.Commands() {
		out = append(out, command{name: c.Name, summary: c.Summary, run: func(env *cliEnv, args []string) int {
			return c.Run(args, selfcmd.Stdio{In: env.stdin, Out: env.stdout, Err: env.stderr})
		}})
	}
	return out
}

func main() { runMain(true) }

func runMain(production bool) {
	env := &cliEnv{stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr}
	if production {
		env.relays = tailcatnet.KoeCodeRelays()
		env.hooks.serve = &serveHooks{nativeDiscovery: true}
	}
	os.Exit(dispatch(env, os.Args[1:]))
}

// dispatch runs the subcommand named by args[0] and returns the exit code.
func dispatch(env *cliEnv, args []string) int {
	if len(args) == 0 {
		usage(env.stderr)
		return 2
	}
	// Private installer operations, also used to validate a staged engine
	// before replacing the one already installed.
	if runtime.GOOS == "windows" && len(args) == 1 {
		switch args[0] {
		case "--prepare-conpty":
			if _, err := platform.ConsoleRuntime(); err != nil {
				fmt.Fprintln(env.stderr, err)
				return 1
			}
			return 0
		case "--remove-conpty":
			if err := platform.RemoveConsoleRuntime(); err != nil {
				fmt.Fprintln(env.stderr, err)
				return 1
			}
			return 0
		}
	}
	name := args[0]
	switch name {
	case "help", "-h", "--help":
		usage(env.stdout)
		return 0
	case "-v", "--version":
		name = "version"
	}
	for _, c := range commands() {
		if c.name != name {
			continue
		}
		return c.run(env, args[1:])
	}
	fmt.Fprintf(env.stderr, "unknown command: %s\n", name)
	usage(env.stderr)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "Usage: koecode <command> [options]\n\nCommands:")
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-10s %s\n", c.name, c.summary)
	}
	fmt.Fprintf(w, "  %-10s %s\n", "help", "Show this help")
}

// versionCommand is `koecode version`: the binary's version, the protocol
// the engine speaks and the engine_id of this machine's engine when it has
// one.
func versionCommand(env *cliEnv, args []string) int {
	var o localFlags
	fs := newLocalFlagSet(env, "version", &o)
	asJSON := fs.Bool("json", false, "Report binary version and optional app build without reading user data")
	if fs.Parse(args) != nil || !noArgs(env, fs) {
		return 2
	}
	if *asJSON {
		if err := json.NewEncoder(env.stdout).Encode(struct {
			Version string `json:"version"`
			OS      string `json:"os"`
			Arch    string `json:"arch"`
			Build   *int64 `json:"build,omitempty"`
		}{version, runtime.GOOS, runtime.GOARCH, engineBuild()}); err != nil {
			return failWith(env, err)
		}
		return 0
	}
	fmt.Fprintf(env.stdout, "koecode %s (%s/%s, protocol %d (min %d))\n", version, runtime.GOOS, runtime.GOARCH, koewire.ProtocolVersion, koewire.MinProtocolVersion)
	dirs, err := dataDirs(o.dataDir, false)
	if err != nil {
		return failWith(env, err)
	}
	id, err := identity.ReadEngineID(dirs.Config)
	switch {
	case err == nil:
		fmt.Fprintf(env.stdout, "engine_id %s\n", id)
	case errors.Is(err, os.ErrNotExist):
		fmt.Fprintln(env.stdout, "engine_id: none yet (made the first time «koecode serve» starts)")
	default:
		return failWith(env, err)
	}
	return 0
}
