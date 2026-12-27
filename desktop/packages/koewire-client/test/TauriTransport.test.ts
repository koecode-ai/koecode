import { describe, expect, it } from "vitest";
import {
  type ChannelMessage,
  type TauriIpc,
  TauriTransport,
  TransportDialer,
  TransportError,
  type TransportEvent,
  noticeEvent,
} from "../src/index";

/** A fake of Tauri's IPC: records the commands and lets the test speak on each channel. */
class FakeIpc implements TauriIpc {
  readonly commands: { command: string; args: unknown; headers: Record<string, string> | undefined }[] = [];
  readonly channels: ((message: ChannelMessage) => void)[] = [];
  answers: Record<string, () => unknown> = {};

  async invoke<T>(command: string, args?: Record<string, unknown> | Uint8Array, options?: { headers: Record<string, string> }): Promise<T> {
    this.commands.push({ command, args, headers: options?.headers });
    return this.answers[command]?.() as T;
  }

  channel(onMessage: (message: ChannelMessage) => void): unknown {
    this.channels.push(onMessage);
    return { channel: this.channels.length - 1 };
  }
}

describe("TauriTransport", () => {
  it("opens with the target, the headers and a channel of its own", async () => {
    const ipc = new FakeIpc();
    const transport = new TauriTransport(ipc);
    const target = { kind: "unix", path: "/tmp/koe.sock" } as const;

    await transport.open("own", target, { headers: { "x-koe": "1" }, onEvent: () => {} });
    await transport.open("b", { kind: "candidate", engineId: "test", route: { kind: "direct", host: "h1", port: 9000 }, spkiSha256: "ab" }, { onEvent: () => {} });

    expect(ipc.commands).toEqual([
      { command: "plugin:koe-connections|open", args: { engineId: "own", target, headers: { "x-koe": "1" }, onEvent: { channel: 0 } }, headers: undefined },
      {
        command: "plugin:koe-connections|open",
        args: { engineId: "b", target: { kind: "candidate", engineId: "test", route: { kind: "direct", host: "h1", port: 9000 }, spkiSha256: "ab" }, onEvent: { channel: 1 } },
        headers: undefined,
      },
    ]);
  });

  it("gives the channel's frames and notices in order, and nothing after closed", async () => {
    const ipc = new FakeIpc();
    const events: TransportEvent[] = [];
    await new TauriTransport(ipc).open("own", { kind: "unix", path: "/s" }, { onEvent: (e) => events.push(e) });
    const say = ipc.channels[0]!;

    say({ type: "opened", transport: "unix" });
    say(new Uint8Array([1, 2]).buffer);
    say(new Uint8Array([3]));
    say({ type: "something_new" });
    say({ type: "closed", reason: { kind: "engine_closed", code: 1000, reason: "slow_consumer" } });
    say(new Uint8Array([4]).buffer);

    expect(events).toEqual([
      { type: "opened", transport: "unix" },
      { type: "frame", data: new Uint8Array([1, 2]) },
      { type: "frame", data: new Uint8Array([3]) },
      { type: "closed", reason: { kind: "engine_closed", code: 1000, reason: "slow_consumer" } },
    ]);
  });

  it("sends a frame as a raw body with the engine's id in a header", async () => {
    const ipc = new FakeIpc();
    const frame = new Uint8Array([0x81, 0xa1]);

    await new TauriTransport(ipc).send("engine-b", frame);

    expect(ipc.commands).toEqual([{ command: "plugin:koe-connections|send", args: frame, headers: { "koe-engine-id": "engine-b" } }]);
  });

  it("closes, and reads the certificates and the client's pin", async () => {
    const ipc = new FakeIpc();
    ipc.answers = {
      "plugin:koe-connections|close": () => true,
      "plugin:koe-connections|peer_certificates": () => ({ server: "AQID", client: "BAU=" }),
      "plugin:koe-connections|client_identity_spki": () => "c0ffee",
    };
    const transport = new TauriTransport(ipc);

    expect(await transport.close("b")).toBe(true);
    expect(await transport.peerCertificates("b")).toEqual({ server: new Uint8Array([1, 2, 3]), client: new Uint8Array([4, 5]) });
    expect(await transport.clientIdentitySpki()).toBe("c0ffee");
    expect(ipc.commands.map((c) => c.args)).toEqual([{ engineId: "b" }, { engineId: "b" }, undefined]);
  });

  it("turns a command's error into a TransportError with its kind", async () => {
    const ipc = new FakeIpc();
    ipc.answers = {
      "plugin:koe-connections|send": () => {
        throw { kind: "not_open", message: "no connection for b" };
      },
      "plugin:koe-connections|open": () => {
        throw "ipc broke";
      },
    };
    const transport = new TauriTransport(ipc);

    const notOpen = await transport.send("b", new Uint8Array()).catch((e: unknown) => e);
    expect(notOpen).toBeInstanceOf(TransportError);
    expect((notOpen as TransportError).kind).toBe("not_open");
    const broke = await transport.open("b", { kind: "unix", path: "/s" }, { onEvent: () => {} }).catch((e: unknown) => e);
    expect((broke as TransportError).kind).toBe("transport");
  });
});

describe("noticeEvent", () => {
  it("reads the core's notices", () => {
    expect(noticeEvent({ type: "opened", transport: "tcp", host: "10.0.0.2" })).toEqual({ type: "opened", transport: "tcp", host: "10.0.0.2" });
    expect(noticeEvent({ type: "forward_refused" })).toEqual({ type: "forward_refused" });
    expect(noticeEvent({ type: "closed", reason: { kind: "spki_mismatch", presented: "ab" } })).toEqual({
      type: "closed",
      reason: { kind: "spki_mismatch", presented: "ab" },
    });
  });

  it("keeps a reason it does not know as io, and ignores what is not a notice", () => {
    expect(noticeEvent({ type: "closed", reason: { kind: "new_kind" } })).toEqual({
      type: "closed",
      reason: { kind: "io", message: 'unknown close reason: {"kind":"new_kind"}' },
    });
    expect(noticeEvent({ type: "progress" })).toBeNull();
    expect(noticeEvent(7)).toBeNull();
  });
});

describe("candidate handles", () => {
  it("binds frames, certificates, close and loopback to independent handles of the same engine", async () => {
    const ipc = new FakeIpc();
    ipc.answers["plugin:koe-connections|peer_certificates"] = () => ({ server: "AQID", client: "BAU=" });
    const dialer = new TransportDialer(new TauriTransport(ipc));
    const pin = "ab".repeat(32);
    const direct = dialer.dialCandidate("remote", { kind: "direct", host: "a.test", port: 8888 }, pin);
    const forward = dialer.dialCandidate("remote", { kind: "forward", port: 3434 }, pin);
    expect(direct.handle).not.toBe(forward.handle);
    expect(ipc.commands[1]?.args).toMatchObject({
      engineId: forward.handle,
      target: { kind: "candidate", engineId: "remote", route: { kind: "forward", port: 3434 }, spkiSha256: pin },
    });
    ipc.channels[0]!({ type: "opened", transport: "tcp", host: "a.test" });
    ipc.channels[1]!({ type: "opened", transport: "forward" });
    const loser = await direct.opened;
    const winner = await forward.opened;
    direct.cancel();
    loser.close();
    await expect(loser.send(new Uint8Array())).rejects.toMatchObject({ kind: "not_open" });
    await expect(direct.adopt()).rejects.toMatchObject({ kind: "not_open" });
    await forward.adopt();
    await winner.send(new Uint8Array([1]));
    await winner.peerCertificates();
    await dialer.tunnelForward("remote", 4545);
    expect(ipc.commands.slice(2).map(c => c.headers ?? c.args)).toEqual([
      { engineId: direct.handle },
      { engineId: "remote", handle: forward.handle, port: null },
      { "koe-engine-id": forward.handle },
      { engineId: forward.handle },
      { engineId: "remote", handle: forward.handle, port: 4545 },
    ]);
  });

  it("closes a cancelled attempt even if the core accepts open late", async () => {
    const ipc = new FakeIpc();
    let closed!: () => void;
    const closing = new Promise<void>(resolve => { closed = resolve; });
    ipc.answers["plugin:koe-connections|close"] = closed;
    let accept!: () => void;
    ipc.answers["plugin:koe-connections|open"] = () => new Promise<void>(resolve => { accept = resolve; });
    const attempt = new TransportDialer(new TauriTransport(ipc)).dialCandidate("remote", { kind: "forward", port: 443 }, "ab".repeat(32));
    attempt.cancel();
    attempt.cancel();
    ipc.channels[0]!({ type: "opened", transport: "forward" });
    accept();
    await closing;
    ipc.channels[0]!({ type: "closed", reason: { kind: "requested" } });
    await expect(attempt.opened).rejects.toBeDefined();
    expect(ipc.commands.filter(c => c.command.endsWith("|close")).map(c => c.args)).toEqual([{ engineId: attempt.handle }]);
  });
});
