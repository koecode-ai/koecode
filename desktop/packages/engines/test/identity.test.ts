import { describe, expect, it } from "vitest";
import { type EnginesIpc, type IdentityStatus, identityStatus, identityWarning, replaceLostIdentity } from "../src/identity";

function ipcAnswering(status: IdentityStatus): { ipc: EnginesIpc; calls: string[] } {
  const calls: string[] = [];
  const ipc = (async (command: string) => {
    calls.push(command);
    return status;
  }) as EnginesIpc;
  return { ipc, calls };
}

describe("the client identity's status", () => {
  it("is asked to the crate on every call, so a retry after unlocking reads it again", async () => {
    const { ipc, calls } = ipcAnswering({ storage: "keyring", state: "ready" });
    expect(await identityStatus(ipc)).toEqual({ storage: "keyring", state: "ready" });
    await identityStatus(ipc);
    expect(calls).toEqual(["identity_status", "identity_status"]);
  });

  it("warns when the identity is in the fallback file, and when the keyring refuses", () => {
    expect(identityWarning({ storage: "keyring", state: "ready" })).toBeNull();
    expect(identityWarning({ storage: "keyring", state: "none" })).toBeNull();
    expect(identityWarning(null)).toBeNull();
    expect(identityWarning({ storage: "file", state: "ready" })).toBe("engines_identity_in_file");
    expect(identityWarning({ storage: "file", state: "none" })).toBe("engines_identity_in_file");
    expect(identityWarning({ storage: "keyring", state: "unreadable" })).toBe("engines_identity_unreadable");
    expect(identityWarning({ storage: "keyring", state: "lost" })).toBe("engines_identity_lost");
  });

  it("another one in place of a lost one is asked to the crate", async () => {
    const { ipc, calls } = ipcAnswering({ storage: "keyring", state: "lost" });
    await replaceLostIdentity(ipc);
    expect(calls).toEqual(["replace_lost_identity"]);
  });

  it("is null outside Tauri, where there is no core", async () => {
    expect(await identityStatus()).toBeNull();
  });
});
