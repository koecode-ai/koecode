// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The subcommands of `koecode client` about pairing: pair with an engine,
// the engines this client paired with, and the engine's paired devices.

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"koecode.ai/engine/internal/client"
)

func clientPair(cc *cliRun, args []string) int {
	fs := cc.flags("pair")
	host := fs.String("host", "", "engine's host[:port] (PIN pairing, as the iPhone)")
	pin := fs.String("pin", "", "PIN shown by `koecode pair`")
	pos, ok := cc.parse(fs, args, 0, 1)
	if !ok {
		return 2
	}
	if (len(pos) == 1) == (*host != "" || *pin != "") || (len(pos) == 0 && (*host == "" || *pin == "")) {
		fmt.Fprintln(cc.env.stderr, "give either a koecode://pair link or --host and --pin")
		return 2
	}
	cfg, err := cc.config()
	if err != nil {
		return cc.fail(err)
	}
	ctx, cancel := cc.context(clientTimeout)
	defer cancel()
	var e client.Engine
	if len(pos) == 1 {
		e, err = client.PairLink(ctx, cfg, pos[0], cc.o.deviceName, version)
	} else {
		e, err = client.PairPIN(ctx, cfg, *host, *pin, cc.o.deviceName, version)
	}
	if err != nil {
		return cc.fail(err)
	}
	return cc.output(e, func(w io.Writer) {
		fmt.Fprintf(w, "Paired with «%s» (engine_id %s) at %s as device %s\n", e.Name, e.EngineID, strings.Join(e.Addrs(), ", "), e.DeviceID)
		fmt.Fprintf(w, "Use it with --engine %q\n", e.Name)
	})
}

func clientEngines(cc *cliRun, args []string) int {
	fs := cc.flags("engines")
	if _, ok := cc.parse(fs, args, 0, 0); !ok {
		return 2
	}
	cfg, err := cc.config()
	if err != nil {
		return cc.fail(err)
	}
	list, err := cfg.Engines()
	if err != nil {
		return cc.fail(err)
	}
	if list == nil {
		list = []client.Engine{}
	}
	return cc.output(list, func(w io.Writer) {
		if len(list) == 0 {
			fmt.Fprintln(w, "No engine paired.")
			return
		}
		tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tENGINE ID\tADDRESSES\tPAIRED")
		for _, e := range list {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", e.Name, e.EngineID, strings.Join(e.Addrs(), ", "), e.PairedAt.Local().Format(time.DateTime))
		}
		tw.Flush()
	})
}

func clientDevices(cc *cliRun, args []string) int {
	fs := cc.flags("devices")
	if _, ok := cc.parse(fs, args, 0, 0); !ok {
		return 2
	}
	return cc.withEngine(clientTimeout, func(ctx context.Context, conn *client.Conn) int {
		list, err := conn.Devices(ctx)
		if err != nil {
			return cc.fail(err)
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].PairedAt < list[j].PairedAt })
		return cc.output(list, func(w io.Writer) {
			if len(list) == 0 {
				fmt.Fprintln(w, "No paired devices.")
				return
			}
			tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tNAME\tKIND\tSTATE\tPAIRED")
			for _, d := range list {
				kind, state := "", "offline"
				if d.Client != nil {
					kind = string(d.Client.Kind)
				}
				if d.Connected {
					state = "connected"
				}
				paired := time.UnixMilli(d.PairedAt).Format(time.DateTime)
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", d.DeviceID, d.Name, kind, state, paired)
			}
			tw.Flush()
		})
	})
}

func clientRevoke(cc *cliRun, args []string) int {
	fs := cc.flags("revoke")
	pos, ok := cc.parse(fs, args, 1, 1)
	if !ok {
		return 2
	}
	return cc.withEngine(clientTimeout, func(ctx context.Context, conn *client.Conn) int {
		d, err := conn.Revoke(ctx, pos[0])
		if err != nil {
			return cc.fail(err)
		}
		return cc.output(map[string]any{"device_id": d.DeviceID, "name": d.Name, "revoked": true}, func(w io.Writer) {
			fmt.Fprintf(w, "Device «%s» (%s) revoked.\n", d.Name, d.DeviceID)
		})
	})
}
