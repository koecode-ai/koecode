// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"bytes"
	"io"
	"os"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
)

// DefaultLogPoll is how often the watcher looks at the file. The app
// uses kqueue (DispatchSource); polling works the same on Linux and needs no
// descriptor per directory.
const DefaultLogPoll = 100 * time.Millisecond

// LogFile follows an append-only transcript:
//   - a file that exists when watching starts is read from its end, and
//     the parser decides which timestamps count;
//   - a file that does not exist yet (a new conversation) is waited for and
//     read from its start once it appears, with the same time filter;
//   - a file replaced or truncated is read again from its start, with the
//     same time filter;
//   - a line is only parsed once it is complete (the app split whatever
//     bytes were there and could cut a line being written);
//   - the file is open only while it is read: the CLI may replace it with
//     a rename over it, which Windows refuses while the file is open; and
//     it is open sharing its deletion (platform.OpenShared), so the CLI
//     can delete it, and write a new one, even during a read.
//
// The sink is called from one goroutine at a time, in file order.
type LogFile[T any] struct {
	path  string
	since time.Time
	sink  func(T)
	poll  time.Duration
	parse func([]byte, time.Time) []T

	mu sync.Mutex // serialises reads and sink calls
	// info is the file being read (nil: none yet, read the next one from
	// its start), from its open handle, so that it names that file and
	// not whatever has its path later; offset is how much of it was read.
	info    os.FileInfo
	offset  int64
	partial []byte

	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

// WatchLog follows complete lines appended after opening path. The parser
// receives the start time to filter historical lines after replacement.
func WatchLog[T any](path string, poll time.Duration, parse func([]byte, time.Time) []T, sink func(T)) *LogFile[T] {
	return watchLog(path, poll, parse, sink, true)
}

// ReplayLog also reads existing lines. The caller filters by record index.
func ReplayLog[T any](path string, parse func([]byte, time.Time) []T, sink func(T)) *LogFile[T] {
	return watchLog(path, 0, parse, sink, false)
}
func watchLog[T any](path string, poll time.Duration, parse func([]byte, time.Time) []T, sink func(T), tail bool) *LogFile[T] {
	if poll <= 0 {
		poll = DefaultLogPoll
	}
	w := &LogFile[T]{
		path: path, since: time.Now(), sink: sink, poll: poll, parse: parse,
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	if tail {
		if f, err := platform.OpenShared(path); err == nil {
			if info, err := f.Stat(); err == nil {
				w.info, w.offset = info, info.Size()
			}
			f.Close()
		}
	}
	go w.run()
	return w
}

// Path is the watched file.
func (w *LogFile[T]) Path() string { return w.path }

// Flush reads what the file has now, before returning: the agent's reply is
// reported before the end of the turn.
func (w *LogFile[T]) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case <-w.stop:
		return
	default:
	}
	w.readLocked()
}

// Finish reads what the file has now, then ends the watch and waits for
// it; no sink call follows. A conversation's watch ends this way when the
// conversation is let go (its SessionEnd, another transcript at
// SessionStart): what the CLI wrote since the last read is the
// conversation's last lines, and the file's end is where they end, so
// none is lost to the poll however soon the next conversation starts.
func (w *LogFile[T]) Finish() {
	w.mu.Lock()
	select {
	case <-w.stop:
	default:
		w.readLocked()
		w.stopOnce.Do(func() { close(w.stop) })
	}
	w.mu.Unlock()
	<-w.done
}

// Stop ends the watch and waits for it; no sink call follows.
func (w *LogFile[T]) Stop() {
	w.stopOnce.Do(func() { close(w.stop) })
	<-w.done
}

func (w *LogFile[T]) run() {
	defer close(w.done)
	t := time.NewTicker(w.poll)
	defer t.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-t.C:
			w.mu.Lock()
			select {
			case <-w.stop:
			default:
				w.readLocked()
			}
			w.mu.Unlock()
		}
	}
}

// readLocked reads what the file has past what was read, from its start
// when it is another file or shorter than that.
func (w *LogFile[T]) readLocked() {
	f, err := platform.OpenShared(w.path)
	if err != nil {
		// Deleted or not created yet: wait for it (from its start).
		if os.IsNotExist(err) {
			w.info = nil
		}
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return
	}
	replaced := w.info == nil || !os.SameFile(info, w.info)
	truncated := info.Size() < w.offset
	if replaced || truncated {
		w.info, w.offset, w.partial = info, 0, nil
	}
	if info.Size() == w.offset {
		return
	}
	if _, err := f.Seek(w.offset, io.SeekStart); err != nil {
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, info.Size()-w.offset))
	if err != nil || len(data) == 0 {
		return
	}
	w.offset += int64(len(data))
	buf := append(w.partial, data...)
	for {
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			break
		}
		line := bytes.TrimSpace(buf[:i])
		buf = buf[i+1:]
		if len(line) == 0 {
			continue
		}
		for _, ev := range w.parse(line, w.since) {
			w.sink(ev)
		}
	}
	w.partial = append([]byte(nil), buf...)
}
