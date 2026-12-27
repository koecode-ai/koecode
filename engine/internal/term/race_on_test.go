// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build race

package term

// raceEnabled says the race detector is on: it slows parsing several times,
// so the speed thresholds are not checked then.
const raceEnabled = true
