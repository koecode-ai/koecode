/** The sample rate of the whole voice pipeline: 16 kHz mono, 16-bit (Android's `Pcm.SAMPLE_RATE`). */
export const PCM_SAMPLE_RATE = 16_000;

/**
 * A finished piece of 16-bit mono audio: an utterance (`SpeechEnded`, `TranscribeAudio`), or a clip to play. Equal
 * by content, as Kotlin's (a bare array compares by reference): {@link equals}.
 *
 * Only finished utterances cross from the crate koe-voice to TypeScript; the audio frame by frame stays in Rust
 *.
 *
 * Android's `PcmClip` of `audio/AudioOutput.kt`.
 */
export class PcmClip {
  readonly samples: Int16Array;
  readonly sampleRate: number;

  constructor(samples: Int16Array | readonly number[], sampleRate: number = PCM_SAMPLE_RATE) {
    if (!(sampleRate > 0)) throw new RangeError(`sampleRate ${sampleRate}`);
    this.samples = samples instanceof Int16Array ? samples : Int16Array.from(samples);
    this.sampleRate = sampleRate;
  }

  get durationMs(): number {
    return Math.trunc((this.samples.length * 1000) / this.sampleRate);
  }

  equals(other: unknown): boolean {
    if (!(other instanceof PcmClip) || other.sampleRate !== this.sampleRate) return false;
    if (other.samples.length !== this.samples.length) return false;
    for (let i = 0; i < this.samples.length; i++) if (other.samples[i] !== this.samples[i]) return false;
    return true;
  }

  /** Kotlin's `31 * samples.contentHashCode() + sampleRate`, in 32-bit integers. */
  hashCode(): number {
    let content = 1;
    for (const sample of this.samples) content = (Math.imul(31, content) + sample) | 0;
    return (Math.imul(31, content) + this.sampleRate) | 0;
  }

  toString(): string {
    return `PcmClip(${this.samples.length} samples @ ${this.sampleRate} Hz)`;
  }
}
