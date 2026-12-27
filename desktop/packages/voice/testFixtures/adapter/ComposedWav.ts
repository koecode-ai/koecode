import { readFileSync, writeFileSync } from "node:fs";

/** The rate of every WAV of the voice: 16 kHz, mono, 16-bit (Android's test WAVs and the bridge's capture). */
export const WAV_RATE = 16_000;
/** The capture's frame, as the crate's `pcm::FRAME_SAMPLES`. */
const FRAME_SAMPLES = 512;

/** The samples of a 16 kHz mono 16-bit PCM WAV (its `data` chunk). */
export function readWav(path: string): Int16Array {
  const bytes = readFileSync(path);
  if (bytes.toString("ascii", 0, 4) !== "RIFF" || bytes.toString("ascii", 8, 12) !== "WAVE") throw new Error(`${path}: not a WAV`);
  let at = 12;
  let format: { channels: number; rate: number; bits: number } | null = null;
  while (at + 8 <= bytes.length) {
    const id = bytes.toString("ascii", at, at + 4);
    const size = bytes.readUInt32LE(at + 4);
    const body = at + 8;
    if (id === "fmt ") {
      format = { channels: bytes.readUInt16LE(body + 2), rate: bytes.readUInt32LE(body + 4), bits: bytes.readUInt16LE(body + 14) };
    } else if (id === "data") {
      if (format === null || format.channels !== 1 || format.rate !== WAV_RATE || format.bits !== 16) {
        throw new Error(`${path}: not 16 kHz mono 16-bit PCM (${JSON.stringify(format)})`);
      }
      const data = bytes.subarray(body, body + size);
      const samples = new Int16Array(data.length / 2);
      for (let i = 0; i < samples.length; i++) samples[i] = data.readInt16LE(i * 2);
      return samples;
    }
    at = body + size + (size % 2);
  }
  throw new Error(`${path}: no data chunk`);
}

/** Writes `samples` as a 16 kHz mono 16-bit PCM WAV. */
export function writeWav(path: string, samples: Int16Array): void {
  const header = Buffer.alloc(44);
  header.write("RIFF", 0, "ascii");
  header.writeUInt32LE(36 + samples.length * 2, 4);
  header.write("WAVE", 8, "ascii");
  header.write("fmt ", 12, "ascii");
  header.writeUInt32LE(16, 16);
  header.writeUInt16LE(1, 20);
  header.writeUInt16LE(1, 22);
  header.writeUInt32LE(WAV_RATE, 24);
  header.writeUInt32LE(WAV_RATE * 2, 28);
  header.writeUInt16LE(2, 32);
  header.writeUInt16LE(16, 34);
  header.write("data", 36, "ascii");
  header.writeUInt32LE(samples.length * 2, 40);
  const data = Buffer.alloc(samples.length * 2);
  for (let i = 0; i < samples.length; i++) data.writeInt16LE(samples[i]!, i * 2);
  writeFileSync(path, Buffer.concat([header, data]));
}

/** Seconds as samples at {@link WAV_RATE}. */
export function samplesOf(seconds: number): number {
  return Math.round(seconds * WAV_RATE);
}

/**
 * One of Android's test phrases trimmed to its speech, with 0.2 s on each side (the files have ~0.6 s of silence at
 * each end), so that a test sets the pauses between phrases itself: the crate's long dictation test does the same.
 */
export function trimmedToSpeech(samples: Int16Array): Int16Array {
  const loud = (from: number): boolean => {
    const to = Math.min(from + FRAME_SAMPLES, samples.length);
    let energy = 0;
    for (let i = from; i < to; i++) energy += samples[i]! * samples[i]!;
    return Math.sqrt(energy / (to - from)) > 300;
  };
  const frames = Math.ceil(samples.length / FRAME_SAMPLES);
  let first = -1;
  let last = -1;
  for (let f = 0; f < frames; f++) {
    if (!loud(f * FRAME_SAMPLES)) continue;
    if (first < 0) first = f;
    last = f;
  }
  if (first < 0) throw new Error("no speech in the phrase");
  const margin = samplesOf(0.2);
  return samples.slice(Math.max(0, first * FRAME_SAMPLES - margin), Math.min(samples.length, (last + 1) * FRAME_SAMPLES + margin));
}

/** A dictation composed of phrases and silences: its samples and the phrases in it, in order. */
export interface ComposedDictation<P> {
  readonly samples: Int16Array;
  readonly phrases: readonly P[];
  /** How long the phrases sound, all together, in seconds. */
  readonly speechSec: number;
}

/**
 * A long dictation: `phrases` in turn, with a pause of `openingPauseSec` between them until `openingSpeechSec` of
 * speech (the short gaps of someone talking on), then of `pauseSec` (a pause to think) until it lasts `totalSec`.
 */
export function composeDictation<P extends { readonly samples: Int16Array }>(
  phrases: readonly P[],
  plan: { readonly openingSpeechSec: number; readonly openingPauseSec: number; readonly pauseSec: number; readonly totalSec: number },
): ComposedDictation<P> {
  const parts: Int16Array[] = [];
  const used: P[] = [];
  let length = 0;
  let speech = 0;
  for (let i = 0; length < samplesOf(plan.totalSec); i++) {
    if (i > 0) {
      const pause = new Int16Array(samplesOf(speech < samplesOf(plan.openingSpeechSec) ? plan.openingPauseSec : plan.pauseSec));
      parts.push(pause);
      length += pause.length;
    }
    const phrase = phrases[i % phrases.length]!;
    parts.push(phrase.samples);
    used.push(phrase);
    length += phrase.samples.length;
    speech += phrase.samples.length;
  }
  const samples = new Int16Array(length);
  let at = 0;
  for (const part of parts) {
    samples.set(part, at);
    at += part.length;
  }
  return { samples, phrases: used, speechSec: speech / WAV_RATE };
}
