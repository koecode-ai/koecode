import notices from "../../../../assets/connection-notice/cases.json";
import type { AuthStatus, CloseCode } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ConnectionError, KoeWireSession, connectionNotice } from "../src/index";
import { TestPipe, authStatus, sessionContext, welcome } from "./support";

const table = notices as {
  reasons: { key: string; auto_retry: boolean }[];
  close: { code: CloseCode; outcome: string; engine_older?: string }[];
  auth_status: { code: NonNullable<AuthStatus["reason"]>; outcome: string; during_pairing?: string }[];
};

function check(error: ConnectionError, outcome: string) {
  const key = outcome === "reconnect" ? "unreachable" : outcome;
  const row = table.reasons.find(r => r.key === key)!;
  expect(connectionNotice(error)).toEqual({ key, autoRetry: row.auto_retry });
  expect(error.reconnect).toBe(row.auto_retry);
}

describe("structured connection signals", () => {
  for (const message of ["revoked protocol_incompatible", "no_certificate", "任意"]) {
    it(`ignores diagnostic wording: ${message}`, () => {
      for (const row of table.close) {
        check(ConnectionError.fromClose(row.code, message), row.outcome);
        if (row.engine_older) check(ConnectionError.fromClose(row.code, message, 3), row.engine_older);
      }
      for (const kind of ["io", "unreachable", "rejected", "tls"] as const) {
        check(ConnectionError.fromCloseReason({ kind, message }), "unreachable");
      }
      check(ConnectionError.fromCloseReason({ kind: "engine_closed", code: 1008, reason: message }), "unreachable");
      expect(connectionNotice({ state: "error", reason: { kind: "launch_failed", message } })).toEqual({
        key: "local_start_failed", autoRetry: false,
      });
    });
  }

  it("handles a close before hello without logging peer text", async () => {
    const pipe = new TestPipe({ type: "close", code: "revoked", message: "private-token" });
    const logs: unknown[] = [];
    const opening = KoeWireSession.open(await pipe.client(), { ...sessionContext(), logger: (...args) => logs.push(args) });
    await expect(opening).rejects.toMatchObject({ code: "revoked", reconnect: false, forgetsHost: true });
    expect(JSON.stringify(logs)).not.toContain("private-token");
  });

  it("only reports certificate rejection after all pins failed", () => {
    const pin = ConnectionError.fromCloseReason({ kind: "spki_mismatch" });
    check(ConnectionError.exhausted([pin, pin]), "pair_again");
    check(ConnectionError.exhausted([pin, ConnectionError.connectionLost("revoked")]), "unreachable");
  });

  for (const row of table.auth_status) {
    for (const mode of ["paired", "pairing"] as const) {
      it(`${row.code} in ${mode}`, async () => {
        const pipe = new TestPipe({ ...authStatus(false), reason: row.code });
        const outcome = mode === "pairing" ? row.during_pairing ?? row.outcome : row.outcome;
        const opening = KoeWireSession.open(await pipe.client(), sessionContext({ mode }));
        if (outcome === "continue_pairing") {
          await pipe.acceptHello(welcome({ authenticated: false }));
          (await opening).close();
        } else {
          const error = await opening.catch(e => e);
          expect(error).toBeInstanceOf(ConnectionError);
          // A session process has its own role. A desktop app cannot continue as that role.
          if (outcome === "continue_session") expect(error.kind).toBe("protocol_violation");
          else check(error, outcome);
          expect(await pipe.poll()).toBeNull();
        }
      });
    }
  }

  it("compares both bounds before authentication, ignoring release versions", async () => {
    for (const [min, max, outcome] of [[4, 4, "update_engine"], [6, 7, "update_app"]] as const) {
      const pipe = new TestPipe({ ...authStatus(false, max), minProtocolVersion: min, appVersion: "5" });
      check(await KoeWireSession.open(await pipe.client(), sessionContext()).catch(e => e), outcome);
    }
    const pipe = new TestPipe({ ...authStatus(true, 5), appVersion: "1" });
    void pipe.acceptHello(welcome());
    (await KoeWireSession.open(await pipe.client(), sessionContext())).close();
  });
});
