// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// Process figures of the engine itself, for engine.info's debug block.

// ResidentBytes is the resident memory (RSS) of this process, in bytes, and
// whether it could be read. It is the figure ps and top show: it counts what
// cgo and the system libraries hold besides the Go heap.
func ResidentBytes() (int64, bool) { return residentBytes() }

// OpenFDs is the number of descriptors this process has open, and whether
// it could be counted.
func OpenFDs() (int64, bool) { return openFDs() }
