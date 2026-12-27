// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package scriptedmodel

// Command is what [run] runs, in Qwen Code's shell on Windows (cmd.exe,
// its ComSpec), which has no touch.
const Command = "type nul > koe-marker.txt"
