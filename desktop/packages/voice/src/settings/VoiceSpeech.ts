import type { SpeechSettings } from "../adapter/VoiceAudioTypes";
import type { EngineEvent, VoiceEngineConnection } from "../adapter/VoiceEngineProtocol";

/**
 * How the settings say their test phrase (Android's `VoiceSpeech`): `say` resolves when the phrase ended, failed or was
 * stopped; `stop` stops it at once («Detener»).
 */
export interface VoiceSpeech {
  say(text: string, speech: SpeechSettings): Promise<void>;
  stop(): void;
}

/** The messages of the settings' test are numbered from here, far from voice mode's own (1, 2, 3…). */
export const SPEECH_TEST_FIRST_MESSAGE = 1_000_000_000;

/**
 * The settings' «Probar» over the voice engine of the app: the phrase goes to the engine's TTS queue as one more
 * message with a number of its own, and its `ttsStarted`/`ttsFinished` are {@link handle}d here, never by voice mode's
 * adapter. The engine starts on first use, as with voice mode.
 */
export class EngineVoiceSpeech implements VoiceSpeech {
  private readonly engine: VoiceEngineConnection;
  private next = SPEECH_TEST_FIRST_MESSAGE;
  private readonly pending = new Map<number, () => void>();

  constructor(engine: VoiceEngineConnection) {
    this.engine = engine;
  }

  say(text: string, speech: SpeechSettings): Promise<void> {
    const message = ++this.next;
    return new Promise((resolve) => {
      this.pending.set(message, resolve);
      this.engine.send({ cmd: "speak", message, text, locale: speech.locale ?? "en-US", voice: speech.voiceId, speed: speech.speed });
    });
  }

  stop(): void {
    if (this.pending.size === 0) return;
    this.engine.send({ cmd: "stopTts" });
    this.finishAll();
  }

  /** Whether `event` is about one of the test's messages (then it is the test's alone). */
  static owns(event: EngineEvent): boolean {
    return (event.event === "ttsStarted" || event.event === "ttsFinished") && event.message > SPEECH_TEST_FIRST_MESSAGE;
  }

  /** Hears an event of the engine; true when it was the test's. */
  handle(event: EngineEvent): boolean {
    if (!EngineVoiceSpeech.owns(event)) return false;
    if (event.event === "ttsFinished") {
      const done = this.pending.get(event.message);
      this.pending.delete(event.message);
      done?.();
    }
    return true;
  }

  private finishAll(): void {
    const waiting = [...this.pending.values()];
    this.pending.clear();
    for (const done of waiting) done();
  }
}
