// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
)

// maxEventSize bounds one SSE event (a tool part can carry a whole file).
const maxEventSize = 64 << 20

// Subscribe opens GET /api/event, the server's event stream, with the
// credentials. The stream lasts until ctx ends or the server goes; the
// caller closes it.
func (c *client) Subscribe(ctx context.Context) (io.ReadCloser, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/api/event", nil, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		drainClose(resp.Body)
		return nil, &statusError{Method: http.MethodGet, Path: "/api/event", Status: resp.StatusCode, Body: string(data)}
	}
	return resp.Body, nil
}

// readSSE calls fn with the data of every event of an SSE stream (its
// `data:` lines joined by newlines) until the stream ends or fn returns
// false. Other fields (event, id, retry) and comments are ignored:
// OpenCode puts everything, its type included, in the data.
func readSSE(r io.Reader, fn func(data []byte) bool) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxEventSize)
	var data []byte
	has := false
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			if has {
				if !fn(data) {
					return nil
				}
			}
			data, has = data[:0], false
			continue
		}
		field, value, _ := bytes.Cut(line, []byte(":"))
		if string(field) != "data" {
			continue
		}
		value = bytes.TrimPrefix(value, []byte(" "))
		if has {
			data = append(data, '\n')
		}
		data = append(data, value...)
		has = true
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("opencode: event stream: %w", err)
	}
	return io.ErrUnexpectedEOF
}
