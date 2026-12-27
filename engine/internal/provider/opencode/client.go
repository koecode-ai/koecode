// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/provider/agentkit/idle"
)

// client talks to one `opencode serve` over its HTTP API (OpenCode 2's
// /api routes), with the server's password. Every call names
// the session it is about, so no folder goes with it.
type client struct {
	// Base is the server's URL, http://127.0.0.1:<port>.
	Base     string
	Password string
	HTTP     *http.Client
	// Timeout is how long a call may go without the server sending
	// anything; zero is requestTimeout.
	Timeout time.Duration
}

// basicUser is the user of OpenCode 2's Basic auth: always "opencode".
const basicUser = "opencode"

// requestTimeout is how long an API call that is not a stream may go
// without the server sending anything: until its answer starts, and then
// between two reads of its body. An answer that keeps coming is read to its
// end however long it takes (a long history on a slow machine).
const requestTimeout = 30 * time.Second

// statusError is an answer of the server outside 2xx.
type statusError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("opencode: %s %s: %d %s", e.Method, e.Path, e.Status, strings.TrimSpace(e.Body))
}

// isStatus tells whether err is an answer of the server with status code.
func isStatus(err error, code int) bool {
	var se *statusError
	return errors.As(err, &se) && se.Status == code
}

func (c *client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// url is the server's URL for path.
func (c *client) url(path string, query url.Values) string {
	u := c.Base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u
}

// newRequest builds an authenticated request for path.
func (c *client) newRequest(ctx context.Context, method, path string, query url.Values, body any) (*http.Request, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.url(path, query), r)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(basicUser, c.Password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	return req, nil
}

// do sends one call and decodes its JSON answer into out (nil: dropped).
func (c *client) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	return c.send(ctx, method, path, query, body, func(r io.Reader) error {
		data, err := io.ReadAll(io.LimitReader(r, maxAnswerSize))
		if err != nil || out == nil || len(bytes.TrimSpace(data)) == 0 {
			return err
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("opencode: %s %s: %w", method, path, err)
		}
		return nil
	})
}

// maxAnswerSize bounds an answer read whole (every route but the
// messages, read as a stream).
const maxAnswerSize = 64 << 20

// send makes one call and hands a 2xx answer's body to read; any other
// status is a statusError. It fails when the server sends nothing for
// its Timeout (idle.ErrIdle), not after a total time.
func (c *client) send(ctx context.Context, method, path string, query url.Values, body any, read func(io.Reader) error) error {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = requestTimeout
	}
	var clock idle.Clock
	ctx, cancel := idle.WithTimeout(ctx, &clock, timeout)
	defer cancel()
	err := c.sendIn(ctx, &clock, method, path, query, body, read)
	if err != nil && idle.Expired(ctx) {
		return fmt.Errorf("%w: %w", idle.ErrIdle, err)
	}
	return err
}

// sendIn is send in ctx, touching clock with every read of the body.
func (c *client) sendIn(ctx context.Context, clock *idle.Clock, method, path string, query url.Values, body any, read func(io.Reader) error) error {
	req, err := c.newRequest(ctx, method, path, query, body)
	if err != nil {
		return err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer drainClose(resp.Body)
	if resp.StatusCode/100 != 2 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return &statusError{Method: method, Path: path, Status: resp.StatusCode, Body: string(data)}
	}
	return read(clock.Reader(resp.Body))
}

// maxDrain bounds what is read of an answer's unread rest before closing it:
// a longer rest is not worth keeping the connection for.
const maxDrain = 64 << 10

// drainClose reads the rest of an answer and closes it, so its connection
// is back in the client's pool before the next call. An answer closed
// before its end (an error page read in part, the newline after a JSON
// array) is drained by the client in the background, if at all, and the
// next call opens a new connection meanwhile.
func drainClose(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrain))
	body.Close()
}

// sessionPath is the path of OpenCode session id's route rest.
func sessionPath(id, rest string) string { return "/api/session/" + url.PathEscape(id) + rest }

// data is the envelope of OpenCode 2's answers: {"data": …}.
type data[T any] struct {
	Data T `json:"data"`
}

// createSession is POST /api/session: a new conversation in dir, with the
// model (nil: the server's) and the agent ("" : the server's default).
func (c *client) createSession(ctx context.Context, dir, title, agent string, model *modelRef) (sessionInfo, error) {
	body := map[string]any{"location": map[string]string{"directory": dir}}
	if title != "" {
		body["title"] = title
	}
	if agent != "" {
		body["agent"] = agent
	}
	if model != nil {
		body["model"] = model
	}
	var out data[sessionInfo]
	err := c.do(ctx, http.MethodPost, "/api/session", nil, body, &out)
	return out.Data, err
}

// getSession is GET /api/session/:id; a statusError 404 when the server
// does not have it.
func (c *client) getSession(ctx context.Context, id string) (sessionInfo, error) {
	var out data[sessionInfo]
	err := c.do(ctx, http.MethodGet, sessionPath(id, ""), nil, nil, &out)
	return out.Data, err
}

// prompt is POST /api/session/:id/prompt: the server queues the message
// and answers at once; what the agent does arrives on /api/event.
func (c *client) prompt(ctx context.Context, sessionID string, body promptBody) error {
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "/prompt"), nil, body, nil)
}

// synthetic is POST /api/session/:id/synthetic: a message the model reads
// as the user's input that the user did not type (the engine's context of
// a prompt), not shown as a prompt.
func (c *client) synthetic(ctx context.Context, sessionID string, body promptBody) error {
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "/synthetic"), nil, body, nil)
}

// commands is GET /api/command: the names of the server's commands (its
// own, the user's and the project's).
func (c *client) commands(ctx context.Context) ([]string, error) {
	var out data[[]struct {
		Name string `json:"name"`
	}]
	if err := c.do(ctx, http.MethodGet, "/api/command", nil, nil, &out); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(out.Data))
	for _, x := range out.Data {
		names = append(names, x.Name)
	}
	return names, nil
}

// command is POST /api/session/:id/command: runs one of the server's
// commands in the session; like a prompt, it answers before the agent is
// done.
func (c *client) command(ctx context.Context, sessionID string, body commandBody) error {
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "/command"), nil, body, nil)
}

// replyPermission is POST /api/session/:id/permission/:requestID/reply
// with once, always or reject.
func (c *client) replyPermission(ctx context.Context, sessionID, requestID, decision string) error {
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "/permission/"+url.PathEscape(requestID)+"/reply"), nil, map[string]string{"decision": decision}, nil)
}

// replyForm is POST /api/session/:id/form/:formID/reply: each field's
// value by its key.
func (c *client) replyForm(ctx context.Context, sessionID, formID string, answer map[string]any) error {
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "/form/"+url.PathEscape(formID)+"/reply"), nil, map[string]any{"answer": answer}, nil)
}

// cancelForm is DELETE /api/session/:id/form/:formID: the user dismissed
// it.
func (c *client) cancelForm(ctx context.Context, sessionID, formID string) error {
	return c.do(ctx, http.MethodDelete, sessionPath(sessionID, "/form/"+url.PathEscape(formID)), nil, nil, nil)
}

// interrupt is POST /api/session/:id/interrupt: the turn stops.
func (c *client) interrupt(ctx context.Context, sessionID string) error {
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "/interrupt"), nil, nil, nil)
}

// compact is POST /api/session/:id/compact: the server queues a summary
// of the conversation and answers at once; it runs before the next model
// call, at once when the session is idle.
func (c *client) compact(ctx context.Context, sessionID string) error {
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "/compact"), nil, map[string]any{}, nil)
}

// setAgent is POST /api/session/:id/agent: the agent of the session's
// next model calls.
func (c *client) setAgent(ctx context.Context, sessionID, agent string) error {
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "/agent"), nil, map[string]string{"agent": agent}, nil)
}

// maxMessageSize bounds one message of GET /api/session/:id/message (a
// tool's result can carry a whole file); the conversation has no bound.
const maxMessageSize = 64 << 20

// messagePage is how many messages one page of the history asks for.
const messagePage = 200

// errMessageTooLarge is a message beyond maxMessageSize.
var errMessageTooLarge = errors.New("opencode: a message of the session is too large")

// messages is GET /api/session/:id/message, oldest first, one page after
// another, handed to fn one message at a time as it is read, so a long one
// is never held whole. A page names the next one until a page comes back
// empty (measured with 2.5.1): one shorter than asked is the last.
func (c *client) messages(ctx context.Context, sessionID string, fn func(apiMessage)) error {
	path := sessionPath(sessionID, "/message")
	q := url.Values{"order": {"asc"}, "limit": {strconv.Itoa(messagePage)}}
	for {
		var next string
		count := 0
		err := c.send(ctx, http.MethodGet, path, q, nil, func(r io.Reader) error {
			n, err := decodePage(r, maxMessageSize, func(m apiMessage) {
				count++
				fn(m)
			})
			next = n
			return err
		})
		if err != nil {
			return fmt.Errorf("opencode: GET %s: %w", path, err)
		}
		if next == "" || count < messagePage {
			return nil
		}
		q = url.Values{"cursor": {next}, "limit": {strconv.Itoa(messagePage)}}
	}
}

// decodePage decodes one page of messages ({"data": […], "cursor":
// {"next"}}) from r, handing each element of data to fn, each at most max
// bytes (errMessageTooLarge); it returns the next page's cursor, "" for
// the last.
func decodePage[T any](r io.Reader, max int64, fn func(T)) (next string, err error) {
	br := &boundedReader{r: r, limit: max}
	dec := json.NewDecoder(br)
	if err := expectDelim(dec, '{'); err != nil {
		return "", err
	}
	for dec.More() {
		br.limit = dec.InputOffset() + max
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch tok {
		case "data":
			if err := decodeArray(dec, br, max, fn); err != nil {
				return "", err
			}
		case "cursor":
			var cur struct {
				Next *string `json:"next"`
			}
			if err := dec.Decode(&cur); err != nil {
				return "", err
			}
			if cur.Next != nil {
				next = *cur.Next
			}
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return "", err
			}
		}
	}
	return next, expectDelim(dec, '}')
}

func expectDelim(dec *json.Decoder, want json.Delim) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != want {
		return fmt.Errorf("want %v, got %v", want, tok)
	}
	return nil
}

// decodeArray decodes the JSON array dec is at, handing each element to
// fn; an element of more than max bytes is errMessageTooLarge.
func decodeArray[T any](dec *json.Decoder, br *boundedReader, max int64, fn func(T)) error {
	if err := expectDelim(dec, '['); err != nil {
		return err
	}
	for dec.More() {
		// The element starts at the decoder's offset: what was read
		// beyond it is part of this element or after it.
		br.limit = dec.InputOffset() + max
		var v T
		if err := dec.Decode(&v); err != nil {
			return err
		}
		fn(v)
	}
	return expectDelim(dec, ']')
}

// boundedReader fails a read beyond limit bytes from the start.
type boundedReader struct {
	r     io.Reader
	read  int64
	limit int64
}

func (b *boundedReader) Read(p []byte) (int, error) {
	if b.read >= b.limit {
		return 0, errMessageTooLarge
	}
	if rest := b.limit - b.read; int64(len(p)) > rest {
		p = p[:rest]
	}
	n, err := b.r.Read(p)
	b.read += int64(n)
	return n, err
}

// diff is GET /api/session/:id/diff, the files the session changed.
func (c *client) diff(ctx context.Context, sessionID string) ([]fileDiff, error) {
	var out data[[]fileDiff]
	err := c.do(ctx, http.MethodGet, sessionPath(sessionID, "/diff"), nil, nil, &out)
	return out.Data, err
}
