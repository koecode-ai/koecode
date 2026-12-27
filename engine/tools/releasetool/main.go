// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command releasetool is the production side of the release format of
// packaging/manifest.md. The release workflow
// (.github/workflows/release.yml) and packaging/publish.sh use it to sign
// with the same Go code the engine verifies with (internal/release), so
// signing and verification cannot drift apart:
//
//	releasetool keygen -out DIR  a new production key pair, outside any repository
//	releasetool tag <tag>        fails unless it is a release tag (vX.Y.Z)
//	releasetool pubkey           the public half of the signing key, in base64
//	releasetool stage  -dist D -site S -version vX.Y.Z [-current C] [-partial]
//	                             copies the binaries under S/releases/<version>/
//	                             and writes and signs the manifest
//	releasetool verify -site S (-pub B64 | -pub-file F) [-version V] [-binaries]
//	                             checks the manifest of S against that key,
//	                             and that every binary carries the key
//	releasetool buildtags [-allow TAG] FILE...
//	                             fails when a binary was built with a test tag
//	                             (koecode_test*), in any of its architectures
//	releasetool dev keygen|publish|serve
//	                             the test side: a test key pair, a signed (and
//	                             optionally tampered) test site, and a local
//	                             HTTP server for it (package dev)
//
// The signing key is an Ed25519 private key in PKCS#8 PEM (what
// `openssl genpkey -algorithm ed25519` writes), read from the file of -key
// or else from the environment variable KOECODE_RELEASE_KEY. It is never
// printed, not even in an error.
package main

import (
	"crypto/ed25519"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"koecode.ai/engine/internal/release"
	"koecode.ai/engine/tools/releasetool/dev"
)

// KeyEnv is the environment variable that holds the signing key's PEM when
// no -key file is given (the GitHub secret of the same name in the release
// workflow).
const KeyEnv = "KOECODE_RELEASE_KEY"

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(os.Stderr, "releasetool: %v\n", err)
		}
		os.Exit(1)
	}
}

const usage = `usage: releasetool <command> [flags]   (releasetool <command> -h for its flags)
  keygen      make the production key pair (outside any repository)
  tag <tag>   refuse anything but a release tag (vX.Y.Z)
  pubkey      print the public key of the signing key (base64)
  stage       copy the binaries and write and sign the manifest
  verify      check the manifest and binaries of a staged site
  buildtags   refuse binaries built with a test tag (koecode_test*)
  dev         the test side: keygen, publish and serve a test site`

// run is main without the process: args without the program name, the
// environment, and where to write.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	if len(args) < 1 {
		fmt.Fprintln(stderr, usage)
		return errors.New("no command")
	}
	switch args[0] {
	case "keygen":
		return cmdKeygen(args[1:], stdout, stderr)
	case "tag":
		return cmdTag(args[1:])
	case "pubkey":
		return cmdPubkey(args[1:], getenv, stdout, stderr)
	case "stage":
		return cmdStage(args[1:], getenv, stdout, stderr)
	case "verify":
		return cmdVerify(args[1:], stdout, stderr)
	case "buildtags":
		return cmdBuildTags(args[1:], stdout, stderr)
	case "dev":
		return dev.Run(args[1:], stdout, stderr)
	case "-h", "-help", "--help", "help":
		fmt.Fprintln(stdout, usage)
		return nil
	}
	fmt.Fprintln(stderr, usage)
	return fmt.Errorf("unknown command %q", args[0])
}

func cmdTag(args []string) error {
	if len(args) != 1 {
		return errors.New("tag: want one tag")
	}
	return release.CheckTag(args[0])
}

// keyFlag adds -key to fs.
func keyFlag(fs *flag.FlagSet) *string {
	return fs.String("key", "", "signing key file (Ed25519, PKCS#8 PEM); default: the PEM in $"+KeyEnv)
}

// loadKey reads the signing key from path or, with no path, from
// $KOECODE_RELEASE_KEY. Errors name the file or the variable, never the
// content.
func loadKey(path string, getenv func(string) string) (ed25519.PrivateKey, error) {
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("signing key: %w", err)
		}
		return release.LoadPrivateKey(data, path)
	}
	v := getenv(KeyEnv)
	if v == "" {
		return nil, fmt.Errorf("no signing key: %s is not set and no -key file was given", KeyEnv)
	}
	return release.LoadPrivateKey([]byte(v), "$"+KeyEnv)
}
