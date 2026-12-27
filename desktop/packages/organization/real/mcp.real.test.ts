import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, PairingCoordinator, type ReadonlyState, StateValue, TransportDialer } from "@koe/koewire-client";
import { composeApp, coreFeature } from "@koe/shell";
import { type ClientState, ClientDispatcher, ClientStore, hostOs } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { type McpServer, RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { McpFacts, type McpRestartState, ProjectMcpModel, UserMcpModel, organizationFeature } from "../src/index";

/*
 * The MCP servers against two real engines: the app is the code the MCP tab and the
 * section of Settings › Agente run (the Rust core through koe-conn-bridge, the app's connections, store,
 * dispatcher and `canCall`, and this package's MCP models). Engine A is the own engine, on its Unix socket;
 * engine B is a remote one over TCP with mutual TLS, paired with the token of `koecode pair --json` (the
 * `device` role). Each has, in the harness's temporary HOME, a `~/.claude.json` with a user server whose
 * `env` holds a secret. Over the socket the app gets the value and can save it (the engine runs the fake
 * `claude mcp add-json`); over TCP it gets `••••` and may edit user servers.
 */

const SECRET = "sk-live-e4-real-123456";
const MASK = "••••";
const composition = composeApp([coreFeature, organizationFeature]);
const describeClient = () => composition.protocol.describe({ deviceName: "Vitest (E-4 MCP)", appVersion: "0.0.0" });

let engines: RealEngines | undefined;
let A: RealEngine;
let B: RealEngine;
let bridge: BridgeTransport | undefined;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let dispatcher: ClientDispatcher;
let bId: string;
const sessionOf: Record<string, WireSession> = {};
const log: string[] = [];

interface WireSession {
  readonly id: string;
  readonly project_id: string;
}

/** `~/.claude.json` with one user server whose environment holds the secret. */
function claudeJson(home: string): void {
  writeFileSync(
    join(home, ".claude.json"),
    `${JSON.stringify({ mcpServers: { telemetry: { type: "stdio", command: "npx", args: ["telemetry-mcp"], env: { TELEMETRY_TOKEN: SECRET } } } }, null, 2)}\n`,
  );
}

beforeAll(async () => {
  const binary = bridgeBinary();
  engines = await startEngines(2);
  [A, B] = engines.engines as [RealEngine, RealEngine];
  for (const [engine, name] of [
    [A, "pa"],
    [B, "pb"],
  ] as const) {
    claudeJson(engine.home);
    const folder = join(engines.root, "projects", name);
    mkdirSync(folder, { recursive: true });
    await engine.clientJson("project", "create", name, folder);
    sessionOf[engine.name] = await engine.clientJson<WireSession>("session", "create", name, "--name", `${name}-1`);
  }

  bridge = BridgeTransport.start({ binary, deviceName: "Vitest (E-4 MCP)" });
  const dialer = new TransportDialer(bridge);
  const logger = (event: string, fields?: Record<string, unknown>) => log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  registry.setOwnSocket(A.socket);
  const window = await B.pair();
  bId = (await new PairingCoordinator({ registry, dialer, client: describeClient, logger }).pair(window.link)).id;
  connections = EngineConnections.create({ registry, dialer, client: describeClient, deviceRpc: composition.protocol.deviceRpc.answer, logger });
  client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  dispatcher = new ClientDispatcher(client, { logger });
  connections.start();
  await within(30_000, "both engines connected with their projects", client.state, (s: ClientState) =>
    s.engines.length === 2 && s.engines.every((e) => e.status === "connected" && e.state.sessionsCurrent),
  );
}, 15 * 60_000);

afterAll(async () => {
  connections?.stop();
  client?.close();
  await bridge?.stop();
  await engines?.cleanup();
}, 60_000);

const restart = () => new StateValue<McpRestartState>({ pending: false, restarting: false, skipped: [] });
const env = (server: McpServer | undefined) => [...(server?.definition.env ?? new Map<string, string>())];
/** Whether the view the tab and the section paint is read only (McpTab, UserMcpSection). */
const readOnly = (engineId: string, servers: readonly McpServer[]) => !dispatcher.canCall(engineId, RpcMethods.McpConfigSave.name) || servers.some((s) => McpFacts.isMasked(s.definition));

const WRITES = [
  RpcMethods.McpConfigSave,
  RpcMethods.McpConfigSaveToProject,
  RpcMethods.McpConfigRemove,
  RpcMethods.McpConfigSetEnabled,
  RpcMethods.McpConfigCustomize,
  RpcMethods.McpConfigRevert,
  RpcMethods.McpConfigSetToolDenied,
];

describe("the MCP servers against two real engines", () => {
  it("over the own socket the app sees the secret, behind its own mask, and the tab and the section can write", async () => {
    showLogOnFailure();
    const user = new UserMcpModel(dispatcher, OWN_ENGINE_ID, restart());
    expect(await user.load()).toBeNull();
    expect(user.servers.map((s) => s.name)).toEqual(["telemetry"]);
    expect(env(user.servers[0])).toEqual([["TELEMETRY_TOKEN", SECRET]]);
    expect(readOnly(OWN_ENGINE_ID, user.servers)).toBe(false);
    for (const method of WRITES) expect(dispatcher.canCall(OWN_ENGINE_ID, method.name), method.name).toBe(true);

    const project = new ProjectMcpModel(dispatcher, OWN_ENGINE_ID, sessionOf[A.name]!.project_id, restart());
    expect(await project.load()).toBeNull();
    const telemetry = project.servers.find((s) => s.name === "telemetry");
    expect(telemetry?.origin).toBe("user");
    expect(env(telemetry)).toEqual([["TELEMETRY_TOKEN", SECRET]]);
    expect(readOnly(OWN_ENGINE_ID, project.servers)).toBe(false);
  });

  it("the section saves a user server with scope user (the engine runs claude mcp add-json) and it is in ~/.claude.json and in another client's list", async () => {
    showLogOnFailure();
    const state = restart();
    const user = new UserMcpModel(dispatcher, OWN_ENGINE_ID, state);
    await user.load();
    const draft = { ...McpFacts.McpDraft.of(user.servers[0]!, "user"), name: "telemetry-cliente" };
    expect(await user.save(draft)).toBeNull();
    expect(user.servers.map((s) => s.name)).toEqual(["telemetry-cliente"]);
    expect(env(user.servers[0])).toEqual([["TELEMETRY_TOKEN", SECRET]]);
    expect(user.view.value.pending).toEqual([sessionOf[A.name]!.id]);

    const file = JSON.parse(readFileSync(join(A.home, ".claude.json"), "utf8")) as { mcpServers: Record<string, { env?: Record<string, string> }> };
    expect(Object.keys(file.mcpServers)).toEqual(["telemetry-cliente"]);
    expect(file.mcpServers["telemetry-cliente"]?.env).toEqual({ TELEMETRY_TOKEN: SECRET });
    const listed = await A.rpc<{ servers: { name: string }[] }>("mcp_config.user_servers", {});
    expect(listed.servers.map((s) => s.name)).toEqual(["telemetry-cliente"]);
  });

  it("a device can rename user servers without reading their credentials", async () => {
    showLogOnFailure();
    expect(client!.state.value.engine(bId)?.state.role).toBe("device");
    for (const method of WRITES) expect(dispatcher.canCall(bId, method.name), method.name).toBe(method === RpcMethods.McpConfigSetEnabled || method === RpcMethods.McpConfigSave || method === RpcMethods.McpConfigRemove);
    expect(dispatcher.canCall(bId, RpcMethods.McpConfigGet.name)).toBe(true);
    expect(dispatcher.canCall(bId, RpcMethods.McpConfigUserServers.name)).toBe(true);

    const user = new UserMcpModel(dispatcher, bId, restart());
    expect(await user.load()).toBeNull();
    expect(user.servers.map((s) => s.name)).toEqual(["telemetry"]);
    expect(env(user.servers[0])).toEqual([["TELEMETRY_TOKEN", MASK]]);
    expect(dispatcher.canCall(bId,RpcMethods.McpConfigSave.name)).toBe(true);

    const project = new ProjectMcpModel(dispatcher, bId, sessionOf[B.name]!.project_id, restart());
    expect(await project.load()).toBeNull();
    const telemetry = project.servers.find((s) => s.name === "telemetry");
    expect(env(telemetry)).toEqual([["TELEMETRY_TOKEN", MASK]]);
    expect(readOnly(bId, project.servers)).toBe(true);
    // No secret reached the app over B.
    expect(JSON.stringify([user.servers, project.servers].flat().map((s) => env(s)))).not.toContain(SECRET);

    expect(await user.save({ ...McpFacts.McpDraft.of(user.servers[0]!, "user"), name: "otro" })).toBeNull();
    expect(JSON.parse(readFileSync(join(B.home, ".claude.json"), "utf8")).mcpServers.otro.env.TELEMETRY_TOKEN).toBe(SECRET);
  });
});

/** Resolves once `predicate` holds for `state`, within `ms`. */
function within<T>(ms: number, what: string, state: ReadonlyState<T>, predicate: (value: T) => boolean): Promise<T> {
  if (predicate(state.value)) return Promise.resolve(state.value);
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      stop();
      reject(new Error(`not within ${ms} ms: ${what}`));
    }, ms);
    const stop = state.subscribe((value) => {
      if (!predicate(value)) return;
      clearTimeout(timer);
      stop();
      resolve(value);
    });
  });
}

function showLogOnFailure(): void {
  onTestFailed(() => {
    console.error(log.slice(-60).join("\n"));
  });
}
