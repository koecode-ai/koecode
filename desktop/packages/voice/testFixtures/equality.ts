import { PcmClip } from "../src/audio/PcmClip";

/**
 * Kotlin's `equals` where Vitest's deep equality differs, for `toEqual` and the matchers that use it:
 *   - two `PcmClip`s are equal by content and rate (Kotlin's `PcmClip.equals`);
 *   - every `VoiceEvent.ToolFinished` equals every other, as in Swift (its tool and tool use id are ignored).
 * Anything else is left to Vitest (`undefined`).
 */
export function voiceEqualityTester(a: unknown, b: unknown): boolean | undefined {
  if (a instanceof PcmClip && b instanceof PcmClip) return a.equals(b);
  if (isToolFinished(a) && isToolFinished(b)) return true;
  return undefined;
}

function isToolFinished(value: unknown): boolean {
  return (
    typeof value === "object" &&
    value !== null &&
    (value as { kind?: unknown }).kind === "ToolFinished" &&
    "tool" in value &&
    "toolUseId" in value
  );
}
