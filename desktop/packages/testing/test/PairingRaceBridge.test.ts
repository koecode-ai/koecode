import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createServer } from "node:https";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { afterAll, afterEach, beforeAll, expect, it, vi } from "vitest";
import { EngineRegistry, InMemoryEngineStore, PairingCoordinator, TransportDialer } from "@koe/koewire-client";
import { BridgeTransport, bridgeBinary, WsEngineServer } from "../src/bridge/index";
import { FakeEngine } from "../src/index";

let dir: string;
let binary: string;
let bridge: BridgeTransport;
const servers: WsEngineServer[] = [];

beforeAll(() => {
  binary = bridgeBinary();
  dir = mkdtempSync(join(tmpdir(), "koe-race-"));
}, 600_000);
afterEach(async () => {
  await bridge.stop();
  for (const server of servers.splice(0)) await server.close();
});
afterAll(() => rmSync(dir, { recursive: true, force: true }));

// Generate independent throwaway test certificates with the same cross-platform
// helper as the bridge. No system keychain, external tools or shared identities.
async function peer(name: string, ready: Promise<void>) {
  const identityFile = join(dir, name);
  const generator = BridgeTransport.start({ binary, identityFile });
  const pin = await generator.clientIdentitySpki().finally(() => generator.stop());
  const identity = JSON.parse(readFileSync(identityFile, "utf8"));
  const engine = new FakeEngine({ paired: false, certificate: Buffer.from(identity.certificate, "base64") });
  const http = createServer({
    cert: `-----BEGIN CERTIFICATE-----\n${identity.certificate}\n-----END CERTIFICATE-----\n`,
    key: `-----BEGIN PRIVATE KEY-----\n${identity.private_key_pkcs8}\n-----END PRIVATE KEY-----\n`,
    minVersion: "TLSv1.3", requestCert: true, rejectUnauthorized: false,
  });
  const seen = { certificates: 0, upgrades: 0, bytes: 0 };
  http.on("secureConnection", socket => {
    if (socket.getPeerCertificate()?.raw) seen.certificates++;
    socket.on("data", data => { seen.bytes += data.length; });
  });
  http.on("upgrade", () => { seen.upgrades++; });
  servers.push(await WsEngineServer.listenTls(http, {
    accept: socket => { void ready.then(() => engine.accept(socket)); },
  }));
  const address = http.address();
  if (!address || typeof address === "string") throw new Error("Missing test listener");
  return { port: address.port, pin, engine, seen };
}

it.each(["direct", "tunnel"])("wrong key on %s cannot see a certificate, upgrade or claim in the winning race", async wrong => {
  bridge = BridgeTransport.start({ binary });
  let proceed!: () => void;
  const gate = new Promise<void>(resolve => { proceed = resolve; });
  const bad = await peer("bad", Promise.resolve());
  const good = await peer("good", gate);
  const [direct, tunnel] = wrong === "direct" ? [bad, good] : [good, bad];
  const { token } = good.engine.openPairing();
  const registry = new EngineRegistry(new InMemoryEngineStore());
  registry.allowSeveral(true);
  const release = vi.fn();
  const logs: unknown[] = [];
  const pairing = new PairingCoordinator({
    registry, dialer: new TransportDialer(bridge), client: () => ({ deviceName: "test", appVersion: "0" }),
    forwards: { pairingForward: () => ({ port: async () => tunnel!.port, release }) },
    logger: (event, fields) => {
      logs.push([event, fields]);
      if (event === "connection_result" && fields?.result === "pin") proceed();
    },
  });
  const entry = await pairing.pair(`koecode://pair?h=127.0.0.1&p=${direct!.port}&fp=${good.pin}&tc=tc_private&t=${token}`);
  expect(entry.id).toBe(good.engine.engine.engineId);
  expect(bad.seen).toEqual({ certificates: 0, upgrades: 0, bytes: 0 });
  expect(bad.engine.connections).toHaveLength(0);
  expect(good.seen).toMatchObject({ certificates: 1, upgrades: 1 });
  expect(good.engine.calls.map(c => c.rpc.method)).toEqual(["pairing.claim"]);
  expect(release).toHaveBeenCalledTimes(1);
  for (const secret of [token, "tc_private", "koecode://", good.pin, bad.pin]) expect(JSON.stringify(logs)).not.toContain(secret);
});
