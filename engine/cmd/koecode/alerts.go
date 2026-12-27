// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// koecode alerts: the engine's alerts: the alert switches,
// each paired device's registration with KoeCode's
// push relay, and a test alert. Like koecode devices, it talks to the running engine over its
// local socket (alert.status, alert.test). Nothing printed carries a
// token, a key nor a permit.

import (
	"context"
	"fmt"
	"io"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/wire/koewire"
)

// alertsTestTimeout bounds koecode alerts test: the engine waits up to
// 100 s for the relay's answers.
const alertsTestTimeout = 2 * time.Minute

const alertsUsage = "usage: koecode alerts status | koecode alerts test"

// alertsCommand is `koecode alerts status | test`.
func alertsCommand(env *cliEnv, args []string) int {
	r := adminRun(env)
	fs := newLocalFlagSet(env, "alerts", &r.o.localFlags)
	fs.Usage = subcommandUsage(fs, alertsUsage)
	rest, err := parseArgs(fs, args)
	if err != nil {
		return 2
	}
	if len(rest) != 1 || (rest[0] != "status" && rest[0] != "test") {
		fmt.Fprintln(env.stderr, alertsUsage)
		return 2
	}
	sub := rest[0]
	timeout := adminTimeout
	if sub == "test" {
		timeout = alertsTestTimeout
	}
	return r.withEngine(timeout, func(ctx context.Context, a *client.Conn) int {
		if sub == "status" {
			st, err := client.Call(ctx, a, koewire.RPCAlertStatus, &koewire.AlertStatusParams{})
			if err != nil {
				return r.fail(err)
			}
			printAlertsStatus(env.stdout, st)
			return 0
		}
		fmt.Fprintln(env.stderr, "Sending a test alert…")
		res, err := client.Call(ctx, a, koewire.RPCAlertTest, &koewire.AlertTestParams{})
		if err != nil {
			return r.fail(err)
		}
		if printAlertsTest(env.stdout, res) {
			return 0
		}
		return 1
	})
}

// noRelayText is what a binary without the push relay gives the user.
const noRelayText = "This engine was built without KoeCode's push relay: devices get its alerts only while they are connected."

// printAlertsStatus prints alert.status: the user's switches, whether
// the engine has the relay, then each paired device's registration.
func printAlertsStatus(out io.Writer, st *koewire.AlertStatusResult) {
	if s := st.Settings; s != nil {
		fmt.Fprintln(out, "Alert switches (the same on every device):")
		fmt.Fprintf(out, "  Waiting for you   %s\n", switchText(s.NeedsYou, s.NeedsYouAt))
		if s.PlanFinished != nil && s.KoeMessage != nil && s.TurnEnded != nil {
			fmt.Fprintf(out, "  Plan finished     %s\n", switchText(*s.PlanFinished, s.PlanFinishedAt))
			fmt.Fprintf(out, "  Koe message       %s\n", switchText(*s.KoeMessage, s.KoeMessageAt))
			fmt.Fprintf(out, "  Session replied   %s\n", switchText(*s.TurnEnded, s.TurnEndedAt))
		}
		fmt.Fprintln(out)
	}
	if !st.Relay {
		fmt.Fprintln(out, noRelayText)
	} else {
		fmt.Fprintln(out, "Alerts through KoeCode's push relay, to every registered device")
	}
	fmt.Fprintln(out)
	fmt.Fprintf(out, "Devices (%d):\n", len(st.Devices))
	if len(st.Devices) == 0 {
		fmt.Fprintln(out, "  (none)")
	}
	for _, d := range st.Devices {
		name := strDeref(d.Name)
		if name == "" {
			name = "(no name)"
		}
		if d.Provider == nil {
			fmt.Fprintf(out, "  %s  %s  not registered\n", d.DeviceID, name)
			continue
		}
		channel := pushChannelText(*d.Provider, d.Environment)
		fmt.Fprintf(out, "  %s  %s  %s\n", d.DeviceID, name, channel)
		if d.RegisteredAt != nil {
			fmt.Fprintf(out, "    registered %s", formatMillis(*d.RegisteredAt))
		}
		if d.RelayPermit != nil && *d.RelayPermit {
			fmt.Fprintln(out, " · relay permit from the device")
		} else {
			fmt.Fprintln(out, " · no relay permit: alerts reach it only while it is connected, until the app gives the engine one")
		}
	}
	if !st.Relay {
		return
	}
	for _, d := range st.Devices {
		if d.Provider == nil {
			fmt.Fprintln(out, "\nA device not registered gets alerts only while it is connected: open the KoeCode app on it, connected to this engine, with notifications allowed.")
			return
		}
	}
}

// pushChannelText names a device's channel.
func pushChannelText(p koewire.PushProvider, env *koewire.ApnsEnvironment) string {
	switch p {
	case koewire.PushProviderApns:
		if env != nil && *env == koewire.ApnsEnvironmentDevelopment {
			return "APNs (development build)"
		}
		return "APNs"
	case koewire.PushProviderFcm:
		return "FCM"
	}
	return string(p)
}

// switchText says a switch of alerts and when it was last changed.
func switchText(on bool, at *int64) string {
	state := "off"
	if on {
		state = "on"
	}
	if at == nil {
		return state + " (default)"
	}
	return state + " · changed " + formatMillis(*at)
}

// printAlertsTest prints what became of the test alert on each device, and
// reports whether the relay pushed it to some device.
func printAlertsTest(out io.Writer, res *koewire.AlertTestResult) bool {
	pushed := false
	for _, d := range res.PushDeliveries {
		if d.Result == pushrelay.ResultSent {
			pushed = true
			fmt.Fprintf(out, "Sent to device %s through the push relay\n", d.DeviceID)
			continue
		}
		fmt.Fprintf(out, "Could not send to device %s through the push relay: %s\n", d.DeviceID, pushResultText(d.Result))
	}
	if len(res.PushDeliveries) == 0 {
		switch reason := strDeref(res.Reason); reason {
		case "no_relay":
			fmt.Fprintln(out, "Not sent. "+noRelayText)
		case pushrelay.ReasonNoDevices:
			fmt.Fprintln(out, "Not sent: no device is registered (open the KoeCode app on your phone, connected to this engine, with notifications allowed).")
		case "pending":
			fmt.Fprintln(out, "Not known yet: the relay is still being retried, and the engine will log what became of it.")
		default:
			fmt.Fprintf(out, "Not sent: %s\n", reason)
		}
	}
	return pushed
}

// pushResultText says a relay's result for a person.
func pushResultText(r string) string {
	switch r {
	case pushrelay.ResultNoPermit:
		return "the device has given this engine no relay permit; it gets alerts only while it is connected"
	case pushrelay.ResultNotEntitled:
		return "the relay does not admit this engine"
	case pushrelay.ResultUnreachable:
		return "the relay could not be reached"
	case pushrelay.ResultUnregistered:
		return "the device's token no longer works; the device registers again when it connects"
	case pushrelay.ResultInvalidPermit:
		return "the relay refused its permit; it gets alerts only while it is connected, until the app gives the engine a new one"
	case pushrelay.ResultRejected, pushrelay.ResultFailed:
		return "the relay, APNs or FCM refused it (" + r + ")"
	}
	return r
}

func strDeref[T ~string](p *T) string {
	if p == nil {
		return ""
	}
	return string(*p)
}
