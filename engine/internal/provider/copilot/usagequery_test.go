// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAccountQuota(t *testing.T) {
	const fields = `"entitlementRequests":200,"resetDate":"2032-03-01T00:00:00.000Z"`
	for _, tc := range []struct {
		name, pools string
		want        float64
	}{
		{"credits", `"chat":{"tokenBasedBilling":true,"remainingPercentage":62.5,` + fields + `},"premium_interactions":{"remainingPercentage":17,` + fields + `}`, 37.5},
		{"exhausted", `"premium_interactions":{"hasQuota":false,"remainingPercentage":0,` + fields + `}`, 100},
		{"unlimited", `"premium_interactions":{"isUnlimitedEntitlement":true,"remainingPercentage":100,` + fields + `}`, -1},
		{"no percentage", `"premium_interactions":{` + fields + `}`, -1},
		{"no reset", `"chat":{"tokenBasedBilling":true,"entitlementRequests":10,"remainingPercentage":60}`, -1},
		{"missing entitlement", `"premium_interactions":{"remainingPercentage":50,"resetDate":"2032-03-01T00:00:00Z"}`, -1},
		{"no pools", "", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := func(body string) string { return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body) }
			reply := frame(`{"method":"event"}`) + frame(`{"jsonrpc":"2.0","id":1,"result":{"quotaSnapshots":{`+tc.pools+`}}}`)
			var sent strings.Builder
			r, err := quota(strings.NewReader(reply), &sent)
			if err != nil || sent.String() != frame(`{"jsonrpc":"2.0","id":1,"method":"account.getQuota","params":{}}`) {
				t.Fatal(err, sent.String())
			}
			if tc.want < 0 {
				if len(r.Windows) != 0 {
					t.Fatal(r)
				}
				return
			}
			if len(r.Windows) != 1 {
				t.Fatal(r)
			}
			w := r.Windows[0]
			if w.ID != "monthly" || w.DurationMins != 0 || *w.UsedPercent != tc.want || !w.ResetsAt.Equal(time.Date(2032, 3, 1, 0, 0, 0, 0, time.UTC)) {
				t.Fatal(w)
			}
		})
	}
}

func TestQuotaUnavailable(t *testing.T) {
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"unknown method"}}`,
		`{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"signed out"}}`,
	} {
		reply := fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
		r, err := quota(strings.NewReader(reply), &strings.Builder{})
		if err != nil || len(r.Windows) != 0 {
			t.Fatal(r, err)
		}
	}
}
