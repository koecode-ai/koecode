import table from "../../../../assets/connection-notice/cases.json";
import { ConnectionError, type HostState } from "@koe/koewire-client";
import { type StartupFailure, projectConnection } from "@koe/state";
import { FakeHost, fakeHostInfo } from "@koe/testing";
import { createTexts, noticeActions } from "@koe/texts";
import type { CloseCode } from "@koecode/koewire";
import { expect, it } from "vitest";
import { connectionLabel, connectionPath, explainConnection } from "../src/engines/connectionNotice";

const { t } = createTexts("es");

function outcome(error: ConnectionError, dropped = false): HostState {
  if (error.forgetsHost) return { kind: "disconnected", error };
  if (!error.reconnect) return { kind: "incompatible", error };
  return { kind: "unreachable", error, retryInMs: 42, ...(dropped ? { dropped: true } : {}) };
}

function signal(name: string): HostState | StartupFailure {
  switch (name) {
    case "unreachable": case "Unreachable": return outcome(ConnectionError.unreachable());
    case "notPaired": return outcome(ConnectionError.unpaired("", "pairing_required"));
    case "revoked": return outcome(ConnectionError.fromClose("revoked", ""));
    case "certificateRejected": return outcome(ConnectionError.exhausted([ConnectionError.pinRejected()]));
    case "macNeedsUpdate": case "Incompatible.engine_older": return outcome(ConnectionError.hostTooOld(3));
    case "updateRequired": case "Incompatible.app_older": return outcome(ConnectionError.protocolIncompatible(""));
    case "engine_state_failed": return { state: "error", reason: { kind: "exited", message: "opaque" } };
    default: throw new Error(name);
  }
}

for (const row of table.reasons) {
  for (const name of row.signals) {
    it(`${name} offers ${row.action} for B regardless of focus or retry`, () => {
      const first = projectConnection(undefined, signal(name), 0);
      const again = projectConnection(first, { kind: "connecting" }, 1);
      expect(again.presentation).toBe(first.presentation);
      expect(again.presentation).toMatchObject({ state: "failed", key: row.key });
      const notice = explainConnection("b", "Studio", again.presentation, t)!;
      expect(notice).toMatchObject({
        engineId: "b", name: "Studio", title: row.title, advice: row.advice, icon: row.icons.desktop,
        primary: { action: row.action, label: t(noticeActions[row.action as keyof typeof noticeActions]) },
        secondary: { action: table.secondary_action, label: "Detalles del motor" }, autoRetry: row.auto_retry,
      });
      expect(notice.label).toContain(row.title);
      if (name === "notPaired") expect(notice.detail).toBeUndefined();
      else if (row.key === "pair_again") expect(notice.label).toContain(notice.detail);
      expect(connectionLabel("Studio", first.presentation, t)).toBe(notice.label);
    });
  }
}

const connected = projectConnection(undefined, {
  kind: "connected", host: undefined, transport: "unix", info: fakeHostInfo(new FakeHost("b")),
}, 0);

for (const row of table.close) {
  it(`authenticated close ${row.code}`, () => {
    const read = (max?: number) => projectConnection(connected, outcome(ConnectionError.fromClose(row.code as CloseCode, "opaque", max), true), 1).presentation;
    expect(read()).toMatchObject(row.outcome === "reconnect" ? { state: "reconnecting" } : { state: "failed", key: row.outcome });
    if (row.engine_older) expect(read(3)).toMatchObject({ key: row.engine_older });
  });
}

it("only offers details while attempting and nothing once connected", () => {
  for (const state of ["connecting", "reconnecting"] as const) {
    const notice = explainConnection("b", "Studio", { state }, t)!;
    expect(notice.primary).toBeUndefined();
    expect(notice.title).toBe(state === "connecting" ? "Conectando con el motor" : "Reconectando con el motor");
    expect(notice.advice).toBe("La conversación sigue aquí. Lo que envíes sale cuando vuelva.");
    expect(notice.secondary.action).toBe(table.secondary_action);
  }
  expect(explainConnection("b", "Studio", connected.presentation, t)).toBeNull();
});

it("only qualifies known paths and dates the last one from loss", () => {
  expect(connectionPath(undefined, t)).toBeNull();
  expect(connectionPath(connected.history, t)).toEqual({ title: "Conectado por", text: "Este equipo" });
  expect(connectionPath({ path: { transport: "tcp" } }, t)?.text).toBe("Conexión directa");
  expect(connectionPath({ path: { transport: "tcp", network: "lan" } }, t)?.text).toBe("Conexión directa · red local");
  expect(connectionPath({ path: { transport: "tcp", network: { vpn: "Test" } } }, t)?.text).toBe("Conexión directa · Test");
  expect(connectionPath({ path: { transport: "forward" } }, t)?.text).toBe("Desde cualquier red");
  expect(connectionPath({ path: { transport: "forward", peer: "direct" } }, t)?.text).toBe("Desde cualquier red · directo");
  const history = { path: { transport: "forward", peer: "relay" }, lostAt: 100 } as const;
  expect(connectionPath(history, t, 120100)).toEqual({ title: "Última conexión", text: "Desde cualquier red · por relé · hace 2 min" });
  expect(connectionPath(history, createTexts("en").t, 101)?.text).toContain("relay");
});
