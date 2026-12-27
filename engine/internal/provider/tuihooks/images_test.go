// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"testing"

	"koecode.ai/engine/internal/provider"
)

func TestPromptImages(t *testing.T) {
	images := []provider.PromptImage{{Data: []byte{1, 2}, MIMEType: "image/png", Path: "/image.png"}}
	if got := (&Session{}).ImageText("", images); got != "[Image: /image.png]" {
		t.Fatal(got)
	}
}
