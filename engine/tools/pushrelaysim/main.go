// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command pushrelaysim serves the fake push relay of the engine's tests
// (internal/pushrelay/pushrelaytest) as a process of its own, so an
// installed engine built for tests (-tags koecode_testkey, -X
// koecode.ai/engine/internal/pushrelay.testRelayURL=… and testRelayAudience=push.test)
// sends its alerts to it: the alerts step of the end-to-end test on Linux
// (scripts/test-linux-e2e.sh, scenario 9).
//
//	go run ./tools/pushrelaysim -addr 127.0.0.1:0 -secrets /tmp/kc-key/push.json
//
// It makes up one iPhone of the relay (an APNs token in hex and its P-256
// key and auth secret) and writes its token and public keys, with mode
// 0600, to the -secrets file (outside the repository): the test registers
// them with the engine as the iPhone would (device.register_push, apns),
// with the permit /_sim/permit gives for that engine.
// Every alert the engine pushes to it is decrypted with the phone's private
// key, which never leaves this process.
//
// With -any it delivers to any token, as the real relay does: a push to a
// token that is not its iPhone's keeps only its ciphertext, for a device
// whose keys live elsewhere (the Apple app's scenarios, which open it with
// the app's own code).
//
// Besides the relay's own routes (/v1/register, /v1/send) it answers:
//
//	GET /_sim/pushes  the pushes, in order, as JSON: the destination's
//	                  platform and environment, the kind and the decrypted
//	                  plaintext (its iPhone's) or the ciphertext `p` (any
//	                  other token's); its iPhone's token replaced by <token>
//	POST /_sim/permit {engine, platform, environment?, token}: the permit
//	                  the relay gives a phone for that engine (its
//	                  fingerprint, 64 hex digits) and destination, as
//	                  {"relay_permit": "<its JSON text>"}: what the app hands
//	                  the engine in device.register_push. The engine never
//	                  registers with the relay itself.
//
// It prints «serving on http://ADDR» once it listens, and stops on SIGINT
// or SIGTERM.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"koecode.ai/engine/internal/pushrelay/pushrelaytest"
)

// secrets is the -secrets file: what the iPhone registers with.
type secrets struct {
	Provider    string `json:"provider"`
	Environment string `json:"environment"`
	Token       string `json:"token"`
	P256dh      string `json:"p256dh"`
	Auth        string `json:"auth"`
	Audience    string `json:"audience"`
}

// push is one entry of /_sim/pushes.
type push struct {
	Platform    string          `json:"platform"`
	Environment string          `json:"environment,omitempty"`
	Token       string          `json:"token"`
	Kind        string          `json:"kind"`
	Plain       json.RawMessage `json:"plain"`
	Payload     string          `json:"p,omitempty"`
}

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "address to listen on")
	secretsPath := flag.String("secrets", "", "file the made-up iPhone is written to (mode 0600; required)")
	anyToken := flag.Bool("any", false, "deliver to any token, keeping the ciphertext of those not its iPhone's")
	flag.Parse()
	if *secretsPath == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	sim, phone, err := start()
	if err != nil {
		log.Fatal(err)
	}
	if *anyToken {
		sim.AcceptAnyToken()
	}
	sec := secrets{Provider: "apns", Environment: "production", Token: phone.Token,
		P256dh: phone.P256dh(), Auth: phone.Auth(), Audience: pushrelaytest.Audience}
	b, err := json.MarshalIndent(sec, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*secretsPath, append(b, '\n'), 0o600); err != nil {
		log.Fatal(err)
	}

	l, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("serving on http://%s\n", l.Addr())
	srv := &http.Server{Handler: mux(sim, phone)}
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		_ = srv.Close()
	}()
	if err := srv.Serve(l); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

// start is the fake relay with its one iPhone.
func start() (*pushrelaytest.Server, *pushrelaytest.Phone, error) {
	sim, err := pushrelaytest.NewHandler(log.Printf)
	if err != nil {
		return nil, nil, err
	}
	tok := make([]byte, 32)
	if _, err := rand.Read(tok); err != nil {
		return nil, nil, err
	}
	phone, err := pushrelaytest.MakePhone(hex.EncodeToString(tok))
	if err != nil {
		return nil, nil, err
	}
	sim.AddPhone(phone)
	return sim, phone, nil
}

// mux serves the relay and its control call.
func mux(sim *pushrelaytest.Server, phone *pushrelaytest.Phone) *http.ServeMux {
	m := http.NewServeMux()
	m.Handle("/v1/", sim.Handler())
	m.HandleFunc("GET /_sim/pushes", func(w http.ResponseWriter, _ *http.Request) {
		out := []push{}
		for _, p := range sim.Pushes() {
			entry := push{Platform: p.Platform, Environment: p.Environment, Token: p.Token, Kind: p.Kind, Plain: json.RawMessage(`null`)}
			if p.Token == phone.Token {
				entry.Token = "<token>"
				if json.Valid(p.Plain) {
					entry.Plain = json.RawMessage(p.Plain)
				}
			} else {
				entry.Payload = p.Payload
			}
			out = append(out, entry)
		}
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(out)
	})
	m.HandleFunc("POST /_sim/permit", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Engine      string `json:"engine"`
			Platform    string `json:"platform"`
			Environment string `json:"environment"`
			Token       string `json:"token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Engine) != 64 || req.Token == "" {
			http.Error(w, "want {engine, platform, environment?, token}", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"relay_permit": sim.Permit(req.Engine, req.Platform, req.Environment, req.Token)})
	})
	return m
}
