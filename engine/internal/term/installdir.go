// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"

	"koecode.ai/engine/internal/platform"
)

// installDir is the folder an agent's official installer puts its CLI in
// when nothing else is asked of it, on Unix and on Windows: a variable of
// the user's environment, then the path under it. "" where the maker's
// installer has none the engine could start the CLI from.
type installDir struct{ unix, windows string }

// installDirs is the one list of those folders, by the CLI's name, each as
// its maker's installer or installation page tells it. An installer does
// not always put its folder on PATH: Claude Code's only prints how to. A
// CLI only package managers install (npm, Homebrew, WinGet) has no entry:
// they use folders of their own, already on PATH. Nor has a folder the user
// chose instead of the default: PATH says that one.
var installDirs = map[string]installDir{
	// https://code.claude.com/docs/en/troubleshoot-install
	"claude": {unix: "HOME/.local/bin", windows: "USERPROFILE/.local/bin"},
	// https://chatgpt.com/codex/install.sh and install.ps1
	"codex": {unix: "HOME/.local/bin", windows: "LOCALAPPDATA/Programs/OpenAI/Codex/bin"},
	// https://opencode.ai/install, which on Windows runs in Git Bash
	"opencode": {unix: "HOME/.opencode/bin", windows: "USERPROFILE/.opencode/bin"},
	// https://antigravity.google/cli/install.sh and install.ps1
	"agy": {unix: "HOME/.local/bin", windows: "LOCALAPPDATA/agy/bin"},
	// https://gh.io/copilot-install, which on Windows runs WinGet
	"copilot": {unix: "HOME/.local/bin"},
	// https://x.ai/cli/install.sh and install.ps1
	"grok": {unix: "HOME/.grok/bin", windows: "USERPROFILE/.grok/bin"},
	// https://github.com/QwenLM/qwen-code, install-qwen-standalone: on
	// Windows it is a batch file, which the engine does not start
	"qwen": {unix: "HOME/.local/bin"},
	// https://github.com/block/goose, download_cli.sh and download_cli.ps1
	"goose": {unix: "HOME/.local/bin", windows: "USERPROFILE/.local/bin"},
	// https://code.kimi.com/kimi-code/install.sh and install.ps1
	"kimi": {unix: "HOME/.kimi-code/bin", windows: "USERPROFILE/.kimi-code/bin"},
	// https://mistral.ai/vibe/install.sh, a uv tool:
	// https://docs.astral.sh/uv/reference/storage/#executable-directory
	"vibe-acp": {unix: "HOME/.local/bin", windows: "USERPROFILE/.local/bin"},
	// https://cli.kiro.dev/install; an MSI on Windows
	"kiro-cli": {unix: "HOME/.local/bin"},
	// https://junie.jetbrains.com/install.sh; a batch file on Windows
	"junie": {unix: "HOME/.local/bin"},
}

// Found is a program Find found.
type Found struct {
	// Exe is its path, "" when it was not found.
	Exe string
	// LoginPath is the user's PATH when it was found there.
	LoginPath string
	// Installer: it is on no PATH, only in its installer's folder, so a
	// shell does not find it by its name.
	Installer bool
}

// LookPath is Find's path and the user's PATH it was found in, for who does
// not need to know more.
func LookPath(ctx context.Context, shell, name string, env []string) (exe, loginPath string) {
	f := Find(ctx, shell, name, env)
	return f.Exe, f.LoginPath
}

// installedIn is the folder of installDirs for the CLI name in the user's
// environment env, "" when it has none.
func installedIn(name string, env []string) string {
	dir := installDirs[name].unix
	if runtime.GOOS == "windows" {
		dir = installDirs[name].windows
	}
	variable, rel, ok := strings.Cut(dir, "/")
	base := platform.EnvValue(env, variable)
	if !ok || !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, filepath.FromSlash(rel))
}
