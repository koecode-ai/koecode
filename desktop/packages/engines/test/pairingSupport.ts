/*
 * What the pairing tests share: four self-signed P-256 certificates (made with openssl, with the SHA-256 of each SPKI),
 * the app as the tests describe it, and a fake engine that pairs by PIN behind the in-memory transport.
 */
import { FakeEngine, FramePipe } from "@koe/testing";
import {
  type ClientDescription,
  type ConnectionError,
  EngineRegistry,
  InMemoryEngineStore,
  KoeWireSession,
  type PeerCertificates,
  RemoteForwards,
  SessionContinuity,
  TransportDialer,
  toHex,
} from "@koe/koewire-client";
import { base64Decode } from "@koecode/koewire";
import { expect } from "vitest";
import { type CertificateProbe, EnginePairing, PinInitiator } from "../src/index";
import { FakePinPairing, FakeRemoteAccess } from "../src/testing/index";

function der(base64: string): Uint8Array {
  const bytes = base64Decode(base64);
  if (bytes === undefined) throw new Error("not base64");
  return bytes;
}

/** The engine's certificate. */
export const ENGINE_CERTIFICATE = der(
  "MIIBZjCCAQygAwIBAgIUa+LixHOoAoxv+cAdFv7lti8s2VQwCgYIKoZIzj0EAwIwGTEXMBUGA1UEAwwOS29lQ29kZS1FbmdpbmUwHhcNMjYxMTE2MjM1MDI1WhcNMzYxMTEzMjM1MDI1WjAZMRcwFQYDVQQDDA5Lb2VDb2RlLUVuZ2luZTBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABF6MzBswYMJt2imm9pcAxahIKKAU+yXp68l4kd35++A7h4b2kNgzKlHa86Bi3umg7Y/755PxzSj5JS4HDq+ZdJijMjAwMB0GA1UdDgQWBBRrAFqCGOVdm+to263bmmxQa9WZ5TAPBgNVHRMBAf8EBTADAQH/MAoGCCqGSM49BAMCA0gAMEUCIQCbuKW343zV1T9OmTx19hNE2lfNTcLSHv8kYOIvFQsy/gIgR+RFkJkRDC1iVevBOkU0u4KCSgWGckcorHsJfgtbxCU=",
);
export const ENGINE_SPKI = "409bd63b02422cb56e4e8203af7ff0413f5f316b019cad885c40d4484cae0b8f";

/** CN=KoeCode-Device: this client's certificate. */
export const CLIENT_CERTIFICATE = der(
  "MIIBZjCCAQygAwIBAgIUKELFNNh4+IIhCEYVkBa/2qObOTUwCgYIKoZIzj0EAwIwGTEXMBUGA1UEAwwOS29lQ29kZS1EZXZpY2UwHhcNMjYxMTE2MjM1MDI1WhcNMzYxMTEzMjM1MDI1WjAZMRcwFQYDVQQDDA5Lb2VDb2RlLURldmljZTBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABEfZul55YlzJo3F8x6oo5fuBMqpqFTZlKmBa+yUWTXTL+pu/us54vnIw2lGvVhNEoWKPapUF9CG3E5XcyEGzU6mjMjAwMB0GA1UdDgQWBBTJnc8Ua78Tu6qxj/vSi8g6kCdVnjAPBgNVHRMBAf8EBTADAQH/MAoGCCqGSM49BAMCA0gAMEUCIQDYdao8gbkxsP0IezIcdv7MOWL2irUWNpUyI4jLzsu6kgIgUCWr8SDPHfxRWa1zZJrtMujIVdzDsX60X6a5+SnSiaU=",
);

/** CN=KoeCode-Mitm-Server: what a machine in the middle shows the app. */
export const MITM_CERTIFICATE = der(
  "MIIBcDCCARagAwIBAgIUM143bVndxDm2/zvkT5dDQ4BW3UgwCgYIKoZIzj0EAwIwHjEcMBoGA1UEAwwTS29lQ29kZS1NaXRtLVNlcnZlcjAeFw0yNjExMTYyMzUwMjVaFw0zNjExMTMyMzUwMjVaMB4xHDAaBgNVBAMME0tvZUNvZGUtTWl0bS1TZXJ2ZXIwWTATBgcqhkjOPQIBBggqhkjOPQMBBwNCAATTXYxpIlKT6jXkgOJYphShABOWSKIagKhIpwKw30ln/kNhvWpVpMjIcI1N9e944DG4lAEEUJanGyadpeRgn6iTozIwMDAdBgNVHQ4EFgQUIAHega0F6WhHkQXHNmz5xPteYH0wDwYDVR0TAQH/BAUwAwEB/zAKBggqhkjOPQQDAgNIADBFAiEA+jeu7jFoxL4yB5p3875iTFj3tlnnBwYyLZdObQTx0XwCIH5Zhq+KmbUmQKUeJ7kp36RN0mR0Zp9cFGwbF1BYJnS4",
);
export const MITM_SPKI = "fe9e6df29e60ef01d5c48d51694ef704aa0cd5eeb237c2ef77382ac6701e1c5c";

/** CN=KoeCode-Mitm-Client: what a machine in the middle shows the engine. */
export const MITM_CLIENT_CERTIFICATE = der(
  "MIIBbzCCARagAwIBAgIUcSiTpIzygSgV/zrhQNFMKMcVC7EwCgYIKoZIzj0EAwIwHjEcMBoGA1UEAwwTS29lQ29kZS1NaXRtLUNsaWVudDAeFw0yNjExMTYyMzUwMjVaFw0zNjExMTMyMzUwMjVaMB4xHDAaBgNVBAMME0tvZUNvZGUtTWl0bS1DbGllbnQwWTATBgcqhkjOPQIBBggqhkjOPQMBBwNCAAQhkGu3a3wwh8tcRB1AL9M2OtuSGvhQcEzv0RbhkMbowiSEcYaGF4V04Seb3Ipp92M3XFaHdUfG05QAUUSaXR/GozIwMDAdBgNVHQ4EFgQUFuxWy3lfnuKP/ihrd+aNT174XDswDwYDVR0TAQH/BAUwAwEB/zAKBggqhkjOPQQDAgNHADBEAiAqWCk6X/SCwxndZgkObpQasDmTPu2EDWiI8VRjwoZ/hQIgZSj3/9JRfJadW0KwaKTH0FWUjfJq1l8TBksxjcBH+oE=",
);

/** The certificates of a direct connection to the engine, as both ends see them. */
export const DIRECT: PeerCertificates = { server: ENGINE_CERTIFICATE, client: CLIENT_CERTIFICATE };

/** A machine in the middle: the app sees its certificate; the engine sees the machine's client certificate. */
export const APP_THROUGH_MITM: PeerCertificates = { server: MITM_CERTIFICATE, client: CLIENT_CERTIFICATE };
export const ENGINE_THROUGH_MITM: PeerCertificates = { server: ENGINE_CERTIFICATE, client: MITM_CLIENT_CERTIFICATE };

/** The app as the tests describe it to the engines: the machine's name and the app's version. */
export const CLIENT: ClientDescription = { deviceName: "dev-laptop", appVersion: "0.1.0", osVersion: "Ubuntu 24.04" };

export const HOST = "10.0.0.7";
export const PORT = 8767;

/** The value a promise rejects with (fails when it resolves). */
export async function failure(promise: Promise<unknown>): Promise<unknown> {
  try {
    await promise;
  } catch (e) {
    return e;
  }
  throw new Error("expected a rejection");
}

/** The error of a promise that must reject with a ConnectionError. */
export async function connectionError(promise: Promise<unknown>): Promise<ConnectionError> {
  const error = (await failure(promise)) as ConnectionError;
  expect(error?.constructor?.name).toBe("ConnectionError");
  return error;
}

/** Records the log lines (event and fields as JSON, bytes in hex) to look for secrets in them. */
export class RecordingLogger {
  readonly lines: string[] = [];
  readonly log = (event: string, fields: Readonly<Record<string, unknown>> = {}): void => {
    this.lines.push(`${event} ${JSON.stringify(fields, (_key, value: unknown) => (value instanceof Uint8Array ? toHex(value) : value))}`);
  };
}

/**
 * A fake engine named `studio`, not yet trusting this client, that pairs by PIN (`pins`) and listens at
 * {@link HOST}:{@link PORT} with its certificate; the in-memory transport, the registry, and the pairing of the app.
 * The probe reads `probed` (the engine's certificate unless said).
 */
export async function pinRig(o: { engineId?: string; probed?: Uint8Array; listenSpki?: string; remote?: FakeRemoteAccess } = {}) {
  const transport = new FramePipe();
  transport.certificates = DIRECT;
  const pins = new FakePinPairing(DIRECT);
  const engine = new FakeEngine({
    name: "studio",
    paired: false,
    certificate: ENGINE_CERTIFICATE,
    domains: o.remote === undefined ? [pins] : [pins, o.remote],
    ...(o.remote === undefined ? {} : {}),
    ...(o.engineId === undefined ? {} : { engineId: o.engineId }),
  });
  transport.listen({ kind: "tcp", hosts: [HOST], port: PORT, spkiSha256: o.listenSpki ?? ENGINE_SPKI }, pins.listener(engine));
  const registry = await EngineRegistry.load(new InMemoryEngineStore());
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  const dialer = new TransportDialer(transport);
  const probes: string[] = [];
  const probe: CertificateProbe = {
    probe: async (host, port) => {
      probes.push(`${host}:${port}`);
      return o.probed ?? ENGINE_CERTIFICATE;
    },
  };
  const exchanges: PinInitiator[] = [];
  const logger = new RecordingLogger();
  const pairing = new EnginePairing({
    registry,
    dialer,
    probe,
    client: () => CLIENT,
    wallClock: () => 42,
    logger: logger.log,
    exchangeOf: (pin, server, client) => {
      const exchange = PinInitiator.create(pin, server, client);
      exchanges.push(exchange);
      return exchange;
    },
  });
  return { transport, pins, engine, registry, dialer, probes, exchanges, logger, pairing };
}

/** A remote access address of the engine of a link. */
export const ADDRESS = "tcomRhc2VydmVyX3B1YmxpYw";
/** An address of TEST-NET, where nothing answers. */
export const NOWHERE = "192.0.2.1";
export const OWN_SOCKET = "/tmp/koe-engines-test/own.sock";

/**
 * {@link pinRig} with the own engine on its socket (with remote access unless `access` is false) and its forwards
 * to the remote engine: the first ones it gives (ports 41000, 41001) reach the engine of the rig, pinned to its SPKI.
 */
export async function forwardRig(o: { access?: boolean } = {}) {
  const rig = await pinRig();
  const remote = new FakeRemoteAccess({ firstPort: 41_000 });
  const own = new FakeEngine({
    name: "laptop",
    engineId: "own-engine-id",
    ...(o.access === false ? {} : { domains: [remote] }),
  });
  rig.transport.listen({ kind: "unix", path: OWN_SOCKET }, own);
  for (const port of [41_000, 41_001]) rig.transport.listen(FramePipe.forwardAddress(port), rig.engine, { spkiSha256: ENGINE_SPKI });
  const channel = await rig.dialer.dial("own", { kind: "unix", path: OWN_SOCKET });
  const ownSession = await KoeWireSession.open(channel, { client: CLIENT, mode: "paired", continuity: new SessionContinuity() });
  const forwards = new RemoteForwards({ registry: rig.registry, ownSession: () => ownSession });
  const pairing = new EnginePairing({
    registry: rig.registry,
    dialer: rig.dialer,
    probe: { probe: async () => ENGINE_CERTIFICATE },
    client: () => CLIENT,
    wallClock: () => 42,
    logger: rig.logger.log,
    forwards,
  });
  return { ...rig, own, remote, ownSession, forwards, pairing };
}

let sessions = 0;

/** An unauthenticated pairing session to the engine of `rig`, at {@link HOST}:{@link PORT}. */
export async function openUnauthenticated(rig: { dialer: TransportDialer }): Promise<KoeWireSession> {
  const channel = await rig.dialer.dialCandidate(`pairing-test:${++sessions}`, { kind: "direct", host: HOST, port: PORT }, ENGINE_SPKI).opened;
  const session = await KoeWireSession.open(channel, { client: CLIENT, mode: "pairing", continuity: new SessionContinuity() });
  expect(session.host.authenticated).toBe(false);
  return session;
}

/** Whether every PIN exchange made was wiped. */
export function expectWiped(exchanges: readonly PinInitiator[]): void {
  expect(exchanges.length, "no PIN exchange was made").toBeGreaterThan(0);
  expect(exchanges.every((x) => x.used), "a PIN exchange was left with its secrets").toBe(true);
}
