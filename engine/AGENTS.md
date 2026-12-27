# Go engine

Read the root `AGENTS.md`, the relevant [engine architecture](docs/engine.md)
and [development guide](docs/development.md) before changing behavior.

From `engine/`, run `scripts/ci.sh --quick` for affected packages and documentation.
Run `scripts/ci.sh` for full CI including race, end-to-end, release and security checks.
Use `GOFLAGS=-trimpath` for manual `go test` runs. Keep tests independent of checkout paths.
Run `scripts/docs-check.sh` for documentation alone.
