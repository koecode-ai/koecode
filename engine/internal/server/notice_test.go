// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"reflect"
	"testing"

	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The engine sends an engine.notice as one
// frame for every connection. A client whose hello still says a locale
// (a field KoeWire no longer has) and one that says none get the same bytes,
// with the notice's Text: code, arguments and English fallback.
func TestNoticeOneFrameForEveryClient(t *testing.T) {
	f := newFixture(t, nil)
	plain := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	raw := f.dialLocal(t)
	spanish := testclient.NewKoeWire(t, raw, false)
	if _, _, err := spanish.Frame(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	hello := []byte(`{"type":"hello","protocol_version":5,"min_protocol_version":5,` +
		`"client":{"kind":"ios","device_name":"iPhone","app_version":"1.0","locale":"es-ES"}}`)
	if err := raw.SendRaw(ctxT(t), hello, false); err != nil {
		t.Fatal(err)
	}
	testclient.ExpectKoeWire[koewire.Welcome](t, spanish, nil)

	if err := f.srv.NoticeUpdateAvailable("0.9.0"); err != nil {
		t.Fatal(err)
	}
	want := koewire.Text{Code: "update_available_notice", Args: map[string]any{"version": "0.9.0"}, Text: "Engine update available: 0.9.0"}
	if got := texts.UpdateAvailableNotice("0.9.0"); !reflect.DeepEqual(got, want) {
		t.Fatalf("constructor %#v, want %#v", got, want)
	}
	var frames [][]byte
	for _, c := range []*testclient.KoeWire{plain, spanish} {
		for {
			fr, r, err := c.Frame(ctxT(t))
			if err != nil {
				t.Fatalf("no engine.notice: %v", err)
			}
			n, ok := fr.Msg.(*koewire.EngineNotice)
			if !ok {
				continue
			}
			if n.Level != koewire.EngineNoticeLevelInfo || !reflect.DeepEqual(n.Message, want) {
				t.Errorf("notice %+v, want info %#v", n, want)
			}
			frames = append(frames, r.Data)
			break
		}
	}
	if !bytes.Equal(frames[0], frames[1]) {
		t.Errorf("the clients got different frames:\n%s\n%s", frames[0], frames[1])
	}
}
