// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strconv"

	"koecode.ai/engine/internal/provider"
)

// What every plan agent is told about working alone and about who looks at
// its work after it, in one place for every role. A plan agent runs
// unattended, so nobody can answer it during its run: it decides and
// writes its decisions down. Its work is still reviewed, and each role
// names only the reviews that do look at its own work.

// oversight is the paragraph that opens a plan agent's rules: decisions go
// in notes (where this role writes them down), and reviewers says who
// reviews its work.
func oversight(notes, reviewers string) string {
	return "You work unattended: nobody can answer you during the run, so do not stop to ask. Decide as a competent " +
		"engineer would, and note each decision and why in " + notes + ". Your work will be reviewed: " + reviewers
}

// ownCopyRule keeps an agent in its working copy, which its prompt calls
// copy («worktree», «working copy»).
func ownCopyRule(copy string) string {
	return "Work only in your " + copy + ", on the branch that is already checked out there. Never switch " +
		"branches, push, rebase or rewrite history, and never modify the user's own checkout of the " +
		"repository (you may read it)."
}

// conventionsRule points an agent to the project's conventions, in the
// instruction files of its kind of agent.
func conventionsRule(instructions string) string {
	return "Follow the project's conventions (its " + instructionFiles(instructions) + " files and the project context)."
}

// foregroundRule: a plan agent's session ends when it stops.
const foregroundRule = "Run every command in the foreground and wait for its result: never start background tasks or " +
	"end your turn waiting for a notification. This session ends the moment you stop, and nothing will " +
	"wake you up again."

// timeLimitText is an agent's time limit in its brief: the Bash tool stops
// a command after 2 min unless given a longer timeout.
func timeLimitText(minutes int) string {
	return "Time limit: " + strconv.Itoa(minutes) + " min for this whole session. Long commands (builds, remote steps) " +
		"need the Bash tool's `timeout` parameter (in ms; its default is 2 min), up to the time you have left."
}

// diskRule is where a plan agent that builds or checks leaves what it
// builds: the engine gives the folders
// (buildenv.go) and names no build tool; how the project builds is its
// own instructions'.
const diskRule = "Your build folder is $KOECODE_BUILD_DIR. The next steps in this worktree use it too, so builds stay " +
	"incremental, and it is removed with the plan. $TMPDIR is yours alone and is removed when you end. Build and " +
	"test the way the project's instructions say. Whatever a tool would write outside the worktree in a folder " +
	"named after the worktree's path, send it to $KOECODE_BUILD_DIR with that tool's own option. Do not create " +
	"folders anywhere else, and do not move the user's shared caches."

// checkLevels are the project's two levels of checks, in one place; each
// agent's rules say which one it runs: whoever judges the whole runs the
// full check once and the agents that build run the quick one, so a retry
// does not pay the full check twice. The levels are the project's (its
// instructions and scripts say what each runs); the engine names none of
// its tools, as diskRule.
const checkLevels = "The project's instructions may define two levels of checks: a quick one, for what the change reaches, " +
	"and a full one."

// instructionFile is the agent's instruction file; "" is CLAUDE.md, the
// default agent's.
func instructionFile(name string) string {
	if name == "" {
		return provider.DefaultAgentInstructionFile
	}
	return name
}

// instructionFiles names the instruction files an agent follows: its own
// and, for an agent other than Claude Code, CLAUDE.md, which may be the
// only one a repo has.
func instructionFiles(name string) string {
	name = instructionFile(name)
	if name == provider.DefaultAgentInstructionFile {
		return name
	}
	return name + " (or " + provider.DefaultAgentInstructionFile + ", which may be the only one a repo has)"
}
