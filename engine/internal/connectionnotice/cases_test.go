// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package connectionnotice_test

import (
	"encoding/json"
	"os"
	"testing"
)

type wireCase struct {
	Code, Outcome string
	EngineOlder   string `json:"engine_older"`
	DuringPairing string `json:"during_pairing"`
}

type reason struct {
	Key, Title, Advice, Action string
	Signals                    []string
	AutoRetry                  *bool `json:"auto_retry"`
	Icons                      map[string]string
}

func readJSON(t *testing.T, path string, dst any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func TestConnectionNotice(t *testing.T) {
	var table struct {
		Reasons         []reason
		SecondaryAction string `json:"secondary_action"`
		Close           []wireCase
		Auth            []wireCase `json:"auth_status"`
	}
	type enumeration struct{ Enum []string }
	var closeCode enumeration
	var auth struct{ Properties struct{ Reason enumeration } }
	readJSON(t, "../../../assets/connection-notice/cases.json", &table)
	readJSON(t, "../../../protocol/schema/koewire/defs/CloseCode.json", &closeCode)
	readJSON(t, "../../../protocol/schema/koewire/messages/auth_status.json", &auth)

	if table.SecondaryAction != "engine_details" {
		t.Error("expected engine details on every notice")
	}
	actions := map[string]string{
		"unreachable": "retry", "pair_again": "pair_again", "update_engine": "retry",
		"update_app": "update_app", "local_start_failed": "retry",
	}
	reasons := map[string]bool{}
	signals := map[string]bool{}
	for _, r := range table.Reasons {
		if reasons[r.Key] || actions[r.Key] == "" {
			t.Errorf("duplicate or unknown reason %q", r.Key)
		}
		reasons[r.Key] = true
		if r.Title == "" || r.Advice == "" || r.Action != actions[r.Key] || len(r.Signals) == 0 ||
			r.AutoRetry == nil || *r.AutoRetry != (r.Key == "unreachable") {
			t.Errorf("%s: incomplete notice or wrong action/retry policy", r.Key)
		}
		if r.Key == "unreachable" && r.Advice != "Comprueba que el equipo del motor está encendido y tiene red. La app sigue intentándolo sola." {
			t.Error("expected neutral advice for all relay choices, including none")
		}
		if r.Icons["apple"] == "" || r.Icons["desktop"] == "" || (r.Key != "local_start_failed" && r.Icons["android"] == "") {
			t.Errorf("%s: missing icon", r.Key)
		}
		for _, s := range r.Signals {
			if s == "" || signals[s] {
				t.Errorf("empty or duplicate signal %q", s)
			}
			signals[s] = true
		}
	}
	for k := range actions {
		if !reasons[k] {
			t.Errorf("missing reason %s", k)
		}
	}

	check := func(name string, enum []string, rows []wireCase) {
		missing := map[string]bool{}
		for _, code := range enum {
			if code == "" || missing[code] {
				t.Errorf("%s: empty or duplicate schema code %q", name, code)
			}
			missing[code] = true
		}
		for _, row := range rows {
			if !missing[row.Code] {
				t.Errorf("%s: duplicate or extra code %q", name, row.Code)
			}
			delete(missing, row.Code)
			var engineOlder, duringPairing string
			switch name + "." + row.Code {
			case "close.protocol_incompatible":
				engineOlder = "update_engine"
				if row.Outcome != "update_app" {
					t.Error("expected app update by default")
				}
			case "auth_status.pairing_required":
				duringPairing = "continue_pairing"
				if row.Outcome != "pair_again" {
					t.Error("expected existing device to pair again")
				}
			case "auth_status.session_process":
				if row.Outcome != "continue_session" {
					t.Error("expected session role transition")
				}
			case "close.revoked", "auth_status.no_certificate":
				if row.Outcome != "pair_again" {
					t.Errorf("%s %s: expected pair_again", name, row.Code)
				}
			default:
				if !reasons[row.Outcome] && !(name == "close" && row.Outcome == "reconnect") {
					t.Errorf("%s %s: invalid outcome %q", name, row.Code, row.Outcome)
				}
			}
			if row.EngineOlder != engineOlder || row.DuringPairing != duringPairing {
				t.Errorf("%s: wrong context overrides: %+v", name, row)
			}
		}
		for code := range missing {
			t.Errorf("%s: missing code %q", name, code)
		}
	}
	check("close", closeCode.Enum, table.Close)
	check("auth_status", auth.Properties.Reason.Enum, table.Auth)
}
