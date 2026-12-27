/*
 * The tone when another session finishes (the Mac's `playBackgroundSessionReadyToneIfEnabled`): in
 * voice mode, a short tone (the crate's `sessiondone`) when a session other than the one voice follows ends a turn
 * of the user, if the preference is on. Not while the user speaks or the agent's answer is being read (the tone would
 * land inside the utterance or over the speech), nor with the speaker muted, as on the Mac.
 *
 * `OtherSessionTone` is the pure rule; `followOtherSessionTone` plays it with the voice engine.
 */
import { type NotificationPreferences, notificationPreferencesOf } from "@koe/shell";
import type { AppContext } from "@koe/shell";
import { type ClientState, type SessionRef, parseRefKey, refKey } from "@koe/state";
import { turnEnded } from "@koe/sessions";
import type { Session } from "@koecode/koewire";
import { Tone, type VoiceAudioSettings } from "../adapter/VoiceAudioTypes";
import type { VoiceEngineConnection } from "../adapter/VoiceEngineProtocol";
import { VoiceState } from "../fsm/VoiceState";
import type { ReadonlyState } from "../state/StateValue";
import { VoiceUiState } from "./VoiceUiState";

/** Whether `ui` lets the tone sound: voice on, speaker on, and nobody speaking. */
export function toneMaySound(ui: VoiceUiState): boolean {
  if (!VoiceUiState.isActive(ui) || ui.speakerMuted) return false;
  return ui.state !== VoiceState.Capturing && ui.state !== VoiceState.Transcribing && ui.state !== VoiceState.Speaking;
}

export class OtherSessionTone {
  /** The sessions as of the previous call, by `refKey`. */
  private previous = new Map<string, Session>();

  /**
   * Whether the tone sounds for the change to `state`: `voice` is the session voice follows (its own end is no
   * news), `ui` voice's state now and `enabled` the preference.
   */
  next(state: ClientState, voice: SessionRef | null, ui: VoiceUiState, enabled: boolean): boolean {
    const voiceKey = voice === null ? null : refKey(voice);
    let ended = false;
    const now = new Map<string, Session>();
    for (const engine of state.engines) {
      if (!engine.state.sessionsLoaded) {
        // Not loaded now: its last loaded sessions stay for the next comparison.
        for (const [key, session] of this.previous) if (parseRefKey(key)?.engineId === engine.engineId) now.set(key, session);
        continue;
      }
      for (const session of engine.state.sessions.values()) {
        const key = refKey(engine.state.ref(session.id));
        now.set(key, session);
        const before = this.previous.get(key);
        if (before !== undefined && key !== voiceKey && turnEnded(before, session)) ended = true;
      }
    }
    this.previous = now;
    return ended && enabled && toneMaySound(ui);
  }
}

/** The tone's token space, apart from the adapter's own tones (whose ends it waits for). */
const TOKEN_BASE = 1_000_000_000;

/**
 * Plays {@link OtherSessionTone} for `app` with `engine` while voice runs: `ui` is voice's state, `settings` the voice
 * settings (the tones' switch and volume). The function returned stops it.
 */
export function followOtherSessionTone(
  app: Pick<AppContext, "client" | "store">,
  ui: ReadonlyState<VoiceUiState>,
  engine: VoiceEngineConnection,
  settings: () => VoiceAudioSettings,
  preferences: NotificationPreferences = notificationPreferencesOf(app),
): () => void {
  const rule = new OtherSessionTone();
  let tokens = TOKEN_BASE;
  const update = (state: ClientState) => {
    const now = ui.value;
    if (!rule.next(state, now.session, now, preferences.value.otherSessionTone)) return;
    engine.send({ cmd: "tone", token: ++tokens, tone: Tone.SessionDone, settings: settings().tones, speakerMuted: now.speakerMuted });
  };
  rule.next(app.client.state.value, ui.value.session, ui.value, false);
  return app.client.state.subscribe(update);
}
