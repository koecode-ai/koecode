// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// koecode client attach, over KoeWire: a session's chat as readable lines (its
// chat.upsert items and the state of its session.patch), with keys to
// answer permissions and questions; a key that switches to the agent's
// terminal in raw mode (terminal.subscribe as a driver among several
// viewers, terminal.in, terminal.out); --watch, which follows every event of
// the engine (or of one session) without taking part. The connection comes
// back by itself and resyncs by seq and boot_id (client.Stream); after a gap
// it reloads the session and its latest chat items.
//
// The view reads keys from any reader and writes to any writer: raw mode is
// only set when stdin is a terminal, so tests drive it with a pipe.

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/wire/koewire"
)

// Keys of the chat view.
const (
	keyTerminal = 0x1d // Ctrl-]: to the agent's terminal and back
	keyCancel   = 0x18 // Ctrl-X: interrupt the turn
	keyInt      = 0x03 // Ctrl-C: clear the line, or leave
	keyEOF      = 0x04 // Ctrl-D: leave
	keyEsc      = 0x1b
	keyDel      = 0x7f
	keyBS       = 0x08
)

const attachKeysHelp = "Keys: type a prompt and Enter to send · y/a/n answer a permission (allow/always/deny) · 0-9 pick an option of a question · Ctrl-] agent terminal (and back) · Ctrl-X interrupt the turn · Ctrl-D leave"

// agentSlot is the agent's terminal.
const agentSlot = "agent"

// historyShown is how many chat items attach prints when it starts.
const historyShown = 10

// reloadItems is how many of the latest chat items attach reads again after
// a resync with a gap.
const reloadItems = 50

// attachCallTimeout bounds each call attach makes for a key.
const attachCallTimeout = 10 * time.Second

func clientAttach(cc *cliRun, args []string) int {
	fs := cc.flags("attach")
	watch := fs.Bool("watch", false, "follow every event of the engine (or of the session given) without taking part")
	inTerm := fs.Bool("terminal", false, "start in the agent's terminal")
	pos, ok := cc.parse(fs, args, 0, 1)
	if !ok {
		return 2
	}
	if len(pos) == 0 && !*watch {
		fmt.Fprintln(cc.env.stderr, "give the session to attach to (or --watch to follow the whole engine)")
		return 2
	}
	if *watch && *inTerm {
		fmt.Fprintln(cc.env.stderr, "--watch does not take part: it cannot open the terminal")
		return 2
	}

	ctx, cancel := cc.context(0)
	defer cancel()
	dial := func(ctx context.Context) (*client.Conn, error) { return cc.connect(ctx) }
	conn, err := dial(ctx)
	if err != nil {
		return cc.fail(err)
	}
	list, err := conn.Sessions(ctx)
	if err != nil {
		conn.Close()
		return cc.fail(err)
	}
	v := &attachView{
		out:      cc.env.stdout,
		errOut:   cc.env.stderr,
		json:     cc.o.json,
		watch:    *watch,
		names:    map[string]string{},
		sessions: map[string]*koewire.Session{},
		items:    map[string]koewire.ChatItem{},
		sent:     map[string]bool{},
		myID:     conn.Welcome.ClientID,
		quit:     cancel,
		cols:     100,
		rows:     30,
	}
	for i := range list {
		v.known(list[i])
	}
	if len(pos) == 1 {
		s, err := conn.ResolveSession(ctx, pos[0])
		if err != nil {
			conn.Close()
			return cc.fail(err)
		}
		v.session, v.sessionName = s.ID, s.Name
		v.known(s)
	}
	if err := v.watchChat(ctx, conn); err != nil {
		conn.Close()
		return cc.fail(err)
	}

	stdinFile, _ := cc.env.stdin.(*os.File)
	stdoutFile, _ := cc.env.stdout.(*os.File)
	v.tty = !v.watch && !v.json && stdinFile != nil && platform.IsTerminal(int(stdinFile.Fd()))
	if stdoutFile != nil && platform.IsTerminal(int(stdoutFile.Fd())) {
		v.sizeFd = int(stdoutFile.Fd())
		v.readSize()
	} else {
		v.sizeFd = -1
	}

	stream := client.NewStream(conn, dial)
	v.stream = stream
	stream.Log = v.notice
	stream.OnConnect = v.reconnected
	v.ctx = ctx

	// SIGUSR1 cuts the connection, to test the reconnection with the real
	// binary; SIGWINCH resizes the agent's terminal.
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, dropSignal, resizeSignal)
	defer signal.Stop(sigs)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case s := <-sigs:
				if s == dropSignal {
					v.notice("dropping the connection (SIGUSR1)")
					stream.Drop()
				} else {
					v.resize()
				}
			}
		}
	}()

	if v.tty {
		restore, err := platform.MakeRaw(int(stdinFile.Fd()))
		if err == nil {
			v.raw = true
			defer func() { _ = restore() }() // the terminal is left as it is if this fails
		}
	}
	v.start(*inTerm)
	go v.readKeys(cc.env.stdin)

	err = stream.Run(ctx, v.frame)
	v.finish()
	if err != nil {
		return cc.fail(err)
	}
	return 0
}

// attachView is what attach shows and how it answers keys. Its methods
// may be called from the stream's goroutine, the keys' and the signals'.
type attachView struct {
	out, errOut io.Writer
	json        bool
	watch       bool
	tty         bool // keys come from a terminal: echo and redraw the line
	raw         bool // the terminal is in raw mode: lines end in \r\n
	sizeFd      int  // the terminal whose size the agent's terminal takes (-1: none)
	quit        func()
	stream      *client.Stream
	ctx         context.Context

	mu          sync.Mutex
	session     string // the attached session ("" when watching the engine)
	sessionName string
	names       map[string]string
	sessions    map[string]*koewire.Session // the last snapshot of each session, by lower-case id
	items       map[string]koewire.ChatItem // the last revision shown of each chat item
	sent        map[string]bool             // the message ids of this client's prompts (lower case)
	prompts     map[string]string           // the open prompt shown, per session
	states      map[string]string           // watch: the last state shown, per session
	myID        string
	cols, rows  int64
	line        []byte
	esc         int      // bytes of an escape sequence still to skip
	terminal    bool     // showing the agent's terminal
	queued      []string // chat lines that came while in the terminal
	driver      string   // who drives the terminal's size
	ended       bool
}

// key is how the view indexes sessions and items (KoeWire ids are lower case;
// a user may type them in upper case).
func key(id string) string { return strings.ToLower(id) }

// known records a session's snapshot and name.
func (v *attachView) known(s koewire.Session) {
	v.sessions[key(s.ID)] = &s
	v.names[key(s.ID)] = s.Name
}

func (v *attachView) attached(sid string) bool {
	return v.session != "" && strings.EqualFold(sid, v.session)
}

func (v *attachView) readSize() {
	if v.sizeFd < 0 {
		return
	}
	if c, r, err := platform.TerminalSize(v.sizeFd); err == nil && c > 0 && r > 0 {
		v.cols, v.rows = int64(c), int64(r)
	}
}

// watchChat asks the engine for the chat items of the attached session, or of every session when it follows the whole
// engine.
func (v *attachView) watchChat(ctx context.Context, c *client.Conn) error {
	chats := &koewire.ChatWatchParams{SessionIDs: []string{v.session}}
	if v.session == "" {
		chats = &koewire.ChatWatchParams{All: new(true)}
	}
	_, err := client.Call(ctx, c, koewire.RPCChatWatch, chats)
	return err
}

func (v *attachView) start(inTerminal bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.watch {
		what := "the whole engine"
		if v.session != "" {
			what = "«" + v.sessionName + "»"
		}
		v.noticeLocked("watching " + what + " (Ctrl-C or Ctrl-D leaves)")
		return
	}
	if v.json {
		// On stderr: scripts (and the e2e tests) know it is following.
		v.noticeLocked(fmt.Sprintf("attached to «%s» (%s)", v.sessionName, v.session))
	} else {
		v.printLocked(fmt.Sprintf("Attached to «%s» (%s).", v.sessionName, v.session), attachKeysHelp)
	}
	v.history(historyShown, true)
	if s := v.sessions[key(v.session)]; s != nil {
		v.promptLocked(s)
	}
	if inTerminal {
		v.enterTerminalLocked()
	}
	v.redrawLocked()
}

// history shows the latest limit chat items of the attached session that
// were not shown yet (all of them, the first time); first says how many
// earlier ones there are.
func (v *attachView) history(limit int64, first bool) {
	h, err := attachCall(v, koewire.RPCChatHistory,
		&koewire.ChatHistoryParams{SessionID: v.session, Limit: &limit})
	if err != nil {
		return
	}
	if first && h.HasMore {
		v.printLocked("(earlier items: `koecode client history` shows them)")
	}
	for _, it := range h.Items {
		v.item(it, false)
	}
}

func (v *attachView) finish() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.terminal && !v.json {
		v.write("\r\n")
	}
	if v.tty && !v.terminal {
		v.write("\r\x1b[K")
	}
}

// attachCall makes a call on the current connection; a failure is shown
// (and returned).
func attachCall[P, R any](v *attachView, m koewire.RPCMethod[P, R], params *P) (*R, error) {
	method := m.Name()
	c := v.stream.Conn()
	if c == nil {
		v.noticeLocked(fmt.Sprintf("cannot call %s: %v", method, client.ErrNotConnected))
		return nil, client.ErrNotConnected
	}
	ctx, cancel := context.WithTimeout(v.ctx, attachCallTimeout)
	defer cancel()
	r, err := client.Call(ctx, c, m, params)
	if err != nil && v.ctx.Err() == nil {
		v.noticeLocked(fmt.Sprintf("cannot call %s: %s", method, errorText(err, true)))
	}
	return r, err
}

// send writes a message on the current connection; a failure is shown.
func (v *attachView) send(msg koewire.Message) {
	c := v.stream.Conn()
	err := client.ErrNotConnected
	if c != nil {
		ctx, cancel := context.WithTimeout(v.ctx, attachCallTimeout)
		err = c.Send(ctx, msg)
		cancel()
	}
	if err != nil && v.ctx.Err() == nil {
		v.noticeLocked(fmt.Sprintf("cannot send %s: %v", msg.MessageType(), err))
	}
}

// reconnected restores what the old connection had, before the resync:
// the chat.watch of the attached session and the terminal subscription.
func (v *attachView) reconnected(ctx context.Context, c *client.Conn) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.myID = c.Welcome.ClientID
	if err := v.watchChat(ctx, c); err != nil {
		return err
	}
	if v.terminal {
		return v.subscribe(ctx, c)
	}
	return nil
}

// reload follows a resync that could not replay: the attached session's
// state and its latest chat items, the ones not shown yet.
func (v *attachView) reload() {
	if c := v.stream.Conn(); c != nil {
		ctx, cancel := context.WithTimeout(v.ctx, attachCallTimeout)
		s, err := c.Session(ctx, v.session)
		cancel()
		if err == nil {
			v.sessionChanged(koewire.Frame{}, s.ID, func(*koewire.Session) *koewire.Session { return &s })
		}
	}
	v.history(reloadItems, false)
}
