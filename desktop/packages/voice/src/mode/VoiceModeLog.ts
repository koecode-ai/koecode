/**
 * Where voice mode writes its lines of the voice log (Android's `VoiceLogger`): an event name and its fields, never
 * shown to the user. The app writes them next to the crate's (`voice.jsonl`); the tests record them.
 */
export interface VoiceModeLog {
  log(event: string, fields?: Readonly<Record<string, string | number | boolean | null>>): void;
}

export const VoiceModeLog = {
  /** A log that writes nothing. */
  NONE: { log: () => undefined } as VoiceModeLog,
};
