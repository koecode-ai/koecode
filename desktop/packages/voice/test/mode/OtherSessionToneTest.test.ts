/*
 * The tone when another session finishes, in voice mode: the rule, and the tone sent to the voice
 * engine following the notification preferences' switch.
 */
import { NotificationPreferences } from "@koe/shell";
import { type ClientState, sessionRef } from "@koe/state";
import type { Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import type { EngineCommand } from "../../src/adapter/VoiceEngineProtocol";
import { ToneSettings } from "../../src/adapter/VoiceAudioTypes";
import { VoiceState } from "../../src/fsm/VoiceState";
import { OtherSessionTone, followOtherSessionTone } from "../../src/mode/OtherSessionTone";
import { VoiceUiState } from "../../src/mode/VoiceUiState";
import { StateValue } from "../../src/state/StateValue";
import { MemoryStore, client, engine, session } from "./fixtures";

const E = "engine-a";
const VOICE = "aaaaaaaa-0000-4000-8000-00000000000a";
const OTHER = "bbbbbbbb-0000-4000-8000-00000000000b";

const listening: VoiceUiState = { ...VoiceUiState.Initial, running: true, session: sessionRef(E, VOICE), state: VoiceState.ListeningReady };

function at(voice: Session, other: Session): ClientState {
  return client(engine(E, [voice, other]));
}

const idle = (id: string, o: Parameters<typeof session>[1] = {}) => session(id, { activity: "idle", ...o });
const working = (id: string) => session(id, { activity: "working" });

describe("OtherSessionToneTest", () => {
  it("sounds when another session ends a turn of the user in voice mode, not for the voice's own session", () => {
    const rule = new OtherSessionTone();
    expect(rule.next(at(idle(VOICE), working(OTHER)), listening.session, listening, true)).toBe(false);
    expect(rule.next(at(idle(VOICE), idle(OTHER)), listening.session, listening, true)).toBe(true);
    // The voice's own session ending: no tone.
    rule.next(at(working(VOICE), idle(OTHER)), listening.session, listening, true);
    expect(rule.next(at(idle(VOICE), idle(OTHER)), listening.session, listening, true)).toBe(false);
  });

  it("stays silent with the switch off, voice off, the speaker muted, the user speaking or a background turn", () => {
    const cases: { ui: VoiceUiState; enabled: boolean; origin?: "background" }[] = [
      { ui: listening, enabled: false },
      { ui: VoiceUiState.Initial, enabled: true },
      { ui: { ...listening, speakerMuted: true }, enabled: true },
      { ui: { ...listening, state: VoiceState.Capturing }, enabled: true },
      { ui: { ...listening, state: VoiceState.Speaking }, enabled: true },
      { ui: listening, enabled: true, origin: "background" },
    ];
    for (const each of cases) {
      const rule = new OtherSessionTone();
      rule.next(at(idle(VOICE), session(OTHER, each.origin === undefined ? { activity: "working" } : { activity: "working", origin: each.origin })), listening.session, each.ui, each.enabled);
      expect(rule.next(at(idle(VOICE), idle(OTHER)), listening.session, each.ui, each.enabled)).toBe(false);
    }
  });

  it("plays the engine's `sessiondone` tone following the preference", () => {
    const state = new StateValue<ClientState>(at(idle(VOICE), working(OTHER)));
    const preferences = new NotificationPreferences(new MemoryStore());
    const sent: EngineCommand[] = [];
    const ui = new StateValue<VoiceUiState>(listening);
    const app = { client: { state }, store: () => new MemoryStore() } as unknown as Parameters<typeof followOtherSessionTone>[0];
    const stop = followOtherSessionTone(app, ui, { send: (c) => sent.push(c), subscribe: () => {} }, () => ({ tones: ToneSettings.Default }) as never, preferences);
    state.set(at(idle(VOICE), idle(OTHER)));
    expect(sent).toEqual([expect.objectContaining({ cmd: "tone", tone: "sessiondone", speakerMuted: false })]);

    preferences.update({ otherSessionTone: false });
    state.set(at(idle(VOICE), working(OTHER)));
    state.set(at(idle(VOICE), idle(OTHER)));
    expect(sent).toHaveLength(1);
    stop();
  });
});
