// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build koecode_testkey

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"koecode.ai/engine/internal/updater"
)

// The faults a test build was stamped with (updater.TestFault): the bad
// version B of the end-to-end tests of the rollback. Only binaries built
// with koecode_testkey have them; the errors are never shown to a user, so
// they are not localised.

// flagsFault refuses serve's flags as a version that dropped a flag the
// installed unit passes would (updater.FaultFlags), before it makes a
// folder or opens its log.
func flagsFault(stderr io.Writer) bool {
	if updater.TestFault() != updater.FaultFlags {
		return false
	}
	fmt.Fprintln(stderr, "test fault: flag provided but not defined")
	return true
}

// startFault plays the fault right after the update marker is read.
// FaultExit fails the start (a crash loop); FaultHang never goes on
// to listen, so it never confirms and the watchdog rolls back, and
// ends on SIGTERM or SIGINT.
func (e *engine) startFault() error {
	switch fault := updater.TestFault(); fault {
	case updater.FaultExit:
		e.log.Warn("update: test fault, failing the start", "fault", fault)
		return errors.New("test fault: failing the start")
	case updater.FaultHang:
		e.log.Warn("update: test fault, hanging before listening", "fault", fault)
		sigs := make(chan os.Signal, 1)
		signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)
		defer signal.Stop(sigs)
		<-sigs
		return errors.New("test fault: stopped while hanging")
	}
	return nil
}
