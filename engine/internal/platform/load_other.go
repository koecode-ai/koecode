// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux

package platform

// readLoadAndPorts reads nothing on this system: it has no load average,
// and its sockets are not read.
func readLoadAndPorts() MachineLoad { return MachineLoad{} }
