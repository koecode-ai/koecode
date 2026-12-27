// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import "os/exec"

// Cmd is spec as a command for a program the caller starts itself, with
// pipes or none (platform.StartTree): its Path, Args, Dir and Env (as
// given; nil is the engine's), after what every start does on the
// platform (prepareSpec: on Windows, the user's environment of UserCommand
// and the program found by the launch rule). The rest of spec is not used.
// Start and StartPiped start a spec on their own. In a test, a real agent
// CLI is refused as a start is (testguard).
func (spec Spec) Cmd() (*exec.Cmd, error) {
	spec.guard()
	if err := prepareSpec(&spec); err != nil {
		return nil, err
	}
	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Dir, cmd.Env = spec.Dir, spec.Env
	return cmd, nil
}
