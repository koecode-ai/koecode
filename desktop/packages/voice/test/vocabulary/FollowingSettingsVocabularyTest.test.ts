/*
 * The desktop's own checks (no Kotlin original) that voice's hotwords are the followed session's voice vocabulary as
 * its engine gives it (`Session.voice_vocabulary`): taken as they are, in their order, for a project's session, Koe's
 * and one without a project; a new vocabulary or another followed session from the next utterance; nothing worked out
 * by the client when the engine gives none; the permission words alone in permission mode.
 */
import { describe, expect, test } from "vitest";
import { StateValue } from "@koe/koewire-client";
import { ClientState, EngineState, EngineView, type SessionRef } from "@koe/state";
import { FeatureStores, MemoryFiles } from "@koe/shell";
import { KoeWireFixtures } from "@koe/testing";
import type { Session, VoiceVocabulary } from "@koecode/koewire";
import { followingSettings, SpokenAnswers, VoiceSettingsReader, VoiceSettingsStore } from "../../src/index";
import { VoiceEffect } from "../../src/fsm/VoiceEffect";
import type { VoiceAudioSettings } from "../../src/adapter/VoiceAudioTypes";
import { AdapterRig } from "../../testFixtures/adapter/AdapterRig";

const ENGINE = "engine-1";
const OTHER_ENGINE = "engine-2";
const P1 = "c56a4180-65aa-42ec-a945-5fd21dec0538";
const WORK = { engineId: ENGINE, sessionId: "s-work" } as SessionRef;
const KOE = { engineId: ENGINE, sessionId: "s-koe" } as SessionRef;
const LOOSE = { engineId: ENGINE, sessionId: "s-loose" } as SessionRef;
const ELSEWHERE = { engineId: OTHER_ENGINE, sessionId: "s-web" } as SessionRef;

const WORK_WORDS: VoiceVocabulary = { terms: ["KoeCode", "Koe", "Escritorio", "App Mac", "daemon"], boosted: ["KoeCode"] };
const KOE_WORDS: VoiceVocabulary = { terms: ["Koe", "KoeCode", "Escritorio", "App Mac", "Orbit Docs"], boosted: ["KoeCode"] };
const LOOSE_WORDS: VoiceVocabulary = { terms: ["Koe", "KoeCode"], boosted: ["KoeCode"] };
const WEB_WORDS: VoiceVocabulary = { terms: ["Koe", "KoeCode", "Orbit Docs", "Web", "Astro"], boosted: ["KoeCode"] };

function session(id: string, o: { name: string; projectId?: string; koe?: boolean; words?: VoiceVocabulary }): Session {
  const base = KoeWireFixtures.session(id, { name: o.name, projectId: o.projectId });
  return {
    ...base,
    ...(o.koe === true ? { role: "orchestrator", isOrchestrator: true } : {}),
    ...(o.words === undefined ? {} : { voiceVocabulary: o.words }),
  };
}

function engineState(id: string, sessions: readonly Session[]): EngineState {
  return new EngineState(id, {
    sessions: new Map(sessions.map((each) => [each.id, each])),
    sessionsSeq: 1,
    sessionsCurrent: true,
    role: "desktop_app",
  });
}

const CONNECTED = { kind: "connected", host: "host", transport: "tcp", info: {} } as never;

function view(...states: EngineState[]): ClientState {
  return new ClientState(states.map((state) => new EngineView(state.engineId, state.engineId, "remote", "connected", CONNECTED, state)));
}

function first(): EngineState {
  return engineState(ENGINE, [
    session("s-work", { name: "Escritorio", projectId: P1, words: WORK_WORDS }),
    session("s-koe", { name: "Koe", koe: true, words: KOE_WORDS }),
    session("s-loose", { name: "Suelta", words: LOOSE_WORDS }),
  ]);
}

function second(): EngineState {
  return engineState(OTHER_ENGINE, [session("s-web", { name: "Web", projectId: P1, words: WEB_WORDS })]);
}

async function reader(): Promise<VoiceSettingsReader> {
  const stores = await FeatureStores.open(new MemoryFiles(), ["voice"]);
  return new VoiceSettingsReader(new VoiceSettingsStore(stores.store("voice")).preferences, () => "es-ES");
}

class Rig {
  readonly client: StateValue<ClientState>;
  readonly settings: () => VoiceAudioSettings;
  following: SessionRef | null = WORK;
  private seq = 1;

  private constructor(reader: VoiceSettingsReader, client: ClientState) {
    this.client = new StateValue(client);
    this.settings = followingSettings(reader, this.client, () => this.following);
  }

  static async of(client: ClientState = view(first(), second())): Promise<Rig> {
    return new Rig(await reader(), client);
  }

  /** The engine sends `session.patch` of `sessionId` with `changes`, as the next `rev`. */
  patch(sessionId: string, changes: Record<string, unknown>): void {
    const engine = this.client.value.engine(ENGINE)!.state;
    const current = engine.sessions.get(sessionId)!;
    this.seq += 1;
    const next = engine.reduce({ seq: this.seq, message: { type: "session.patch", sessionId, rev: current.rev + 1, changes } } as never);
    this.client.set(view(next, second()));
  }

  /** An adapter whose settings are these, read at each use. */
  adapter(): AdapterRig {
    const adapter = new AdapterRig();
    Object.defineProperty(adapter, "settings", { get: () => this.settings() });
    return adapter;
  }
}

describe("voice's vocabulary is the followed session's, as its engine gives it", () => {
  test("a project's session: its engine's terms and boosted ones as they are, in the recognition request too", async () => {
    const rig = await Rig.of();
    expect(rig.settings().vocabulary).toEqual(["KoeCode", "Koe", "Escritorio", "App Mac", "daemon"]);
    expect(rig.settings().boostedVocabulary).toEqual(["KoeCode"]);
    const adapter = rig.adapter();
    adapter.goToListening();
    expect(adapter.engine.sent("pipeline").at(-1)).toMatchObject({
      permission: false,
      phrases: ["KoeCode", "Koe", "Escritorio", "App Mac", "daemon"],
      boosted: ["KoeCode"],
    });
  });

  test("Koe's session: the list its engine gives for Koe, nothing added nor taken by the client", async () => {
    const rig = await Rig.of();
    rig.following = KOE;
    expect(rig.settings().vocabulary).toEqual(["Koe", "KoeCode", "Escritorio", "App Mac", "Orbit Docs"]);
    expect(rig.settings().boostedVocabulary).toEqual(["KoeCode"]);
  });

  test("a session without a project: its engine's list", async () => {
    const rig = await Rig.of();
    rig.following = LOOSE;
    expect(rig.settings().vocabulary).toEqual(["Koe", "KoeCode"]);
    expect(rig.settings().boostedVocabulary).toEqual(["KoeCode"]);
  });

  test("a new vocabulary from the engine applies from the next utterance; the one under way keeps its words", async () => {
    const rig = await Rig.of();
    const adapter = rig.adapter();
    adapter.goToListening();
    adapter.passGate();
    adapter.speak(5, 20);
    adapter.drain();
    const underWay = adapter.recognizer.sessions[0]!;
    expect(underWay.phrases).toEqual(["KoeCode", "Koe", "Escritorio", "App Mac", "daemon"]);

    // The project is renamed: the engine sends the session's new vocabulary.
    rig.patch("s-work", { voiceVocabulary: { terms: ["KoeApp", "Koe", "KoeCode", "Escritorio", "App Mac", "daemon"], boosted: ["KoeApp", "KoeCode"] } });
    underWay.answer("hola");
    adapter.drain();
    expect(underWay.finished).toBe(true);
    expect(underWay.phrases).toEqual(["KoeCode", "Koe", "Escritorio", "App Mac", "daemon"]);

    adapter.adapter.execute(adapter.controller, VoiceEffect.ConfigureVadNormal);
    expect(adapter.engine.sent("pipeline").at(-1)).toMatchObject({
      phrases: ["KoeApp", "Koe", "KoeCode", "Escritorio", "App Mac", "daemon"],
      boosted: ["KoeApp", "KoeCode"],
    });
  });

  test("following a session of another engine connected at once: that engine's words, none of the first's", async () => {
    const rig = await Rig.of();
    expect(rig.settings().vocabulary).toEqual(WORK_WORDS.terms);
    rig.following = ELSEWHERE;
    expect(rig.settings().vocabulary).toEqual(["Koe", "KoeCode", "Orbit Docs", "Web", "Astro"]);
    expect(rig.settings().vocabulary).not.toContain("Escritorio");
    expect(rig.settings().boostedVocabulary).toEqual(["KoeCode"]);
  });

  test("in permission mode only the localised permission words, and nothing boosted", async () => {
    const rig = await Rig.of();
    const adapter = rig.adapter();
    adapter.goToListening();
    adapter.adapter.execute(adapter.controller, VoiceEffect.ConfigureVadForPermission);
    expect(adapter.engine.sent("pipeline").at(-1)).toMatchObject({ permission: true, phrases: SpokenAnswers.vocabulary("es-ES"), boosted: [] });
  });

  test("the same settings object while the vocabulary does not change, also when another field of the session does", async () => {
    const rig = await Rig.of();
    const settings = rig.settings();
    expect(rig.settings()).toBe(settings);
    // A patch decodes the session again: new arrays, the same words.
    rig.patch("s-work", { activity: "thinking" });
    expect(rig.client.value.session(WORK)?.voiceVocabulary?.terms).not.toBe(WORK_WORDS.terms);
    expect(rig.settings()).toBe(settings);
    rig.patch("s-work", { voiceVocabulary: { terms: ["KoeCode", "Tauri"], boosted: ["KoeCode"] } });
    const changed = rig.settings();
    expect(changed).not.toBe(settings);
    expect(changed.vocabulary).toEqual(["KoeCode", "Tauri"]);
    expect(rig.settings()).toBe(changed);
  });

  test("a session without vocabulary yet or no session followed: no terms, none worked out", async () => {
    const engine = engineState(ENGINE, [session("s-work", { name: "Escritorio", projectId: P1 }), session("s-koe", { name: "Koe", koe: true })]);
    const rig = await Rig.of(view(engine));
    expect(rig.settings().vocabulary).toEqual([]);
    expect(rig.settings().boostedVocabulary).toEqual([]);
    const adapter = rig.adapter();
    adapter.goToListening();
    expect(adapter.engine.sent("pipeline").at(-1)).toMatchObject({ permission: false, phrases: [], boosted: [] });
    rig.following = KOE;
    expect(rig.settings().vocabulary).toEqual([]);
    rig.following = null;
    expect(rig.settings().vocabulary).toEqual([]);
    expect(rig.settings().boostedVocabulary).toEqual([]);
  });
});
