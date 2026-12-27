/*
 * The page's double of voice: the voice feature of the app with the `koe-voice` plugin replaced. In a browser the
 * plugin is not there, and Settings › Conversation would show an empty catalog; here voice mode starts over a
 * scripted voice engine and a made-up catalog (a recognizer and a model with three voices, installed, and a light voice to download), so the settings show what a
 * set-up computer shows. Nothing reaches a microphone or a speaker.
 *
 * - The voice test runs against the scripted engine: it allows the microphone, loads at once (or never, with
 *   {@link harnessVoice}`.holdLoad`, to show the loading steps), hears «{@link HEARD}» as soon as it listens and
 *   reads the reply back at once. With {@link harnessVoice}`.download` the recognizer and the voices' model are not
 *   in yet: the test offers the voice's download, or shows it downloading or installing.
 * - The voice bar's states are set by the screens ({@link showVoice}, {@link showModelsNeeded}) on the running voice
 *   mode, instead of a microphone and an agent moving them.
 */
import type { Feature } from "@koe/shell";
import type { SessionRef } from "@koe/state";
import {
  type EngineCommand,
  type EngineEvent,
  type MissingModel,
  type ModelCatalogIpc,
  type ModelEntry,
  type ModelsNeeded,
  type StateValue,
  type VoiceEngineConnection,
  type VoiceEntry,
  VoiceModeLog,
  type VoiceUiState,
  startVoiceMode,
  voiceBar,
  voiceFeature,
  voiceMode,
} from "@koe/voice";

const MODELS: readonly ModelEntry[] = [
  { id: "recognizer-sample", kind: "recognizer", downloadBytes: 480_000_000, installedBytes: 640_000_000, voices: [], state: { kind: "installed" } },
  { id: "voices-sample", kind: "voice", downloadBytes: 320_000_000, installedBytes: 350_000_000, voices: ["ava", "leo", "lucia"], state: { kind: "installed" } },
  { id: "voice-light-sample", kind: "voice", downloadBytes: 63_000_000, installedBytes: 64_000_000, voices: ["nora"], state: { kind: "absent" } },
];

const VOICES: readonly VoiceEntry[] = [
  { id: "ava", name: "Ava", locale: "en-US", quality: 400, model: "voices-sample", installed: true },
  { id: "nora", name: "Nora", locale: "en-US", quality: 300, model: "voice-light-sample", installed: false },
  { id: "leo", name: "Leo", locale: "en-GB", quality: 300, model: "voices-sample", installed: true },
  { id: "lucia", name: "Lucía", locale: "es-ES", quality: 400, model: "voices-sample", installed: true },
];

/** The recognizer and the model of the settings' voices as {@link harnessVoice}`.download` leaves them. */
function models(): readonly ModelEntry[] {
  const download = harnessVoice.download;
  if (download === null) return MODELS;
  // Both download at once; installing, the voices' model (the smaller one) is already in; failed, the recognizer's
  // download was cut, with the voices' still to start.
  const states: Readonly<Record<NonNullable<typeof download>, readonly [ModelEntry["state"], ModelEntry["state"]]>> = {
    absent: [{ kind: "absent" }, { kind: "absent" }],
    downloading: [
      { kind: "downloading", bytes: 290_000_000, totalBytes: 480_000_000 },
      { kind: "downloading", bytes: 200_000_000, totalBytes: 320_000_000 },
    ],
    installing: [{ kind: "installing" }, { kind: "installed" }],
    failed: [{ kind: "failed", error: "network", partialBytes: 290_000_000 }, { kind: "absent" }],
  };
  const [recognizer, voices] = states[download];
  return MODELS.map((model) => (model.id === "recognizer-sample" ? { ...model, state: recognizer } : model.id === "voices-sample" ? { ...model, state: voices } : model));
}

const catalog: ModelCatalogIpc = {
  models: () => Promise.resolve(models()),
  voices: (language) => Promise.resolve(language === null ? VOICES : VOICES.filter((voice) => voice.locale.toLowerCase().startsWith(language.toLowerCase()))),
  download: () => Promise.resolve(),
  cancel: () => Promise.resolve(),
  remove: () => Promise.resolve(),
};

/** What the voice test hears (the scripted engine's transcription). */
export const HEARD = "Testing the microphone of my workstation";

/** How the scripted engine behaves; a screen sets it in its `sample`, before the app boots. */
export const harnessVoice = {
  /** `load` is never answered: the voice test stays on its loading steps. */
  holdLoad: false,
  denied: false,
  /** The capture starts and hears speech but never ends it: the voice test stays listening (`waveform.circle`). */
  holdCapture: false,
  /**
   * The voice the test needs is not in: `absent` offers its download, `downloading` and `installing` show it on its
   * way, `failed` says why it stopped and offers it again. Null: everything is installed.
   */
  download: null as "absent" | "downloading" | "installing" | "failed" | null,
};

/**
 * A voice engine that answers what the voice test asks: the routes (microphone allowed), `load`, a capture that hears
 * {@link HEARD} at once, and every phrase spoken at once. Voice mode itself is never turned on by it.
 */
class ScriptedVoiceEngine implements VoiceEngineConnection {
  private readonly listeners: ((event: EngineEvent) => void)[] = [];
  private nextId = 1;

  send(command: EngineCommand): void {
    switch (command.cmd) {
      case "routes":
        this.emit({ event: "routes", bluetoothInputIds: [], routeHasBluetooth: false, micPermission: !harnessVoice.denied });
        break;
      case "load":
        if (!harnessVoice.holdLoad) this.emit({ event: "loaded", generation: command.generation, selection: null, failure: null });
        break;
      case "prepareSpeech":
        this.emit({ event: "speechPrepared", token: command.token, error: null });
        break;
      case "speak":
        this.emit({ event: "ttsStarted", message: command.message });
        this.emit({ event: "ttsFinished", message: command.message, outcome: "Completed", error: null, idle: true });
        break;
      case "captureStart": {
        const id = this.nextId++;
        this.emit({ event: "captureStarted", run: command.run, routeHasBluetooth: false });
        this.emit({ event: "speechStarted", run: command.run, id });
        if (harnessVoice.holdCapture) break;
        this.emit({ event: "utterance", run: command.run, id, streamed: true, samples: "" });
        this.emit({ event: "result", id, text: HEARD, error: null });
        break;
      }
      default:
        break;
    }
  }

  subscribe(onEvent: (event: EngineEvent) => void): void {
    this.listeners.push(onEvent);
  }

  /** After the caller's turn, as the plugin's events come. */
  private emit(event: EngineEvent): void {
    setTimeout(() => {
      for (const listener of this.listeners) listener(event);
    }, 0);
  }
}

/** The voice feature over the doubles. */
export function harnessVoiceFeature(windows: boolean): Feature {
  return {
    ...voiceFeature,
    start: (app) => startVoiceMode(app, new ScriptedVoiceEngine(), catalog, VoiceModeLog.NONE, windows ? () => {} : null),
  };
}

/**
 * Shows `changes` of voice mode's state in the bar and the status indicator, as if voice were on: voice mode
 * publishes its state in a `StateValue`, which the harness writes to (nothing in the app does). It holds until voice
 * mode publishes again, which nothing does on a settled screen.
 */
export function showVoice(session: SessionRef, changes: Partial<VoiceUiState>): void {
  const coordinator = voiceMode.value;
  if (coordinator === null) throw new Error("voice mode is not running");
  const ui = coordinator.ui as StateValue<VoiceUiState>;
  ui.set({ ...ui.value, session, running: true, ...changes });
}

/** The note of the models voice lacks over `session`'s bar, as when its wave button found them missing. */
export function showModelsNeeded(session: SessionRef, missing: readonly MissingModel[]): void {
  const bar = voiceBar.value;
  if (bar === null) throw new Error("voice mode is not running");
  (bar.needed as StateValue<ModelsNeeded | null>).set({ ref: session, missing });
}
