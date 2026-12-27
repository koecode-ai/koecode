// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/domain/alerts"
)

// KoeMessages keeps Koe's informative messages to the user
// (alerts.Service): each one is an informational alert that opens Koe's
// chat, withdrawn when the user writes to Koe.
type KoeMessages interface {
	AddKoeMessage(text string) (alerts.KoeMessage, error)
}

// maxInformText bounds inform_user's text: an alert's body, read on a
// phone's lock screen.
const maxInformText = 300

// addInformUser adds inform_user, Koe's only way to alert the user outside
// an escalation (only the orchestrator's role sees it: catalog.Role.Allows).
// Its text stays in Koe's chat as the tool call's input.
func (t *Tools) addInformUser() {
	unavailable := unless("alerts are not available", func() bool { return t.deps.KoeMessages != nil })
	t.funcs["inform_user"] = jsonTool("inform_user", nil, unavailable, func(_ Call, a Args) (map[string]any, error) {
		text := strings.TrimSpace(a.str("text"))
		if text == "" {
			return nil, toolFailure("missing `text`")
		}
		if n := utf8.RuneCountInString(text); n > maxInformText {
			return nil, toolFailure("`text` is too long: keep it to one or two short sentences")
		}
		if _, err := t.deps.KoeMessages.AddKoeMessage(text); err != nil {
			return nil, err
		}
		return map[string]any{"success": true, "note": "the user gets it as an informational alert if they have those alerts on; it goes when they write to you"}, nil
	})
}
