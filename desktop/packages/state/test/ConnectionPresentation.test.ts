import table from "../../../../assets/connection-notice/cases.json";
import { ConnectionError, type HostState, StateValue } from "@koe/koewire-client";
import { FakeHost, FakeLink, fakeHostInfo } from "@koe/testing";
import { expect, it } from "vitest";
import { ClientStore, type ConnectionSnapshot, type EngineLinkEntry, projectConnection } from "../src/index";

const live = { kind: "connected", transport: "tcp", host: undefined, info: fakeHostInfo(new FakeHost("a"), "tcp") } as const;

function signal(name: string): HostState {
  switch (name) {
    case "attempt": case "retry": case "candidate_failed": return { kind: "connecting" };
    case "connected": case "resume_open": return live;
    case "suspend": return { kind: "disconnected", error: null };
    case "abandon": return { kind: "disconnected", error: null, abandoned: true };
    case "reconnect": return { kind: "unreachable", error: ConnectionError.connectionLost(""), retryInMs: 200, dropped: true };
    case "unreachable": case "Unreachable": return { kind: "unreachable", error: ConnectionError.unreachable(), retryInMs: 200 };
    case "revoked": case "notPaired": return { kind: "disconnected", error: ConnectionError.unpaired("", name === "revoked" ? name : "pairing_required") };
    case "certificateRejected": return { kind: "incompatible", error: ConnectionError.exhausted([ConnectionError.pinRejected()]) };
    default: throw new Error(name);
  }
}

for (const sequence of table.transitions) {
  it(sequence.id, () => {
    let previous: ConnectionSnapshot | undefined;
    for (const step of sequence.steps) {
      const current: ConnectionSnapshot = projectConnection(previous, signal(step.signal), 12);
      const value = current.presentation;
      expect(value !== previous?.presentation, step.signal).toBe(step.announce);
      expect(value.state).toBe(step.state);
      expect(value.state === "failed" ? value.key : undefined).toBe(step.reason);
      expect(value.state === "failed" ? value.detail : undefined).toBe("detail" in step ? step.detail : undefined);
      previous = current;
    }
  });
}

it("keeps each pairing's last authenticated path through retries, rejects stale samples and forgets replacements", () => {
  const entry = (engineId: string) => ({ engineId, name: engineId, kind: "remote" as const, link: new FakeLink(new FakeHost(engineId)) });
  const a = entry("a"), b = entry("b");
  const entries = new StateValue<readonly EngineLinkEntry[]>([a, b]);
  const client = new ClientStore(entries);
  const store = client.store("b")!;
  const read = () => client.state.value.engine("b")!.snapshot;
  expect(read().history).toBeUndefined();
  a.link.state.set(live);
  const focused = client.state.value.engine("a");
  b.link.state.set(live);
  store.recordPath(live, { transport: "tcp", network: { vpn: "Test" } });
  b.link.state.set(signal("reconnect"));
  expect(read().presentation.state).toBe("reconnecting");
  const past = read().history;
  expect(past).toEqual({ path: { transport: "tcp", network: { vpn: "Test" } }, lostAt: expect.any(Number) });
  b.link.state.set(signal("unreachable"));
  const failure = read().presentation;
  b.link.state.set(signal("retry"));
  b.link.state.set(signal("suspend"));
  expect(read().presentation).toBe(failure);
  expect(read().history).toBe(past);
  const next = { ...live, transport: "forward" as const };
  b.link.state.set(next);
  expect(read().history).toEqual({ path: { transport: "forward" } });
  store.recordPath(next, { transport: "forward", peer: "direct" });
  store.recordPath(next, { transport: "forward", peer: "relay" });
  store.recordPath(live, { transport: "tcp", network: "lan" });
  expect(read().history).toEqual({ path: { transport: "forward", peer: "relay" } });
  entries.set([a, entry("b")]);
  b.link.state.set(signal("revoked"));
  expect(read()).toEqual({ presentation: { state: "connecting" } });
  expect(client.state.value.engine("a")).toBe(focused);
  client.close();
});

it("samples on adoption, supersedes slow reads, drops unknown qualifiers and never queries a forward's interface", async () => {
  const link = new FakeLink(new FakeHost("engine"));
  const samples: Array<(name: string | null) => void> = [];
  const client = new ClientStore(new StateValue<readonly EngineLinkEntry[]>([{
    engineId: "engine", name: "test", kind: "remote",
    link: Object.assign(link, { directNetwork: () => new Promise<string | null>(resolve => samples.push(resolve)) }),
  }]));
  const store = client.store("engine")!;
  try {
    link.state.set(live);
    const path = () => store.snapshot.value.history?.path;
    expect(samples).toHaveLength(1);
    const fresh = store.refreshPath();
    samples[1]!("Tailscale");
    await fresh;
    samples[0]!("lan");
    await Promise.resolve();
    expect(path()).toEqual({ transport: "tcp", network: { vpn: "Tailscale" } });
    for (const name of ["lan", "unknown", null]) {
      const reading = store.refreshPath();
      samples.at(-1)!(name);
      await reading;
      expect(path()).toEqual(name === "lan" ? { transport: "tcp", network: name } : { transport: "tcp" });
    }
    const late = store.refreshPath();
    link.state.set({ ...live, transport: "forward" });
    await store.refreshPath();
    expect(samples).toHaveLength(6);
    samples.at(-1)!("ZeroTier");
    await late;
    expect(path()).toEqual({ transport: "forward" });
  } finally {
    client.close();
  }
});

it("samples the live bridge, clears rejected evidence and freezes the last path on loss", async () => {
  const link = new FakeLink(new FakeHost("engine"));
  let peer: "direct" | "relay" | null = "relay";
  const client = new ClientStore(new StateValue<readonly EngineLinkEntry[]>([{
    engineId: "engine", name: "test", kind: "remote",
    link: Object.assign(link, { forwardPeer: async () => {
      if (!peer) throw new Error("not_found");
      return peer;
    } }),
  }]));
  const store = client.store("engine")!;
  const path = () => store.snapshot.value.history?.path;
  try {
    link.state.set({ ...live, transport: "forward" });
    await Promise.resolve();
    await Promise.resolve();
    expect(path()).toEqual({ transport: "forward", peer: "relay" });
    peer = null;
    await store.refreshPath();
    expect(path()).toEqual({ transport: "forward" });
    peer = "direct";
    await store.refreshPath();
    peer = "relay";
    const late = store.refreshPath();
    link.state.set(signal("reconnect"));
    await late;
    expect(path()).toEqual({ transport: "forward", peer: "direct" });
    expect(store.snapshot.value.history?.lostAt).toEqual(expect.any(Number));
  } finally {
    client.close();
  }
});
