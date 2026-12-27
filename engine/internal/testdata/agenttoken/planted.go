// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package planted breaks the agent token rule on purpose, for the test
// that proves the rule's check fails (TestAgentTokenRuleCatchesPlantedReads).
// It is only parsed, never built. Every line that breaks the rule carries
// a want mark in a comment; the others must pass.
package planted

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	// The test walks this folder as the module's root.
	"koecode.ai/engine/names"
)

const tokenName = "CLAUDE_CODE_OAUTH_TOKEN"

const codexDir = ".codex"

const geminiCreds = "oauth_creds.json" // want: Gemini CLI's credentials, named in a constant

func codexAuth(home string) ([]byte, error) {
	return os.ReadFile(filepath.Join(home, codexDir, "auth.json")) // want: Codex's auth.json
}

func codexAuthWhole(home string) ([]byte, error) {
	return os.ReadFile(home + "/.codex/auth.json") // want: Codex's auth.json in one literal
}

func claudeKeychain() ([]byte, error) {
	return exec.Command("security", "find-generic-password", "-s", "Claude Code-credentials", "-w").Output() // want: Claude Code's keychain item
}

func claudeFile(home string) ([]byte, error) {
	return os.ReadFile(filepath.Join(home, ".claude", ".credentials.json")) // want: Claude Code's credentials file
}

func openCodeAuth(home string) ([]byte, error) {
	return os.ReadFile(filepath.Join(home, ".local", "share", "opencode", "auth"+".json")) // want: OpenCode's auth.json, split in two
}

func gemini(home string) ([]byte, error) {
	return os.ReadFile(filepath.Join(home, ".gemini", geminiCreds))
}

func geminiKeychain() string {
	return "gemini-cli-oauth" // want: Gemini CLI's keychain service
}

func tokenValue() string {
	return os.Getenv("CLAUDE_CODE_OAUTH_TOKEN") // want: a token variable's value
}

func tokenValueByConstant() string {
	return os.Getenv(tokenName) // want: the same, through a constant
}

func tokenValueByImportedConstant() string {
	return os.Getenv(names.APIKey) // want: the same, through another package's constant
}

func tokenValueKept() string {
	v, _ := os.LookupEnv("ANTHROPIC_API_KEY") // want: LookupEnv that keeps the value
	return v
}

func tokenValueSyscall() string {
	v, _ := syscall.Getenv("GEMINI_API_KEY") // want: syscall.Getenv
	return v
}

func tokenFromEntry(kv string) string {
	return strings.TrimPrefix(kv, "OPENAI_API_KEY=") // want: strips the name from an environment entry
}

func tokenFromMap(env map[string]string) string {
	return env["CODEX_API_KEY"] // want: an environment map
}

func tokenExpanded() string {
	return os.ExpandEnv("--key=${ANTHROPIC_AUTH_TOKEN}") // want: a shell expansion
}

func anyName(name string) string {
	return os.Getenv(name) // want: a name that is not a constant
}

// Allowed: telling whether a variable is set, the engine's own variables,
// and a list of the names doctor looks for.

func tokenSet() bool {
	_, ok := os.LookupEnv("CLAUDE_CODE_OAUTH_TOKEN")
	return ok
}

func tokenSetByGetenv() bool {
	return os.Getenv("OPENAI_API_KEY") != ""
}

func tokenUnset() bool {
	if _, ok := os.LookupEnv(tokenName); !ok {
		return true
	}
	return "" == os.Getenv(names.APIKey)
}

func ownVariables() string {
	return os.Getenv("KOECODE_SESSION_TOKEN") + os.Getenv("SHELL") + "KOECODE_PAIR_TOKEN="
}

var doctorNames = []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "GEMINI_API_KEY"}

var settings = map[string]bool{"CLAUDE_CODE_MESSAGING_TOKEN": true}
