// The test doubles the voice tests share (Android's core:voice testFixtures), exported as @koe/voice/testFixtures.

export { voiceEqualityTester } from "./equality";
export { RecordingVoiceEffects, type RecordedVoiceTransition } from "./fsm/RecordingVoiceEffects";
export { permission, speechEnded, VoiceFsmRig } from "./fsm/VoiceFsmRig";
export { RecordingAudioRouteEffects } from "./route/RecordingAudioRouteEffects";
export { FakeClock, FakeTimerScheduler } from "./time/FakeTimers";
export { AdapterRig, ES, RecordingAgent, RecordingListener } from "./adapter/AdapterRig";
export {
  FAKE_OUTPUT_LATENCY_MS,
  FakeDetector,
  FakeOutput,
  FakeRecognizer,
  FakeRoutes,
  FakeSession,
  FakeVoiceEngine,
  type Frame,
  phrase,
  type Play,
  ScriptedSource,
  SPEAKER_MARGIN_MS,
} from "./adapter/FakeVoiceEngine";
export { ManualExecutor } from "./adapter/ManualExecutor";
