// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A notarytool keychain profile replaces the three API key values; without
// either, nothing is signed. Apple's tools are stand-ins on the PATH.
func TestSignDarwinCredentials(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a macOS script, run here with Unix stand-ins")
	}
	const signed = `echo "CodeDirectory v=20500 flags=0x10000(runtime)"
echo "TeamIdentifier=QS9964F28L"
echo "Timestamp=now"`
	bin := t.TempDir()
	for name, body := range map[string]string{
		"uname":    "echo Darwin",
		"lipo":     "echo x86_64 arm64",
		"codesign": signed,
		"ditto":    ":",
		"xcrun":    `echo "$@" >"$XCRUN_ARGS"`,
		"plutil":   `[ "$2" = status ] && echo Accepted || echo id`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil { //nolint:gosec // G306: executables
			t.Fatal(err)
		}
	}
	binary := filepath.Join(t.TempDir(), "koecode-darwin-universal")
	if err := os.WriteFile(binary, []byte("binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, env, submitted string
	}{
		{"keychain profile", "KOECODE_NOTARY_PROFILE=release", "--keychain-profile release"},
		{"API key", "KOECODE_NOTARY_KEY=pem KOECODE_NOTARY_KEY_ID=ID KOECODE_NOTARY_ISSUER_ID=ISSUER", "AuthKey.p8 --key-id ID --issuer ISSUER"},
		{"half an API key", "KOECODE_NOTARY_KEY=pem KOECODE_NOTARY_KEY_ID=ID", ""},
		{"no credentials", "KOECODE_NOTARY_PROFILE=", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			args := filepath.Join(t.TempDir(), "xcrun")
			cmd := exec.Command("bash", "../../packaging/sign-darwin.sh", binary)
			cmd.Env = append(strings.Fields(c.env), "PATH="+bin+":"+os.Getenv("PATH"), "XCRUN_ARGS="+args,
				"KOECODE_SIGN_IDENTITY=Developer ID Application")
			out, err := cmd.CombinedOutput()
			got, _ := os.ReadFile(args)
			if (err == nil) != (c.submitted != "") || !strings.Contains(string(got), c.submitted) || (c.submitted == "" && len(got) != 0) {
				t.Fatalf("err %v, submitted %q, output:\n%s", err, got, out)
			}
		})
	}
}
