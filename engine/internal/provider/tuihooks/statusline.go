// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import "koecode.ai/engine/internal/selfcmd"

// StatusLineSetting is the engine's statusLine for a session whose hooks
// POST to url, wrapping user's (nil for none): user's
// other keys (padding, refreshInterval…) are kept as they are.
func StatusLineSetting(url string, user map[string]any) (map[string]any, error) {
	userCmd, _ := user["command"].(string)
	cmd, err := selfcmd.StatusLineCommand(url, userCmd)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for k, v := range user {
		out[k] = v
	}
	out["type"] = "command"
	out["command"] = cmd
	return out, nil
}
