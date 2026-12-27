// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package release

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/private"
)

// A generated pair loads back, signs what its public half verifies, and is
// never written over by accident nor inside a repository.
func TestGenerateKeyPair(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")
	kp, err := GenerateKeyPair(dir, "test", false)
	if err != nil {
		t.Fatal(err)
	}
	if kp.KeyFile != filepath.Join(dir, "test.key") || kp.PubFile != filepath.Join(dir, "test.pub") {
		t.Fatalf("paths: %+v", kp)
	}
	private.Check(t, kp.KeyFile)
	if info, err := os.Stat(dir); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("%s: %v %v, want 0700", dir, info, err)
	}
	// The public key is for anyone to read (on Windows, by the folder's
	// DACL: a file has no mode there).
	if info, err := os.Stat(kp.PubFile); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Fatalf("%s: %v %v, want 0644", kp.PubFile, info, err)
	}
	data, _ := os.ReadFile(kp.KeyFile)
	priv, err := LoadPrivateKey(data, kp.KeyFile)
	if err != nil {
		t.Fatal(err)
	}
	pubFile, _ := os.ReadFile(kp.PubFile)
	pub, err := ParsePublicKey(string(pubFile))
	if err != nil || !pub.Equal(kp.Public) {
		t.Fatalf("test.pub: %v %v", pub, err)
	}
	if err := Verify(pub, []byte("m"), Sign(priv, []byte("m"))); err != nil {
		t.Fatal(err)
	}

	if _, err := GenerateKeyPair(dir, "test", false); !errors.Is(err, ErrKeyExists) {
		t.Fatalf("second pair: %v", err)
	}
	again, err := GenerateKeyPair(dir, "test", true)
	if err != nil || again.Public.Equal(kp.Public) {
		t.Fatalf("replaced pair: %v", err)
	}
	if _, err := GenerateKeyPair(".", "never", false); err == nil || !strings.Contains(err.Error(), "git work tree") {
		t.Fatalf("pair inside the repository: %v", err)
	}
	if _, err := os.Stat("never.key"); err == nil {
		t.Fatal("a key was written inside the repository")
	}
}

// LoadPrivateKey's errors name the source and never carry the content.
func TestLoadPrivateKeyErrors(t *testing.T) {
	secret := "-----BEGIN PRIVATE KEY-----\nTUlJQ0FOT1RBS0VZ\n-----END PRIVATE KEY-----\n"
	for _, data := range []string{"no pem here SECRETTEXT", secret} {
		_, err := LoadPrivateKey([]byte(data), "$KEY")
		if err == nil || !strings.Contains(err.Error(), "signing key $KEY") ||
			strings.Contains(err.Error(), "SECRETTEXT") || strings.Contains(err.Error(), "TUlJ") {
			t.Fatalf("%q: %v", data, err)
		}
	}
}
