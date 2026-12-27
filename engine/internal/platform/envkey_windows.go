// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "strings"

// EnvKey is what two names of environment variables share when the system
// takes them for the same variable: on Windows, where names are not
// case-sensitive (Path is PATH), their upper case, as os/exec compares
// them.
func EnvKey(name string) string { return strings.ToUpper(name) }
