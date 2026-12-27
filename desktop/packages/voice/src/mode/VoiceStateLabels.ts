import type { TextKey } from "@koe/texts";
import { VoiceState } from "../fsm/VoiceState";

/**
 * The text key of the name of a voice state, for the voice indicator of the status bar: the iPhone's names of the
 * Watch (`voice_phase_*`, `WatchBridge.phase(for:)`), with «Pensando» while the agent works on what was said and
 * «Micrófono silenciado» while listening with the mic muted: the mute, never «paused», since the session's own state
 * shows apart in the status bar (the iPhone's Live Activity and Android's notification say both in one line).
 *
 * Android's `voice/VoiceStateLabels.kt` (`labelRes`).
 */
export function voiceStateLabelKey(state: VoiceState, micMuted = false): TextKey {
  switch (state) {
    case VoiceState.Inactive:
      return "voice_phase_inactive";
    case VoiceState.Initializing:
      return "voice_phase_starting";
    case VoiceState.ListeningReady:
      return micMuted ? "voice_mic_muted" : "voice_phase_listening";
    case VoiceState.Capturing:
      return "voice_phase_listening";
    case VoiceState.Transcribing:
      return "voice_phase_processing";
    case VoiceState.WaitingForAgent:
      return "voice_phase_thinking";
    case VoiceState.Speaking:
      return "voice_phase_speaking";
    case VoiceState.AwaitingPermission:
      return "voice_phase_permission";
    case VoiceState.Error:
      return "voice_error";
  }
  return "voice_phase_inactive";
}
