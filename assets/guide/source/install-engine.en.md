Use the standalone engine to work on a computer without a desktop app. If you already use KoeCode on that computer, its app includes the engine.

## Prepare the server

Sign in as the user who owns your projects. On Linux you need a 64-bit x86 or ARM system with systemd, OpenSSL 3, curl and sha256sum. You can also use a Mac without the app.

Install Git and [a coding agent](koe-guide:agents). Sign in to the agent and run it once in the same terminal.

## Install

Run `curl -fsSL --proto-default https get.koecode.ai/install.sh | sh` as your regular user.

The installer puts the engine in `~/.local/bin`, checks the computer and starts a user service. If the shell cannot find koecode, add that directory to your PATH.

On Linux, if the installer says the service will stop when you log out, ask the administrator to enable lingering for your user.

## Connect

Scan the QR code with the app on your [phone or tablet](koe-guide:devices). Keep the code private. A paired device can run commands as your user.

Run `koecode pair` for a new code. If you cannot connect, run `koecode doctor` on the server and check the service and the agent login.
