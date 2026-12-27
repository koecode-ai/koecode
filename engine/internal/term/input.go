// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"errors"
	"log/slog"
	"sync"
	"time"
)

// maxPendingInput bounds the input waiting for the process to read it:
// a client pasting into a process that does not read its PTY would grow it
// for ever. A write to an empty queue is always taken (a paste larger than
// this, bounded by the client's frame), so a paste is never cut.
const maxPendingInput = 4 << 20

// inputFullLogEvery is how often a terminal logs the writes it drops
// because the process does not read them: the first, then at most one a
// minute (the writer gets ErrInputFull every time).
const inputFullLogEvery = time.Minute

// ErrInputFull is the error of a write to a terminal whose process has
// left maxPendingInput bytes unread: the write is dropped whole.
var ErrInputFull = errors.New("term: the process is not reading its input")

// inputQueue writes input to the PTY in order on its own goroutine, so a
// process that is not reading never blocks the caller. What waits is
// bounded (maxPendingInput).
type inputQueue struct {
	proc    *Process
	log     *slog.Logger
	mu      sync.Mutex
	pending []inputItem
	// queued is the bytes of pending and of the write in progress.
	queued int
	// warned is when a dropped write was last logged: at most one line
	// a minute (inputFullLogEvery).
	warned  time.Time
	stopped bool
	wake    chan struct{}
}

// inputItem is one write; done, when not nil, gets its result once the
// bytes reached the PTY (or the queue stopped).
type inputItem struct {
	data []byte
	done chan error
}

func newInputQueue(p *Process, log *slog.Logger) *inputQueue {
	q := &inputQueue{proc: p, log: log, wake: make(chan struct{}, 1)}
	go q.run()
	return q
}

func (q *inputQueue) write(data []byte) error {
	_, err := q.enqueue(data, false)
	return err
}

// enqueue queues data; with wait it returns a channel that gets the result
// of the write.
func (q *inputQueue) enqueue(data []byte, wait bool) (<-chan error, error) {
	var done chan error
	if wait {
		done = make(chan error, 1)
	}
	if len(data) == 0 {
		if done != nil {
			done <- nil
		}
		return done, nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped {
		return nil, ErrClosed
	}
	if q.queued > 0 && q.queued+len(data) > maxPendingInput {
		if now := time.Now(); now.Sub(q.warned) >= inputFullLogEvery {
			q.warned = now
			q.log.Warn("terminal input dropped: the process is not reading it", "pid", q.proc.Pid(), "queued", q.queued, "bytes", len(data))
		}
		return nil, ErrInputFull
	}
	q.queued += len(data)
	q.pending = append(q.pending, inputItem{data: append([]byte(nil), data...), done: done})
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return done, nil
}

func (q *inputQueue) stop() {
	q.mu.Lock()
	q.stopped = true
	dropped := q.pending
	q.pending = nil
	q.mu.Unlock()
	for _, it := range dropped {
		if it.done != nil {
			it.done <- ErrClosed
		}
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *inputQueue) run() {
	for range q.wake {
		for {
			q.mu.Lock()
			if q.stopped {
				q.mu.Unlock()
				return
			}
			if len(q.pending) == 0 {
				q.mu.Unlock()
				break
			}
			it := q.pending[0]
			q.pending[0] = inputItem{}
			q.pending = q.pending[1:]
			q.mu.Unlock()
			_, err := q.proc.Write(it.data)
			q.mu.Lock()
			q.queued -= len(it.data)
			q.mu.Unlock()
			if it.done != nil {
				it.done <- err
			}
			if err != nil {
				q.stop()
				return
			}
		}
	}
}
