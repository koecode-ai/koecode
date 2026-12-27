/*
 * The token cases of Android's `connection/PairingClaimTest.kt`: `aTokenClaimPinsTheCertificateOfTheQr`,
 * `aTokenClaimWithAnotherCertificateIsRejected`, `aConnectionLostDuringTheTokenClaimIsItsError`, and the
 * engine's other errors, which Android checks through the PIN exchange and are common to both claims
 * (`aClosedWindowIsPairingClosed`, `tooManyAttemptsKeepsTheRetryTime`, `anotherCodeIsARefusal`). The PIN
 * cases (CPace) are in @koe/engines. Then the pairing of a link from end to end, with the fake engine.
 */
import { FakeEngine, FramePipe } from "@koe/testing";
import { type RpcError, RpcMethods, rpcSuccess } from "@koecode/koewire";
import { describe, expect, it, vi } from "vitest";
import {
  ConnectionError,
  EngineRegistry,
  HostConnection,
  InMemoryEngineStore,
  OWN_ENGINE_ID,
  type KoeWireSession,
  PairingClaim,
  PairingCoordinator,
  PairingLink,
  PairingLinkError,
  type PairedEngine,
  StateValue, Spki,
  TransportDialer,
  hexToBytes,
  toHex,
} from "../src/index";
import { CLIENT, ENGINE, ENGINE_CERTIFICATE, ENGINE_SPKI, OTHER_CERTIFICATE, OTHER_SPKI, TestPipe, authStatus, failure, open, paramsOf, sessionContext, welcome } from "./support";

const M = RpcMethods;
const engineSpki = hexToBytes(ENGINE_SPKI);
const claimed = { deviceId: "9f8e7d6c-5b4a-4321-9876-0fedcba98765", engineCertificate: ENGINE_CERTIFICATE, engine: ENGINE };

function openUnauthenticated(pipe: TestPipe): Promise<KoeWireSession> {
  return open(pipe, sessionContext({ mode: "pairing" }), welcome({ authenticated: false }));
}

const token = (value: string) => ({ kind: "token", token: value }) as const;

/** The error of a token claim the engine answers with `error`. */
async function claimFailing(error: RpcError): Promise<ConnectionError> {
  const pipe = new TestPipe(authStatus(false));
  const session = await openUnauthenticated(pipe);
  const outcome = failure(PairingClaim.claim(session, token("000000"), CLIENT, engineSpki));
  const rpc = await pipe.receiveMessage("rpc");
  expect(rpc.method).toBe(M.PairingClaim.name);
  pipe.send({ type: "rpc_result", id: rpc.id, error });
  const failed = (await outcome) as ConnectionError;
  expect(failed).toBeInstanceOf(ConnectionError);
  session.close();
  return failed;
}

describe("PairingClaimTest", () => {
  it("the pin of a certificate is the SHA-256 of its SubjectPublicKeyInfo", async () => {
    expect(toHex(await Spki.sha256(ENGINE_CERTIFICATE))).toBe(ENGINE_SPKI);
    expect(toHex(await Spki.sha256(OTHER_CERTIFICATE))).toBe(OTHER_SPKI);
    await expect(Spki.sha256(new TextEncoder().encode("not a certificate"))).rejects.toThrow();
    await expect(Spki.sha256(ENGINE_CERTIFICATE.slice(0, 80))).rejects.toThrow();
  });

  // --- The token --------------------------------------------------------------------------------------

  it("aTokenClaimPinsTheCertificateOfTheQr", async () => {
    const pipe = new TestPipe(authStatus(false));
    const session = await openUnauthenticated(pipe);
    const outcome = PairingClaim.claim(session, token("t0k3n"), CLIENT, engineSpki);
    const rpc = await pipe.receiveMessage("rpc");
    expect(rpc.method).toBe(M.PairingClaim.name);
    const params = paramsOf(rpc, M.PairingClaim);
    expect(params.token).toBe("t0k3n");
    expect(rpc.params?.has("pin")).toBe(false);
    expect(params.deviceName).toBe("dev-laptop");
    expect(params.client.kind).toBe("desktop_app");
    pipe.send(rpcSuccess(rpc.id, M.PairingClaim, claimed));

    const result = await outcome;
    expect(result.deviceId).toBe(claimed.deviceId);
    expect(result.spkiSha256).toEqual(engineSpki);
    expect(result.engine).toEqual(ENGINE);
    expect(result.certificate).toEqual(ENGINE_CERTIFICATE);
    session.close();
  });

  it("aTokenClaimWithAnotherCertificateIsRejected", async () => {
    const pipe = new TestPipe(authStatus(false));
    const session = await openUnauthenticated(pipe);
    const outcome = failure(PairingClaim.claim(session, token("t0k3n"), CLIENT, hexToBytes(OTHER_SPKI)));
    const rpc = await pipe.receiveMessage("rpc");
    pipe.send(rpcSuccess(rpc.id, M.PairingClaim, claimed));
    const error = (await outcome) as ConnectionError;
    expect(error.kind).toBe("pin_rejected");
    expect(error.presentedSpkiSha256).toBe(ENGINE_SPKI);
    session.close();
  });

  it("anEngineCertificateThatDoesNotReadIsAProtocolViolation", async () => {
    const pipe = new TestPipe(authStatus(false));
    const session = await openUnauthenticated(pipe);
    const outcome = failure(PairingClaim.claim(session, token("t0k3n"), CLIENT, engineSpki));
    const rpc = await pipe.receiveMessage("rpc");
    pipe.send(rpcSuccess(rpc.id, M.PairingClaim, { ...claimed, engineCertificate: new Uint8Array([1, 2, 3]) }));
    expect(((await outcome) as ConnectionError).kind).toBe("protocol_violation");
    session.close();
  });

  // --- The engine's other errors ------------------------------------------------------------------------

  it("aWrongTokenIsInvalidCredentials", async () => {
    const error = await claimFailing({ code: "invalid_credentials", message: "invalid token" });
    expect(error.kind).toBe("invalid_credentials");
    expect(error.reconnect).toBe(false);
    expect(error.forgetsHost).toBe(false);
  });

  it("aClosedWindowIsPairingClosed", async () => {
    expect((await claimFailing({ code: "pairing_closed", message: "no window" })).kind).toBe("pairing_closed");
  });

  it("tooManyAttemptsKeepsTheRetryTime", async () => {
    const error = await claimFailing({ code: "rate_limited", message: "too many pairing attempts", retryAfterMs: 30_000 });
    expect(error.kind).toBe("too_many_attempts");
    expect(error.retryAfterMs).toBe(30_000);
  });

  it("anotherCodeIsARefusal", async () => {
    const error = await claimFailing({ code: "internal", message: "boom" });
    expect(error.kind).toBe("pairing_refused");
    expect(error.code).toBe("internal");
  });

  // --- A cut halfway ------------------------------------------------------------------------------------

  it("aConnectionLostDuringTheTokenClaimIsItsError", async () => {
    const pipe = new TestPipe(authStatus(false));
    const session = await openUnauthenticated(pipe);
    const outcome = failure(PairingClaim.claim(session, token("t"), CLIENT, engineSpki));
    await pipe.receive();
    pipe.close();
    expect(((await outcome) as ConnectionError).kind).toBe("connection_lost");
  });
});

/** A fake engine that listens where its pairing link says, with a real certificate. */
async function pairingRig(o: { engineId?: string } = {}) {
  const transport = new FramePipe();
  const engine = new FakeEngine({ name: "studio", paired: false, certificate: ENGINE_CERTIFICATE, ...(o.engineId === undefined ? {} : { engineId: o.engineId }) });
  transport.listen({ kind: "tcp", hosts: ["10.0.0.7"], port: 8767, spkiSha256: ENGINE_SPKI }, engine);
  const registry = await EngineRegistry.load(new InMemoryEngineStore());
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  const dialer = new TransportDialer(transport);
  const coordinator = new PairingCoordinator({ registry, dialer, client: () => CLIENT, wallClock: () => 42 });
  const link = (token: string, fp = ENGINE_SPKI) => `koecode://pair?h=192.168.9.9,10.0.0.7&p=8767&fp=${fp}&t=${token}&n=ignored`;
  return { transport, engine, registry, dialer, coordinator, link };
}

describe("pairing by the token of a link", () => {
  it("claims with the token of the link, stores the engine and its connection opens", async () => {
    const { engine, registry, dialer, coordinator, link } = await pairingRig();
    const { token } = engine.openPairing();

    const stored = (await coordinator.pair(link(token))) as PairedEngine;

    expect(stored).toEqual({
      kind: "remote",
      id: engine.engine.engineId,
      name: "studio",
      // The addresses of the link, in its order: the first one does not answer here.
      hosts: ["192.168.9.9", "10.0.0.7"],
      routes: { version: 1, source: "link", rows: ["192.168.9.9", "10.0.0.7"].map(host => ({ host, port: 8767 })) },
      port: 8767,
      spkiPin: ENGINE_SPKI,
      deviceId: expect.any(String),
      addedAt: 42,
      lastConnectedAt: 42,
    });
    expect(registry.entries.value.map((e) => e.id)).toEqual([OWN_ENGINE_ID, engine.engine.engineId]);
    const pairing = engine.connections[0]!;
    expect(pairing.pairedAs).toBe("dev-laptop");
    expect(pairing.hello?.client.kind).toBe("desktop_app");
    expect(pairing.isOpen, "the pairing connection is closed after").toBe(false);
    expect(engine.pairingWindow, "the token is used").toBeNull();

    // The engine now trusts this client: its connection opens as any paired engine's.
    const connection = new HostConnection({ engineId: stored.id, registry, dialer, client: () => CLIENT });
    connection.connect();
    const state = await connection.state.first((s) => s.kind === "connected");
    expect(state).toMatchObject({ kind: "connected", host: "10.0.0.7", transport: "tcp" });
    connection.close();
  });

  it("a used or wrong token is invalid_credentials, and nothing is stored", async () => {
    const { engine, registry, coordinator, link } = await pairingRig();
    engine.openPairing("right");
    const error = (await failure(coordinator.pair(link("wrong")))) as ConnectionError;
    expect(error.kind).toBe("invalid_credentials");
    expect(registry.engines).toEqual([]);
    expect(engine.connections[0]?.isOpen).toBe(false);
  });

  it("without a window it is pairing_closed", async () => {
    const { coordinator, link } = await pairingRig();
    expect(((await failure(coordinator.pair(link("any")))) as ConnectionError).kind).toBe("pairing_closed");
  });

  it("a server that is not the one of the link is pin_rejected before anything is said", async () => {
    const { engine, registry, coordinator, link } = await pairingRig();
    const { token } = engine.openPairing();
    const error = (await failure(coordinator.pair(link(token, OTHER_SPKI).replace("192.168.9.9,", "")))) as ConnectionError;
    expect(error.kind).toBe("pin_rejected");
    expect(engine.connections, "the engine never saw the token").toHaveLength(0);
    expect(registry.engines).toEqual([]);
  });

  it("an engine that returns another certificate than the link's is pin_rejected", async () => {
    const transport = new FramePipe();
    const engine = new FakeEngine({ paired: false, certificate: OTHER_CERTIFICATE });
    transport.listen({ kind: "tcp", hosts: ["10.0.0.7"], port: 8765, spkiSha256: ENGINE_SPKI }, engine);
    const registry = await EngineRegistry.load(new InMemoryEngineStore());
    // Several engines at once: these tests are about an account with Pro.
    registry.allowSeveral(true);
    const coordinator = new PairingCoordinator({ registry, dialer: new TransportDialer(transport), client: () => CLIENT });
    const { token } = engine.openPairing();
    const link = PairingLink.parse(`koecode://pair?h=10.0.0.7&fp=${ENGINE_SPKI}&t=${token}`);
    const error = (await failure(coordinator.pair(link))) as ConnectionError;
    expect(error.kind).toBe("pin_rejected");
    expect(error.presentedSpkiSha256).toBe(OTHER_SPKI);
    expect(registry.engines).toEqual([]);
  });

  it("an engine out of reach is unreachable, and a text that is not a link says so", async () => {
    const { coordinator } = await pairingRig();
    const error = (await failure(coordinator.pair(`koecode://pair?h=nowhere&fp=${ENGINE_SPKI}&t=x`))) as ConnectionError;
    expect(error.kind).toBe("unreachable");
    await expect(coordinator.pair("https://example.com")).rejects.toThrow(PairingLinkError);
  });

  it("the link of the own engine adds no remote engine", async () => {
    const { engine, registry, coordinator, link } = await pairingRig({ engineId: "own-engine-id" });
    registry.markConnected(OWN_ENGINE_ID, 1, "studio", "own-engine-id");
    const { token } = engine.openPairing();
    expect(await coordinator.pair(link(token))).toBe(registry.own);
    expect(registry.engines).toEqual([]);
  });

  it("an engine that already knows this client is claimed once", async () => {
    const { engine, registry, coordinator, link } = await pairingRig();
    engine.paired = true;
    const stored = await coordinator.pair(link(engine.openPairing().token));
    expect(stored.id).toBe(engine.engine.engineId);
    expect(engine.calls.map((c) => c.rpc.method)).toEqual(["pairing.claim"]);
    expect(registry.engines).toHaveLength(1);
  });
});

it("a lost answer cannot replay a claim via manual retry or another parsed copy", async () => {
  const { engine, registry, coordinator, link, transport } = await pairingRig();
  const url = link(engine.openPairing().token).replace("192.168.9.9,", "");
  const send = transport.send.bind(transport);
  transport.send = async (id, frame) => {
    await send(id, frame);
    if (engine.calls.length) engine.dropConnections();
  };
  const first = failure(coordinator.pair(url));
  await vi.waitFor(() => expect(engine.calls).toHaveLength(1));
  engine.dropConnections();
  await first;
  transport.send = send;
  engine.closePairing();
  await expect(coordinator.pair(PairingLink.parse(url))).rejects.toMatchObject({ kind: "invalid_credentials" });
  expect(engine.calls).toHaveLength(1);
  expect(registry.engines).toHaveLength(0);
});

it("restarts a pending link on a path change and aborts it on dismissal", async () => {
  const { registry, dialer, link, transport } = await pairingRig();
  const paths = new StateValue(0);
  const coordinator = new PairingCoordinator({ registry, dialer, client: () => CLIENT, paths });
  const controller = new AbortController();
  const dial = vi.spyOn(dialer, "dialCandidate");
  const pending = coordinator.pair(link("unused"), controller.signal);
  paths.set(1);
  await transport.settle();
  expect(dial).toHaveBeenCalledTimes(2);
  controller.abort();
  await expect(pending).rejects.toMatchObject({ kind: "connection_lost" });
  paths.set(2);
  expect(dial).toHaveBeenCalledTimes(2);
});
