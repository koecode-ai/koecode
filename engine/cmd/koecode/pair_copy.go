// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strings"

	"koecode.ai/engine/internal/platform"
)

func pairTerminal(env *cliEnv) (cliTexts, func() bool, func() error) {
	in, _ := env.stdin.(*os.File)
	out, _ := env.stdout.(*os.File)
	if in == nil || out == nil {
		return cliEN, nil, nil
	}
	poll, restore := platform.CopyKey(int(in.Fd()), int(out.Fd()))
	if poll != nil {
		for _, locale := range []string{os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG")} {
			if locale != "" {
				lang, _, _ := strings.Cut(strings.ToLower(locale), ".")
				if lang == "es" || strings.HasPrefix(lang, "es_") || strings.HasPrefix(lang, "es-") {
					return cliES, poll, restore
				}
				break
			}
		}
	}
	return cliEN, poll, restore
}

// OSC 52 addresses the terminal's clipboard even over SSH. A write
// has no acknowledgement, and querying the clipboard would read secrets.
func (msg cliTexts) requestCopy(w io.Writer, link string) {
	fmt.Fprintf(w, "\x1b]52;c;%s\x07%s\n", base64.StdEncoding.EncodeToString([]byte(link)), msg.sent)
}
