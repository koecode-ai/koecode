// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// defaultChildSignals makes the engine's children start with SIGHUP and
// SIGINT in their default action, however the engine was started.
//
// An engine started with them ignored (under nohup, or as a background job
// of a non-interactive shell) keeps them ignored: Go leaves those two as
// it found them, and exec passes an ignored signal on to the child. Every
// tree would then ignore them: a terminal's shell would not end on its
// hangup (Close would wait the whole grace period for SIGKILL) and Ctrl-C
// would not reach the programs it runs. So, once, before the first child,
// the engine takes them with a handler that drops what arrives: it goes on
// ignoring them, and exec resets a caught signal to its default.
var defaultChildSignals = sync.OnceFunc(func() {
	var ignored []os.Signal
	for _, sig := range []os.Signal{syscall.SIGHUP, syscall.SIGINT} {
		if signal.Ignored(sig) {
			ignored = append(ignored, sig)
		}
	}
	if len(ignored) > 0 {
		// Never read: Notify drops what does not fit.
		signal.Notify(make(chan os.Signal, 1), ignored...)
	}
})
