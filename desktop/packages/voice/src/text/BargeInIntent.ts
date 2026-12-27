import type { BargeInIntent } from "../fsm/VoiceEvent";

/**
 * What the user meant by talking over Koe (barge-in): the engine heard 300 ms of speech while Koe spoke, Koe holds,
 * and the transcription decides. The adapter decides it and the VoiceFSM acts on it, so the machine holds no words of
 * any language. The echo canceller leaves little of Koe's voice, but what it leaves is transcribed as
 * a short filler («Yeah.», «Okay.», «Thank you.»: 14 of 14 in the bench) or as a few of Koe's own words: Koe goes on.
 * A word that asks it to be quiet stops it, as a skip. Anything else is the user's next message: Koe stops and it is
 * sent.
 */
/** What the echo leaves, and what a listener says to show they follow (Koe goes on). */
const FILLERS = new Set([
  "",
  "yeah",
  "yes",
  "yep",
  "okay",
  "ok",
  "thank you",
  "thanks",
  "right",
  "uh",
  "um",
  "uh huh",
  "mhm",
  "mm",
  "hmm",
  "ah",
  "oh",
  "eh",
  "sí",
  "si",
  "vale",
  "gracias",
  "ajá",
  "aja",
  "ya",
  "bueno",
  "claro",
  "mm hmm",
]);

/** Words that ask Koe to be quiet. */
const STOPS = new Set([
  "stop",
  "wait",
  "enough",
  "quiet",
  "shut up",
  "hold on",
  "para",
  "espera",
  "basta",
  "calla",
  "cállate",
  "callate",
  "silencio",
  "vale para",
  "vale ya",
  "ya está",
  "ya esta",
  "no",
]);

/** The longest run of Koe's own words taken as echo. */
const MAX_ECHO_WORDS = 4;

/** Lower case, the punctuation gone, one space between words. */
function normalized(text: string): string {
  return text
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s]/gu, " ")
    .replace(/\s+/g, " ")
    .trim();
}

/** What `text`, transcribed while Koe said `koeText`, means. */
export function bargeInIntent(text: string, koeText: string | null): BargeInIntent {
  const said = normalized(text);
  if (FILLERS.has(said)) return "echo";
  if (STOPS.has(said)) return "stop";
  // A few of Koe's own words, in its order: its voice, not the user's.
  if (koeText !== null && said.split(" ").length <= MAX_ECHO_WORDS && ` ${normalized(koeText)} `.includes(` ${said} `)) {
    return "echo";
  }
  return "message";
}
