/*
 * Pairing a remote engine from end to end, by link and by PIN, against the fake engine behind the in-memory transport:
 * what the app shows before sending anything, what it stores, what it never sends, and the retries the engine allows.
 */
import { ConnectionError, OWN_ENGINE_ID, PairingLinkError, type PairedEngine, Spki, hexToBytes } from "@koe/koewire-client";
import { base64Encode } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { type EnginesIpc, probeErrorOf, tauriCertificateProbe } from "../src/index";
import {
  ADDRESS,
  ENGINE_CERTIFICATE,
  ENGINE_SPKI,
  HOST,
  MITM_CERTIFICATE,
  MITM_SPKI,
  NOWHERE,
  PORT,
  connectionError,
  failure,
  forwardRig,
  pinRig,
} from "./pairingSupport";

const link = (token: string, fp = ENGINE_SPKI) => `koecode://pair?h=${HOST},192.168.9.9&p=${PORT}&fp=${fp}&t=${token}&n=Studio%20box`;

/** Whether `needle` (ASCII) is anywhere in `bytes`. */
function contains(bytes: Uint8Array, needle: string): boolean {
  const n = new TextEncoder().encode(needle);
  outer: for (let i = 0; i + n.length <= bytes.length; i++) {
    for (let j = 0; j < n.length; j++) if (bytes[i + j] !== n[j]) continue outer;
    return true;
  }
  return false;
}

describe("pairing by link", () => {
  it("shows the engine's name, first address and short fingerprint before sending anything", async () => {
    const { engine, pairing } = await pinRig();
    const { token } = engine.openPairing();
    const preview = pairing.preview(link(token));
    expect(preview).toMatchObject({ name: "Studio box", host: HOST, port: PORT, known: null });
    expect(preview.fingerprint).toBe(Spki.shortFingerprint(hexToBytes(ENGINE_SPKI)));
    expect(preview.fingerprint).toMatch(/^[0-9A-F]{4}( [0-9A-F]{4}){3}$/);
    expect(engine.connections, "nothing was sent").toHaveLength(0);
    // Without `n`, the first address names it.
    expect(pairing.preview(`koecode://pair?h=${HOST}&fp=${ENGINE_SPKI}&t=x`).name).toBe(HOST);
  });

  it("a text that is not a pairing link is a link error, and it never goes to the log", async () => {
    const { pairing, logger } = await pinRig();
    for (const text of ["https://example.com/pair?t=secret", "koecode://pair?h=a&t=secret", "koecode://other?h=a&fp=" + ENGINE_SPKI + "&t=secret"]) {
      expect(() => pairing.preview(text)).toThrow(PairingLinkError);
    }
    expect(logger.lines.join("\n")).not.toContain("secret");
  });

  it("claims with the token, as the machine's name and as desktop_app, and stores the engine pinned to fp", async () => {
    const { engine, registry, pairing, logger } = await pinRig();
    const { token } = engine.openPairing();

    const result = await pairing.pairLink(pairing.preview(link(token)).link);

    expect(result.kind).toBe("paired");
    expect(result.engine).toEqual({
      kind: "remote",
      id: engine.engine.engineId,
      name: "studio",
      hosts: [HOST, "192.168.9.9"],
      routes: { version: 1, source: "link", rows: [HOST, "192.168.9.9"].map(host => ({ host, port: PORT })) },
      port: PORT,
      spkiPin: ENGINE_SPKI,
      deviceId: expect.any(String),
      addedAt: 42,
      lastConnectedAt: 42,
    });
    expect(registry.engines.map((e) => e.id)).toEqual([engine.engine.engineId]);
    const connection = engine.connections[0]!;
    expect(connection.pairedAs).toBe("dev-laptop");
    expect(connection.hello?.client.kind).toBe("desktop_app");
    expect(connection.isOpen, "the pairing connection is closed after").toBe(false);
    expect(logger.lines.join("\n")).not.toContain(token);
  });

  it("a link whose fp is not the engine's is pin_rejected and the token is never sent", async () => {
    const { engine, registry, pairing } = await pinRig();
    const { token } = engine.openPairing();
    const error = await connectionError(pairing.pairLink(pairing.preview(link(token, MITM_SPKI).replace(",192.168.9.9", "")).link));
    expect(error.kind).toBe("pin_rejected");
    expect(engine.connections, "the engine never saw the token").toHaveLength(0);
    expect(engine.pairingWindow?.token).toBe(token);
    expect(registry.engines).toEqual([]);
  });

  it("the own engine's link adds nothing and says it is the own engine", async () => {
    const { engine, registry, pairing } = await pinRig({ engineId: "own-engine-id" });
    registry.markConnected(OWN_ENGINE_ID, 1, "studio", "own-engine-id");
    const { token } = engine.openPairing();
    const result = await pairing.pairLink(pairing.preview(link(token)).link);
    expect(result).toEqual({ kind: "known", engine: registry.own });
    expect(registry.engines).toEqual([]);
    expect(engine.pairingWindow).toBeNull();
  });

  it("an engine already in the registry that trusts this client is claimed once and not added twice", async () => {
    const { engine, registry, pairing } = await pinRig();
    registry.upsert({ id: engine.engine.engineId, name: "studio", hosts: [HOST], port: PORT, spkiPin: ENGINE_SPKI, addedAt: 7 });
    engine.paired = true;
    const { token } = engine.openPairing();
    expect(pairing.preview(link(token)).known?.id).toBe(engine.engine.engineId);

    const result = await pairing.pairLink(pairing.preview(link(token)).link);

    expect(result.kind).toBe("known");
    expect(result.engine.id).toBe(engine.engine.engineId);
    expect(registry.engines).toHaveLength(1);
    expect((registry.engines[0] as PairedEngine).addedAt).toBe(7);
    expect(engine.calls.map(c => c.rpc.method)).toEqual(["pairing.claim"]);
  });

  it("an engine that already trusts this client is claimed once", async () => {
    const { engine, registry, pairing } = await pinRig();
    engine.paired = true;
    const result = await pairing.pairLink(pairing.preview(link(engine.openPairing().token)).link);
    expect(result.kind).toBe("paired");
    expect(result.engine.id).toBe(engine.engine.engineId);
    expect(engine.calls.map(c => c.rpc.method)).toEqual(["pairing.claim"]);
    expect(registry.engines).toHaveLength(1);
  });

  it("a registered engine that forgot this client is claimed again and stays one entry", async () => {
    const { engine, registry, pairing } = await pinRig();
    registry.upsert({ id: engine.engine.engineId, name: "old", hosts: ["192.168.1.2"], port: PORT, spkiPin: ENGINE_SPKI, addedAt: 7 });
    const { token } = engine.openPairing();
    const result = await pairing.pairLink(pairing.preview(link(token)).link);
    expect(result.kind).toBe("paired");
    expect(registry.engines).toHaveLength(1);
    expect(registry.engines[0]).toMatchObject({ name: "studio", hosts: [HOST, "192.168.9.9"], addedAt: 7 });
    expect(engine.pairingWindow, "the token was used").toBeNull();
  });
});

describe("pairing by link with a remote access address", () => {
  const remoteLink = (token: string, o: { hosts?: string; fp?: string; name?: boolean } = {}) =>
    `koecode://pair?${o.hosts === "" ? "" : `h=${o.hosts ?? NOWHERE}&`}p=${PORT}&fp=${o.fp ?? ENGINE_SPKI}&t=${token}${o.name === false ? "" : "&n=Studio%20box"}&tc=${ADDRESS}`;

  it("the preview says remote access, never the address, and sends nothing, not even to the own engine", async () => {
    const rig = await forwardRig();
    const { token } = rig.engine.openPairing();
    const preview = rig.pairing.preview(remoteLink(token));
    expect(preview).toMatchObject({ name: "Studio box", host: NOWHERE, port: PORT, remoteAccess: true, known: null });
    expect(JSON.stringify(preview)).not.toContain(ADDRESS);
    // With no host and no name, there is nothing to name it by.
    const bare = rig.pairing.preview(remoteLink(token, { hosts: "", name: false }));
    expect(bare).toMatchObject({ name: null, host: null, remoteAccess: true });
    expect(rig.pairing.preview(link(token)).remoteAccess).toBe(false);
    await rig.transport.settle();
    expect(rig.engine.connections, "nothing was sent").toHaveLength(0);
    expect(rig.remote.forwardsOpened, "no forward was asked for").toEqual([]);
  });

  it("whose hosts do not answer pairs through the own engine's forward, stores the address and closes the forward", async () => {
    const rig = await forwardRig();
    const { token } = rig.engine.openPairing();

    const result = await rig.pairing.pairLink(rig.pairing.preview(remoteLink(token, { hosts: `${NOWHERE},box.ts.net,${NOWHERE}` })).link);
    await rig.transport.settle();

    expect(result.kind).toBe("paired");
    expect(result.engine).toMatchObject({ kind: "remote", id: rig.engine.engine.engineId, hosts: [NOWHERE, "box.ts.net", NOWHERE], spkiPin: ENGINE_SPKI, tailcat: ADDRESS });
    expect(rig.registry.directRoutes(result.engine.id)).toEqual([NOWHERE, "box.ts.net"].map(host => ({ host, port: PORT })));
    expect(rig.remote.forwardsOpened.map((f) => f.address)).toEqual([ADDRESS]);
    expect(rig.engine.connections[0]!.pairedAs).toBe("dev-laptop");
    expect(rig.remote.openForwards, "the pairing's forward is closed after").toEqual([]);
    const log = rig.logger.lines.join("\n");
    expect(log).not.toContain(ADDRESS);
    expect(log).not.toContain(token);
  });

  it("with no host at all (an engine with --listen none) pairs only through the forward", async () => {
    const rig = await forwardRig();
    const { token } = rig.engine.openPairing();
    const result = await rig.pairing.pairLink(rig.pairing.preview(remoteLink(token, { hosts: "", name: false })).link);
    expect(result.engine).toMatchObject({ hosts: [], tailcat: ADDRESS, name: "studio" });
    expect(rig.registry.engines).toHaveLength(1);
  });

  it("whose host answers pairs by the host, asks for no forward, and still stores the address", async () => {
    const rig = await forwardRig();
    const { token } = rig.engine.openPairing();
    const result = await rig.pairing.pairLink(rig.pairing.preview(remoteLink(token, { hosts: HOST })).link);
    await rig.transport.settle();
    expect(result.engine).toMatchObject({ hosts: [HOST], tailcat: ADDRESS });
    expect(rig.remote.forwardsOpened).toEqual([]);
  });

  it("whose engine is not the one of fp through the forward is pin_rejected, the token is never sent, the forward closes", async () => {
    const rig = await forwardRig();
    const { token } = rig.engine.openPairing();
    const error = await connectionError(rig.pairing.pairLink(rig.pairing.preview(remoteLink(token, { hosts: "", fp: MITM_SPKI })).link));
    await rig.transport.settle();
    expect(error.kind).toBe("pin_rejected");
    expect(rig.engine.connections).toHaveLength(0);
    expect(rig.registry.engines).toEqual([]);
    expect(rig.remote.openForwards).toEqual([]);
  });

  it("with no host and an own engine that cannot give a forward, it is unreachable at once and nothing is sent", async () => {
    const rig = await forwardRig({ access: false });
    const { token } = rig.engine.openPairing();
    const error = await connectionError(rig.pairing.pairLink(rig.pairing.preview(remoteLink(token, { hosts: "" })).link));
    expect(error.kind).toBe("unreachable");
    expect(rig.engine.connections).toHaveLength(0);
    // With a host, it is a plain link: its hosts only.
    const viaHost = await rig.pairing.pairLink(rig.pairing.preview(remoteLink(token, { hosts: HOST })).link);
    expect(viaHost.engine).toMatchObject({ hosts: [HOST], tailcat: ADDRESS });
  });

  it("the own engine's link with an address is the own engine, as today", async () => {
    const rig = await forwardRig();
    rig.registry.markConnected(OWN_ENGINE_ID, 1, "studio", rig.engine.engine.engineId);
    const { token } = rig.engine.openPairing();
    const result = await rig.pairing.pairLink(rig.pairing.preview(remoteLink(token, { hosts: HOST })).link);
    expect(result).toEqual({ kind: "known", engine: rig.registry.own });
    expect(rig.registry.engines).toEqual([]);
  });
});

describe("pairing by PIN", () => {
  it("shows the fingerprint of the certificate seen on first use, then pairs by the exchange with that SPKI pinned", async () => {
    const { transport, engine, pins, registry, pairing, probes, logger } = await pinRig();
    const pin = pins.open("482913");

    const started = await pairing.startPin(` ${HOST} `, PORT);
    expect(probes).toEqual([`${HOST}:${PORT}`]);
    expect(started.fingerprint).toBe(Spki.shortFingerprint(hexToBytes(ENGINE_SPKI)));
    expect(started.engineName).toBe("studio");
    expect(started.alreadyPaired).toBe(false);

    const result = await started.claim(pin);

    expect(result.kind).toBe("paired");
    expect(result.engine).toMatchObject({ kind: "remote", id: engine.engine.engineId, name: "studio", hosts: [HOST], port: PORT, spkiPin: ENGINE_SPKI });
    expect(registry.engines).toHaveLength(1);
    expect(pins.exchanges[0]!.params.deviceName).toBe("dev-laptop");
    expect(pins.exchanges[0]!.params.client.kind).toBe("desktop_app");
    expect(engine.connections[0]!.pairedAs).toBe("dev-laptop");
    // The PIN never travels, in any form, and is never logged.
    const digits = new TextEncoder().encode(pin);
    const forms = [pin, base64Encode(digits), base64Encode(digits).replace(/=+$/, "")];
    for (const { frame } of transport.sent) for (const form of forms) expect(contains(frame, form)).toBe(false);
    for (const line of logger.lines) expect(line).not.toContain(pin);
    expect(engine.connections[0]!.isOpen, "the pairing connection is closed after").toBe(false);
  });

  it("a wrong PIN stores nothing and the same connection takes the next attempt", async () => {
    const { engine, pins, registry, pairing } = await pinRig();
    pins.open("123456");
    const started = await pairing.startPin(HOST, PORT);

    const error = await connectionError(started.claim("000000"));
    expect(error.kind).toBe("invalid_credentials");
    expect(registry.engines).toEqual([]);

    const result = await started.claim("123456");
    expect(result.kind).toBe("paired");
    expect(engine.connections, "one connection for both attempts").toHaveLength(1);
    expect(pins.exchanges).toHaveLength(2);
  });

  it("five wrong PINs close the window: pairing_closed; an engine that blocks says too_many_attempts", async () => {
    const { pins, registry, pairing } = await pinRig();
    pins.open("123456");
    const started = await pairing.startPin(HOST, PORT);
    for (let i = 0; i < 5; i++) expect((await connectionError(started.claim("000000"))).kind).toBe("invalid_credentials");
    expect((await connectionError(started.claim("123456"))).kind).toBe("pairing_closed");

    pins.open("123456");
    pins.rateLimitedFor = 60_000;
    const error = await connectionError(started.claim("123456"));
    expect(error.kind).toBe("too_many_attempts");
    expect(error.retryAfterMs).toBe(60_000);
    expect(registry.engines).toEqual([]);
  });

  it("after an exchange the engine may still hold, the next attempt opens a new connection", async () => {
    const { engine, pins, registry, pairing } = await pinRig();
    pins.open("123456");
    pins.answer = "low_order_share";
    const started = await pairing.startPin(HOST, PORT);
    expect((await connectionError(started.claim("123456"))).kind).toBe("pairing_not_verified");
    expect(registry.engines).toEqual([]);

    pins.answer = "honest";
    const result = await started.claim("123456");
    expect(result.kind).toBe("paired");
    expect(engine.connections).toHaveLength(2);
    expect(engine.connections[0]!.isOpen).toBe(false);
  });

  it("a cut between the exchange and the confirmation is a connection error, not a wrong PIN, and the retry reconnects", async () => {
    const { transport, engine, pins, pairing } = await pinRig();
    pins.open("123456");
    const confirm = pins.methods["pairing.pin_confirm"]!;
    pins.hold("pairing.pin_confirm");
    const started = await pairing.startPin(HOST, PORT);
    const outcome = connectionError(started.claim("123456"));
    await transport.settle();
    expect(pins.calls.map((c) => c.method)).toEqual(["pairing.pin_exchange", "pairing.pin_confirm"]);
    engine.connection.drop();
    expect((await outcome).kind).toBe("connection_lost");

    pins.methods["pairing.pin_confirm"] = confirm;
    expect((await started.claim("123456")).kind).toBe("paired");
    expect(engine.connections).toHaveLength(2);
  });

  it("an engine whose confirmation or certificate does not check is not stored", async () => {
    for (const answer of ["wrong_confirmation", "other_certificate"] as const) {
      const { pins, registry, pairing } = await pinRig();
      pins.open("123456");
      pins.answer = answer;
      pins.otherCertificate = MITM_CERTIFICATE;
      const started = await pairing.startPin(HOST, PORT);
      const error = await connectionError(started.claim("123456"));
      expect(error.kind, answer).toBe("pairing_not_verified");
      expect(registry.engines, answer).toEqual([]);
    }
  });

  it("a server whose key is not the one seen on first use is refused before any PIN exchange", async () => {
    // The probe saw one certificate; the pinned connection meets another key.
    const { pins, registry, pairing } = await pinRig({ probed: MITM_CERTIFICATE });
    pins.open("123456");
    expect((await connectionError(pairing.startPin(HOST, PORT))).kind).toBe("pin_rejected");
    expect(pins.calls).toEqual([]);
    expect(registry.engines).toEqual([]);
  });

  it("an engine that already trusts this client is stored without the PIN; the own engine is not added", async () => {
    const trusting = await pinRig();
    trusting.engine.paired = true;
    const started = await trusting.pairing.startPin(HOST, PORT);
    expect(started.alreadyPaired).toBe(true);
    expect((await started.claim("")).kind).toBe("paired");
    expect(trusting.pins.calls).toEqual([]);
    expect(trusting.registry.engines.map((e) => e.spkiPin)).toEqual([ENGINE_SPKI]);

    const own = await pinRig({ engineId: "own-engine-id" });
    own.registry.markConnected(OWN_ENGINE_ID, 1, "studio", "own-engine-id");
    own.pins.open("123456");
    const toOwn = await own.pairing.startPin(HOST, PORT);
    expect(await toOwn.claim("123456")).toEqual({ kind: "known", engine: own.registry.own });
    expect(own.pins.calls).toEqual([]);
    expect(own.registry.engines).toEqual([]);
  });

  it("an engine out of reach is unreachable", async () => {
    const { pairing } = await pinRig();
    expect((await connectionError(pairing.startPin("10.9.9.9", PORT))).kind).toBe("unreachable");
  });
});

describe("the certificate probe of the crate", () => {
  it("reads the DER the crate answers, and its errors as connection errors", async () => {
    const calls: unknown[] = [];
    const ipc = (async (command: string, args?: Record<string, unknown>) => {
      calls.push([command, args]);
      if (args?.host === "nowhere") throw { kind: "unreachable", message: "nowhere:8765: refused" };
      if (args?.host === "web") throw { kind: "tls", message: "web:443: not TLS 1.3" };
      return { certificate: base64Encode(ENGINE_CERTIFICATE) };
    }) as EnginesIpc;
    const probe = tauriCertificateProbe(ipc);
    expect(await probe.probe(HOST, PORT)).toEqual(ENGINE_CERTIFICATE);
    expect(calls[0]).toEqual(["probe_certificate", { host: HOST, port: PORT }]);
    expect(((await failure(probe.probe("nowhere", 8765))) as ConnectionError).kind).toBe("unreachable");
    expect(((await failure(probe.probe("web", 443))) as ConnectionError).kind).toBe("handshake_failed");
    expect(probeErrorOf(ConnectionError.unreachable("x")).kind).toBe("unreachable");
  });
});
