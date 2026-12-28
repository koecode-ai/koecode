# KoeCode engine

The KoeCode engine (`koecode`) runs AI coding agents (Claude Code, OpenCode
and Codex) on a machine of yours and lets you drive them from anywhere. It is
a headless process on Linux, macOS or Windows. Each desktop app includes
an engine. Mobile apps pair with an engine to use the same sessions.
See [KoeWire](../protocol/) for the protocol and [the engine design](docs/engine.md)
for the security model.

## Requirements

- **Linux** on x86_64 or arm64 (a Raspberry Pi 4/5 with a 64-bit system
  works), **macOS** on Apple silicon or Intel, or **Windows**. The Linux binary is static:
  it needs no glibc and no packages.
- `git`.
- At least one agent CLI, installed and logged in on that machine:
  [Claude Code](https://docs.anthropic.com/en/docs/claude-code) (`claude`,
  for example with `claude setup-token` on a box without a browser),
  [OpenCode](https://opencode.ai) (`opencode`) or
  [Codex](https://github.com/openai/codex) (`codex`, 0.175.0 or newer).
- `curl` or `wget`, and `sha256sum` or `shasum`, for the installer.

Paired devices reach the engine from any network through its own remote
access: there is nothing else to install or open (see
[Pair a client](#pair-a-client)).

The engine runs as your user and never as root. Several people on one Linux
machine each run their own engine on their own port.

## Install

On Windows, run `powershell -NoProfile -File .\packaging\install.ps1`
from this directory with Git for Windows installed.

On Linux (OpenSSL 3 required) or macOS, run one command as your user:

```sh
curl -fsSL https://get.koecode.ai/install.sh | sh
```

The installer:

1. detects the system and the architecture (Linux amd64 or arm64, macOS);
2. downloads the signed release manifest and the binary, and checks the
   binary's SHA-256 and size against the manifest. It verifies the
   manifest's Ed25519 signature with OpenSSL 3 (Homebrew's too). On a Mac
   the binary must also carry KoeCode's Developer ID signature, checked
   with `codesign`; it stands in for the manifest's signature when the Mac
   only has its own LibreSSL, which cannot verify Ed25519. On Linux without
   OpenSSL 3 the installer stops and installs nothing; `--allow-unverified`
   installs anyway, checking only the SHA-256 and size;
3. puts `koecode` in `~/.local/bin`;
4. runs `koecode doctor`, which checks the machine (git, the agent CLIs and
   their login, the TCP port, the clock, the disk);
5. runs `koecode service install`, so the engine runs as a service of your
   user (below);
6. runs `koecode pair`, which shows a QR code to pair your iPhone.

Options go after `sh -s --`:

```sh
curl -fsSL https://get.koecode.ai/install.sh | sh -s -- --no-pair         # no pairing at the end
curl -fsSL https://get.koecode.ai/install.sh | sh -s -- --no-service      # the binary only
curl -fsSL https://get.koecode.ai/install.sh | sh -s -- --listen :18765   # another TCP port
```

If `~/.local/bin` is not on your `PATH`, the installer says so; add it in
your shell's profile.

You can check the machine again at any time:

```sh
koecode doctor
```

It prints one line per check, in under 10 seconds: not running as root
(on Windows, whether it is elevated, which is no fault), `git`, `claude`, `opencode` and `codex` each
with its login (at least one must be ready), the TCP port (free, or used
by this engine), the clock against get.koecode.ai, the free disk space
and, as information, the service's state. It exits with 1 only when a
check fails; warnings do not change the exit code.

## The service

`koecode service install` (the installer runs it for you) keeps the engine
running in the background, with no one logged in:

- **Linux:** a systemd user unit, `~/.config/systemd/user/koecode.service`,
  enabled and started, plus `loginctl enable-linger` so it runs without a
  login session and starts with the machine. When polkit does not let your
  user enable linger, the command prints the one to run as root
  (`sudo loginctl enable-linger <user>`).
- **macOS without the KoeCode app** (a Mac mini, for example): a
  LaunchAgent, `~/Library/LaunchAgents/ai.koecode.standalone.plist`. On a
  Mac with the app, use the app: it carries and runs its own engine.
- **The KoeCode desktop app on Linux** installs the engine it carries as
  the same user unit, with
  `koecode service install --embedded --exe /absolute/path/to/koecode`. The
  unit runs `serve --embedded` from that binary, with `--listen <host:port>`
  only when the app gives another address than the engine's default
  (`:8765`). It restarts the engine only when it fails, so quitting the
  app with its sessions leaves the engine stopped, and it does not touch
  linger: the engine stops with your last login session. Running the same
  command again with the same unit and the engine running does not restart
  it, so your sessions go on. It replaces a headless engine's unit, and
  says so; `koecode service install` without `--embedded` refuses to
  replace the app's unit until you remove it with
  `koecode service uninstall`, which removes either. `--exe` must be an
  absolute path to an executable file; nothing is written otherwise. On
  macOS `--embedded` fails: the Mac app starts its own engine. On Windows
  the same command writes the user's scheduled task, which runs the
  engine the same way.

```sh
koecode status                      # the engine's state, sessions and devices
systemctl --user status koecode     # Linux: the unit
journalctl --user -u koecode        # Linux: what systemd saw
systemctl --user restart koecode    # Linux: restart it
koecode service uninstall           # stop it and remove the service
```

`koecode service install --listen host:port` moves the engine to another TCP
address; running it again replaces the service. `koecode service uninstall`
keeps the engine's data and leaves linger as it was. To remove everything,
uninstall the service, then delete `~/.local/bin/koecode` and the data
folders listed under [Data and security](#data-and-security). On Windows,
after uninstalling the standalone service, delete its installation directory
`%LOCALAPPDATA%\KoeCode\bin` including the ConPTY subdirectories.

Stopping the engine stops the agents of its sessions. The sessions stay
registered and resume their conversations when they are started again.

## Pair a client

A client must pair once with each engine. On the engine's machine, open a
pairing window (the installer already opened one):

```sh
koecode pair
```

It prints a QR code and the `koecode://pair?…` link it encodes, and a
6-digit PIN while the engine is open to the local network (below). The
window lasts 5 minutes and closes after 5 wrong attempts. Then:

- **iPhone or iPad:** scan the QR code with the KoeCode app. With
  connections from the local network on, a device on the same network can
  pair with the PIN instead: give the app the machine's address and the PIN.
- **Another machine:** paste the link, or give the host and the PIN, to
  `koecode client pair` (below).

The engine and its clients use mutual TLS: each side has its own key, the
link pins the engine's key, and each client's certificate is pinned when it
pairs. List and revoke paired clients on the engine:

```sh
koecode devices list
koecode devices revoke <id>
```

**Remote access and the local network.** Paired devices reach the engine
through its remote access, from any network, with no port to open on your
router (`koecode remote status`). The engine opens no network port of its
own until you turn on connections from the local network:

```sh
koecode local-network on       # or off; status says where the port stands
```

Then it listens on TCP port 8765, a device on the same network can pair
with the PIN and connect directly, and the pairing link carries the
machine's addresses and names. Do not expose port 8765 to the internet.

## Clients

- **The KoeCode apps.** The iPhone, iPad and Android apps pair with any engine and
  drive its sessions: chat, permissions, terminals, plans. The Mac app runs
  its own engine and shows engines on other machines too.
- **The desktop apps** (the Mac app, and the KoeCode app for Linux and
  Windows) carry their own engine and start it as `koecode serve
  --embedded`, with `--listen <host:port>` only to move its address. With
  `--embedded` the engine leaves its updates to the app. Off macOS it
  serves its own identity from the start, as a headless engine does, on
  `--listen` or the default address (`:8765`), and `--handover-listen` is
  refused. On macOS, `serve --embedded` without `--listen` waits for the
  Mac app to hand over its identity before it opens its port. Either way
  the port opens only while connections from the local network are on.
  On its local socket the Mac app is told by its code signature. The Linux
  app declares itself with the header `Koe-Client: desktop_app` and gets the
  `desktop_app` role: what a local `cli` may do, plus quitting the engine
  and changing what Koe may decide. Its messages count as the user's own
  only when the engine runs with delegated cgroups, as its systemd unit
  does ([`docs/security.md`](docs/security.md#local-clients)).
- **`koecode client`**, built into the binary, is a command-line client: it
  pairs, lists, creates sessions, sends prompts, answers permissions,
  follows a session live and attaches to its terminal. On a second machine:

  ```sh
  koecode client pair 'koecode://pair?…'              # or: --host <host>:8765 --pin <PIN>
  koecode client engines                              # the engines it paired with
  koecode client --engine <name> project create demo ~/src/demo
  koecode client --engine <name> session create demo --name fix-tests
  koecode client --engine <name> send fix-tests "Run the tests and fix the first failure" --wait
  koecode client --engine <name> permission fix-tests allow
  koecode client --engine <name> attach fix-tests     # interactive chat and terminal
  ```

  `koecode client --help` lists every command. The complete guide is in
  [docs/development.md](docs/development.md#drive-it-with-koecode-client).
- **Your own client.** The protocol is defined by a schema (AsyncAPI and
  JSON Schema) under the MIT license, with a reference page for every
  message and method and generated code for Swift, Kotlin and TypeScript (MIT too) and
  for Go (inside the engine, GPLv3). Start with
  [docs/protocol.md](docs/protocol.md): which protocol to speak (KoeWire), how a
  client connects and pairs, and where the reference of each message is.

## Updates

An engine you installed with the script updates itself from
get.koecode.ai:

- **Signed:** each release has a manifest signed with an Ed25519 key whose
  public half is built into the binary, with a second, offline key to
  replace it if it is ever lost or stolen. The engine checks the signature,
  the size and the SHA-256 before it touches anything. Run `koecode update --check`
  to check availability for your build.
- **Only when idle:** the engine checks every 6 hours and applies a newer
  version once no turn, permission or plan is under way. It never cuts a
  turn.
- **Rollback:** the new version must start properly and confirm. A start
  that makes no progress for 60 seconds, or fails 3 times, brings the
  previous binary back by itself. The periodic checks then hold that version
  back for a day, doubling with each rollback in a row up to a week.

```sh
koecode update --check                    # the installed version and the latest
koecode update                            # apply a newer version now
koecode update --now                      # engine busy: apply even mid-turn
```

The engine inside a desktop app (`serve --embedded`, or the binary in the
Mac app's bundle) is updated by the app: with Sparkle on the Mac, with the
app's own updater on Linux. The details are in
[docs/updates.md](docs/updates.md).

## Alerts on every device

When something needs you (a session asks for a permission, has a question
or is blocked, a plan needs you, Koe escalates a decision to you), the
engine alerts every device of yours at once: the connected apps over their
connection, and every phone, locked or not, through **KoeCode's push
relay**, which hands the alert to APNs (iPhone, iPad) or FCM (Android). The
alert is withdrawn everywhere once it is settled. Four switches apply on every device.
Waiting events, finished plans and messages from Koe start on. Alerts for
session replies start off. Questions from Koe always reach you. The engine encrypts each
alert to the phone's own keys: the relay never sees what it says. There is
nothing to set up: open the KoeCode app on the phone, connected to the
engine, with notifications allowed.

```sh
koecode alerts status           # the switches and each paired device's registration
koecode alerts test             # send a test alert
```

An engine built without the relay's address (`internal/pushrelay/config.go`, which takes it from the shared
module `koecode.ai/signed`)
sends no pushes: its devices get alerts only while they are connected. The
guide is [docs/alerts.md](docs/alerts.md).

## Data and security

- **Where the data lives:**
  - Linux: `~/.config/koecode` (settings and keys) and `~/.local/state/koecode`
    (sessions, logs; the engine's log is `logs/engine.log`), or
    `$XDG_CONFIG_HOME/koecode` and `$XDG_STATE_HOME/koecode`;
  - macOS: `~/Library/Application Support/KoeCode/engine`.
  Folders are `0700` and keys `0600`.
- **Network:** TLS 1.3 only, with mutual authentication and a certificate
  pinned per client. A revoked client is disconnected at once.
- **Local socket:** commands such as `koecode status` talk to the engine
  over a Unix socket that only your user can open. A process started by one
  of the engine's own agents is refused there, so an agent cannot drive the
  engine or open pairing.
- **Agents run as you**, with your files and tools, as they would in your
  terminal. On Linux, under the systemd service, each session's processes
  live in their own cgroup, and closing a session kills what it left behind.
- **Updates** carry only the version, system and architecture in their
  requests: nothing that identifies you or your machine.

[Engine security](docs/security.md) has the trust boundaries and their tests.

## Build from source

You need the Go version in [go.mod](go.mod) (and, on macOS, the Xcode command
line tools) and a full checkout: the engine uses modules of its sibling
`assets/` folder. From `engine/`, run `go run ./tools/conpty` first on
Windows to prepare the [terminal runtime](docs/engine.md#windows-terminals).
Then run:

```sh
go build -o koecode ./cmd/koecode     # a binary for this machine
go test -race ./...                   # the tests
scripts/ci.sh                         # the whole CI, as on GitHub
scripts/ci.sh --quick                 # only what your change reaches
```

[docs/development.md](docs/development.md) covers the release builds, the
test client, the end-to-end tests, the CI, the installer's and the
publication's tests and how releases are published.

## License

- **The engine** (this folder) is free
  software under the GNU General Public License, version 3 or later: see
  [LICENSE](LICENSE). That includes all of its Go code, also the Go packages
  generated from the schema (`internal/wire/koewire`).
- **The protocol schema, its documentation and the client packages generated
  from it** (`../protocol/schema/`, and the Swift, Kotlin and TypeScript packages under
  `../protocol/clients/`, each with its own `LICENSE`) are under the MIT license: see
  [../protocol/schema/LICENSE](../protocol/schema/LICENSE) and [../protocol/clients/LICENSE](../protocol/clients/LICENSE).
  Any client, open or closed, can use them.
- **Third-party code**: the binary links Go modules and the Go standard
  library under permissive licences, listed with their texts in
  [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES)
  (`scripts/third-party-licenses.sh` regenerates it). The Codex provider's
  types are generated from OpenAI's Apache-2.0 schema, kept with its licence
  and notice in
  [internal/provider/codex/protocol/schema](internal/provider/codex/protocol/schema/),
  and the ACP provider's from the Agent Client Protocol's Apache-2.0 v1
  schema, in
  [internal/provider/acp/protocol/schema](internal/provider/acp/protocol/schema/).

Every Go, shell, Swift, Kotlin and TypeScript file names its licence in an
`SPDX-License-Identifier` line (`scripts/ci.sh` checks it).
