// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"fmt"
	"os"
	"testing"

	"koecode.ai/engine/internal/testutil/testbin"
)

// TestMain removes the test doubles the tests built (testbin); with
// envAdmissionClient set, the binary is the admission tests' client.
func TestMain(m *testing.M) {
	if arg := os.Getenv(envAdmissionClient); arg != "" {
		if err := admissionClient(arg); err != nil {
			fmt.Fprintln(os.Stderr, "admission client:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	testbin.Main(m)
}
