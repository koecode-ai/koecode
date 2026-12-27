import { type FeatureStore, onePerApp, StoredPreferences } from "@koe/shell";

/** The voice feature's store (`store/voice.json`): its settings and this behaviour. */
export const VOICE_STORE_ID = "voice";

/**
 * How voice mode behaves on this computer: Settings › Conversation (the Mac's
 * `SharedConversationSettingsView`, kept in the app as the Mac keeps them on the device, not in an engine).
 */
export interface VoiceBehavior {
  /** Voice mode turns on once when the app opens on a ready session (off by default, as on the Mac). */
  readonly autoActivateVoice: boolean;
  /** Only one device holds voice: turning it on here turns it off on the others, and the other way round (on). */
  readonly voiceHandoff: boolean;
  /** In voice mode, back in a session with a new reply of the agent, it is read (on). */
  readonly autoReadLastMessage: boolean;
  /**
   * While the user speaks, what they are saying shows before it is sent: the provisional message at the end of the
   * chat, floating above the bar where the chat is not on screen (on). Off, nothing shows until it is sent.
   */
  readonly showLiveTranscript: boolean;
}

/** This computer’s defaults. */
export const VOICE_BEHAVIOR_DEFAULTS: VoiceBehavior = Object.freeze({
  autoActivateVoice: false,
  voiceHandoff: true,
  autoReadLastMessage: true,
  showLiveTranscript: true,
});

/** Where each one is kept in the voice feature's store (the Mac's names). */
export const VoiceBehaviorKeys: Readonly<Record<keyof VoiceBehavior, string>> = {
  autoActivateVoice: "auto_activate_voice",
  voiceHandoff: "voice_handoff",
  autoReadLastMessage: "auto_read_last_message",
  showLiveTranscript: "show_live_transcript",
};

/** The behaviour kept in `store`; a value missing or of another type is its default. */
export function readVoiceBehavior(store: FeatureStore): VoiceBehavior {
  const read = (key: keyof VoiceBehavior): boolean => {
    const value = store.get(VoiceBehaviorKeys[key]);
    return typeof value === "boolean" ? value : VOICE_BEHAVIOR_DEFAULTS[key];
  };
  return {
    autoActivateVoice: read("autoActivateVoice"),
    voiceHandoff: read("voiceHandoff"),
    autoReadLastMessage: read("autoReadLastMessage"),
    showLiveTranscript: read("showLiveTranscript"),
  };
}

/** The behaviour of voice mode, read and changed; each change is kept at once, and voice reads it at each use. */
export class VoiceBehaviorStore extends StoredPreferences<VoiceBehavior> {
  constructor(store: FeatureStore) {
    super(store, VOICE_BEHAVIOR_DEFAULTS, VoiceBehaviorKeys, readVoiceBehavior);
  }
}

/** The behaviour of voice mode in `app`: one per app, in the voice feature's store. */
export const voiceBehaviorOf = onePerApp((app) => new VoiceBehaviorStore(app.store(VOICE_STORE_ID)));
