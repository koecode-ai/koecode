// Voice's hotwords against a real engine: the app's KoeWire client and state, connected to a
// `koecode serve` of the real-engines harness, and the settings voice reads for the session it follows
// (`followingSettings`). The terms are the engine's (`Session.voice_vocabulary`, worked out by its `voicevocab`): this
// client asks for nothing to get them, neither `files.list` nor `knowledge.list` (it has no dispatcher at all), and the
// list follows the engine's sidebar order. No voice
// engine nor model is needed.

import { randomUUID } from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { CORE_PROTOCOL, EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, ProtocolRegistry, TransportDialer } from "@koe/koewire-client";
import { FeatureStores, MemoryFiles } from "@koe/shell";
import { type ClientState, ClientStore, hostOs, type SessionRef, sessionRef } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import type { VoiceAudioSettings } from "../src/adapter/VoiceAudioTypes";
import { followingSettings, VoiceSettingsReader } from "../src/settings/VoiceSettingsReader";
import { VoiceSettingsStore } from "../src/settings/VoicePreferences";

/** The newest session precedes the older one, followed by folders, knowledge and context. */
const TERMS = ["KoeCode", "Koe", "App Mac", "Escritorio", "daemon", "desktop", "voice", "FluidAudio", "Linux", "Tauri"];

/** The prompt that has Koe rename «App Mac». */
const RENAME_PROMPT = "renombra App Mac";

/**
 * The fake `claude` of every session: Koe, told {@link RENAME_PROMPT}, renames «App Mac» with the `koecode` MCP
 * server's `update_session` (a tool of Koe's alone), as its agent would; any other prompt it just answers.
 */
function agentScript(out: string): unknown {
  const stop = { hook: "Stop", fields: { stop_hook_active: false } };
  const turn = {
    prompt_contains: [
      {
        when: [RENAME_PROMPT],
        steps: [{ mcp: { out, calls: [{ name: "update_session", arguments: { session: "App Mac", name: "AppMac2" } }] } }, { say: "Hecho." }, stop],
      },
    ],
    default: [{ say: "Vale." }, stop],
  };
  return { turns: Array.from({ length: 5 }, () => [{ print: "\r\n● ok\r\n" }, turn]) };
}

interface WireProject {
  readonly id: string;
}

interface WireSession {
  readonly id: string;
}

const protocol = new ProtocolRegistry([CORE_PROTOCOL]);
const describeClient = () => protocol.describe({ deviceName: "Vitest (real engine, voice vocabulary)", appVersion: "0.0.0" });

let work = "";
let mcpOut = "";
let engines: RealEngines | undefined;
let A: RealEngine;
let bridge: BridgeTransport | undefined;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let projectId = "";
const log: string[] = [];

beforeAll(async () => {
  const binary = bridgeBinary();
  work = mkdtempSync(join(tmpdir(), "koe-voice-vocabulary-real-"));
  mcpOut = join(work, "mcp.jsonl");
  const script = join(work, "agent.json");
  writeFileSync(script, JSON.stringify(agentScript(mcpOut)));
  engines = await startEngines(1, { env: { ...process.env, FAKECLAUDE_SCRIPT: script } });
  [A] = engines.engines as [RealEngine];

  // The project of the case: its root with two folders the vocabulary takes, a hidden one and a file it does not.
  const root = join(engines.root, "projects", "koecode");
  for (const folder of ["daemon", "desktop", ".git"]) mkdirSync(join(root, folder), { recursive: true });
  writeFileSync(join(root, "README.md"), "# KoeCode\n");
  projectId = (await A.rpc<{ project: WireProject }>("project.create", { name: "KoeCode", root_directory: root })).project.id;
  await A.rpc("project.set_context", { project_id: projectId, context: "El motor corre en Linux con Tauri." });
  await A.rpc("knowledge.save", {
    scope: "project",
    project_id: projectId,
    kind: "note",
    title: "Notas de FluidAudio",
    description: "cuando se toca la voz",
    tags: ["voice"],
    body: "notas",
  });

  bridge = BridgeTransport.start({ binary, deviceName: "Vitest (real engine, voice vocabulary)" });
  const logger = (event: string, fields?: Record<string, unknown>) => void log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  registry.setOwnSocket(A.socket);
  connections = EngineConnections.create({ registry, dialer: new TransportDialer(bridge), client: describeClient, deviceRpc: protocol.deviceRpc.answer, logger });
  client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  connections.start();
}, 15 * 60_000);

afterAll(async () => {
  connections?.stop();
  client?.close();
  await bridge?.stop();
  await engines?.cleanup();
  if (work !== "") rmSync(work, { recursive: true, force: true });
}, 60_000);

/** A new session of the project, created by another client, once the app's state has it. */
async function newSession(name: string): Promise<SessionRef> {
  const session = await A.rpc<{ session: WireSession }>("session.create", { project_id: projectId, name });
  const ref = sessionRef(OWN_ENGINE_ID, session.session.id);
  await within(30_000, `session ${name} in the app`, (s) => s.engine(OWN_ENGINE_ID)?.status === "connected" && s.session(ref) !== undefined);
  return ref;
}

/** Waits until `condition` holds. */
async function within(ms: number, what: string, condition: (s: ClientState) => boolean): Promise<ClientState> {
  const deadline = Date.now() + ms;
  for (;;) {
    const state = client!.state.value;
    if (condition(state)) return state;
    if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

/** Waits until the settings voice reads now meet `condition`. */
async function settled(ms: number, what: string, read: () => VoiceAudioSettings, condition: (s: VoiceAudioSettings) => boolean): Promise<VoiceAudioSettings> {
  const deadline = Date.now() + ms;
  for (;;) {
    const settings = read();
    if (condition(settings)) return settings;
    if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}: ${JSON.stringify({ vocabulary: settings.vocabulary, boosted: settings.boostedVocabulary })}`);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

describe("voice's hotwords against a real engine", () => {
  it(
    "voice takes the followed session's terms and boosted names from its engine, and a renamed session's from the next read",
    async () => {
      onTestFailed(() => {
        console.log(`client log:\n${log.join("\n")}`);
        try {
          console.log(`mcp exchanges:\n${readFileSync(mcpOut, "utf8")}`);
        } catch {
          // The agent made no call.
        }
      });
      const escritorio = await newSession("Escritorio");
      await newSession("App Mac");

      const stores = await FeatureStores.open(new MemoryFiles(), ["voice"]);
      const reader = new VoiceSettingsReader(new VoiceSettingsStore(stores.store("voice")).preferences, () => "es-ES");
      const settings = followingSettings(reader, client!.state, () => escritorio);

      // Root folders arrive asynchronously once an agent runs in the project.
      const first = await settled(30_000, "the project's vocabulary", settings, (s) =>
        s.vocabulary.includes("App Mac") && s.vocabulary.includes("FluidAudio") && s.vocabulary.includes("desktop"),
      );
      expect(first.vocabulary).toEqual(TERMS);
      expect(first.boostedVocabulary).toEqual(["KoeCode"]);
      expect(client!.state.value.session(escritorio)?.voiceVocabulary).toEqual({ terms: TERMS, boosted: ["KoeCode"] });
      // Read again with nothing changed: the same settings.
      expect(settings()).toBe(first);
      console.info(`[real] vocabulary of «Escritorio»: ${JSON.stringify(first.vocabulary)}, boosted ${JSON.stringify(first.boostedVocabulary)}`);

      // «App Mac» renamed «AppMac2» by Koe's agent (the `koecode` MCP server's update_session, `mcp.call`
      // over KoeWire: KoeWire has no other way to rename a session that is not a project's main one); this client asks for
      // nothing, the engine's `session.patch` brings the new vocabulary.
      const koe = await A.rpc<{ session: WireSession }>("koe.ensure", { path: join(engines!.root, "koe") });
      await A.rpc("session.send", { session_id: koe.session.id, message_id: randomUUID(), text: RENAME_PROMPT });
      const renamed = await settled(120_000, "the renamed session's vocabulary", settings, (s) => s.vocabulary.includes("AppMac2"));
      expect(renamed.vocabulary).toEqual(TERMS.map((term) => (term === "App Mac" ? "AppMac2" : term)));
      expect(renamed.boostedVocabulary).toEqual(["KoeCode", "AppMac2"]);
      console.info(`[real] after the rename: ${JSON.stringify(renamed.vocabulary)}, boosted ${JSON.stringify(renamed.boostedVocabulary)}`);
    },
    180_000,
  );
});
