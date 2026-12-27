// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package doctor

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
)

// ReferenceURL is where the time of reference comes from: the Date header
// of an HTTPS answer of get.koecode.ai.
const ReferenceURL = "https://get.koecode.ai/"

// WithSystem returns cfg with the hooks it leaves nil filled with the real
// system's: the login shell, the commands, the clock, the network, the
// free space.
func WithSystem(cfg Config) Config {
	shell := platform.UserShell()
	if cfg.LookPath == nil {
		cfg.LookPath = func(ctx context.Context, name string, env []string) string {
			exe, _ := term.LookPath(ctx, shell, name, env)
			return exe
		}
	}
	if cfg.Run == nil {
		cfg.Run = RunCommand
	}
	if cfg.Version == nil {
		cfg.Version = func(ctx context.Context, env []string, exe string) (string, error) {
			return term.Version(ctx, exe, env)
		}
	}
	if cfg.LoginEnv == nil {
		home, _ := os.UserHomeDir()
		cfg.LoginEnv = func(ctx context.Context, env []string) ([]string, error) {
			return term.LoginEnv(ctx, shell, home, env)
		}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.ReferenceTime == nil {
		cfg.ReferenceTime = func(ctx context.Context) (time.Time, error) { return HTTPDate(ctx, ReferenceURL) }
	}
	if cfg.FreeSpace == nil {
		cfg.FreeSpace = platform.FreeSpace
	}
	if cfg.Listen == nil {
		cfg.Listen = net.Listen
	}
	if cfg.ProbeEngine == nil {
		cfg.ProbeEngine = ProbeEngine
	}
	if runtime.GOOS == "windows" {
		cfg.Windows = true
		if cfg.LongPaths == nil {
			cfg.LongPaths = platform.LongPathsEnabled
		}
	}
	return cfg
}

// RunCommand runs exe with env (nil is doctor's) and no input, as the
// engine runs a program it found (term.Run: on Windows an npm shim is the
// program it stands for, in a tree that ctx's end kills), and returns what
// it printed, stdout and stderr together, and its exit code. err is set
// when it could not start or did not end before ctx.
func RunCommand(ctx context.Context, env []string, exe string, args ...string) (string, int, error) {
	var out bytes.Buffer
	err := term.Run(ctx, term.Spec{Path: exe, Args: args, Env: env}, &out, &out)
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return out.String(), ee.ExitCode(), nil
	}
	if err != nil {
		return out.String(), -1, err
	}
	return out.String(), 0, nil
}

// HTTPDate is the Date header of the answer to a HEAD of url, whatever its
// status. A certificate that is not valid at this clock's time fails with
// the x509.CertificateInvalidError.
func HTTPDate(ctx context.Context, url string) (time.Time, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return time.Time{}, err
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if ce, ok := errors.AsType[x509.CertificateInvalidError](err); ok {
			return time.Time{}, ce
		}
		return time.Time{}, err
	}
	resp.Body.Close()
	return http.ParseTime(resp.Header.Get("Date"))
}

// ProbeEngine starts a TLS handshake with addr and returns the engine id
// of the certificate it presents (an engine's identity). The handshake
// need not end: the engine asks for a client certificate this probe does
// not have, after it has shown its own.
func ProbeEngine(ctx context.Context, addr string) (string, error) {
	var id string
	conf := &tls.Config{
		// Nothing is trusted here: the certificate is only read, to
		// compare its engine id with this machine's.
		InsecureSkipVerify: true, //nolint:gosec // G402: nothing is trusted here, the certificate is only read
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("doctor: no certificate")
			}
			id = identity.EngineIDFor(cs.PeerCertificates[0])
			return nil
		},
	}
	d := tls.Dialer{Config: conf}
	c, err := d.DialContext(ctx, "tcp", addr)
	if c != nil {
		c.Close()
	}
	if id != "" {
		return id, nil
	}
	if err == nil {
		err = errors.New("doctor: no certificate")
	}
	return "", err
}
