# KoeCode

KoeCode lets you work with coding agents on your own computer or server.
Start a session at your desk and pick it up on your phone. The files,
terminal and Git checkout stay on the computer running the agent.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/readme/mac-dark.png">
  <img src="assets/readme/mac-light.png" alt="KoeCode on a Mac: projects on the left and a coding agent fixing a slow recipe list in the terminal">
</picture>

## What you can do

| Feature | Example |
| --- | --- |
| Voice | Describe a change, listen to the reply and answer permission requests aloud. |
| Agents | Run sessions in parallel. Choose Claude Code, Codex, OpenCode or an ACP agent for each one. |
| Engines | With Pro, work with several engines at once. For example, follow a build on a server while reviewing a local change. |
| Plans | Ask agents to split a change into steps, implement it and review each other's work before you integrate the branch. Use plans in trusted projects because commands run without permission prompts. |
| Koe | Ask Koe to coordinate work across projects, follow selected sessions and bring decisions back to you. |

## Get started

1. Install Git and a coding agent such as Claude Code, Codex or OpenCode
   on the computer with your project. Sign in to the agent there.
2. Install KoeCode for macOS, Windows or Linux from the KoeCode website.
   Open a project folder, choose an agent and start a session.
3. For mobile access, get KoeCode from the App Store (iPhone, iPad and
   Apple Watch) or Google Play (Android). On the
   computer, open **Settings › Engines** and go to its engine (**This computer**
   on a Mac, **Engine of this computer** on Windows and Linux). Choose
   **Pair device** and scan the code with your phone or tablet.

Each desktop app includes an **engine** that runs your agents. To keep
sessions running on a server, [install the standalone engine](engine/README.md#install).
Apps use **KoeWire** to send requests and receive session updates. Paired
apps connect over mutual TLS. Only pair devices you trust to run commands
as your user.

## Build from source

Keep the whole checkout together. Install the Go version in
[engine/go.mod](engine/go.mod). Run each command inside the linked folder.

| Component | Requirements and command |
|---|---|
| [Engine](engine/) | Go · On Windows first run `go run ./tools/conpty` · `go build -o koecode ./cmd/koecode` |
| [Mac, iPhone, iPad and Watch](apple/) | Xcode 26.1+ · open `KoeCode.xcodeproj` and build the macOS or iOS scheme |
| [Android](android/) | JDK 17 and Android SDK 37 · `./gradlew :app:assembleDebug` |
| [Windows and Linux](desktop/) | Node 22+, Rust and Tauri prerequisites · `npm ci && scripts/build-engine.sh && npx tauri build --debug --no-bundle` in Bash |
| [KoeWire](protocol/) | Regenerate the clients with `(cd ../engine && go run ./cmd/koegen)` |
| [Shared resources](assets/) | App builds generate resources. Check the guide with `(cd guide && go run ./cmd/guide check)` |

KoeCode is open source under [GPLv3 or later](LICENSE). The KoeWire
schema and client packages and the signed formats use the MIT license. See [NOTICE](NOTICE),
[contributing](CONTRIBUTING.md) and [security reporting](SECURITY.md).

<!-- Test of the contributor agreement check. Not to be merged. -->
