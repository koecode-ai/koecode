// @koe/voice: the voice of the desktop app, translated from Android's core:voice. No visible text.

export {
  PermissionReply,
  PermissionWord,
  QuestionReply,
  SpokenAnswers,
} from "./answer/SpokenAnswers";
export { PCM_SAMPLE_RATE, PcmClip } from "./audio/PcmClip";
export { MarkdownText } from "./text/MarkdownText";
export { VoiceContext, VoiceSessionSnapshot, type PermissionPrompt, type VoiceContextFields } from "./fsm/VoiceContext";
export { VoiceController } from "./fsm/VoiceController";
export {
  VoiceEffect,
  VoiceEffectCategory,
  voiceEffectCategory,
  voiceEffectEquals,
  voiceEffectIsAsync,
  voiceEffectShortName,
  type VoiceEffectKind,
  type VoiceEffectOf,
} from "./fsm/VoiceEffect";
export { runEffects, type VoiceEffectHandler } from "./fsm/VoiceEffectHandler";
export {
  VoiceEvent,
  VoiceEventCategory,
  voiceEventCategory,
  voiceEventEquals,
  voiceEventShortName,
  type VoiceEventKind,
  type VoiceEventOf,
} from "./fsm/VoiceEvent";
export { VoiceState } from "./fsm/VoiceState";
export { VoiceTransition, VoiceTransitions, type VoiceContextUpdate } from "./fsm/VoiceTransitions";
export { TransitionLog, type LoggedIgnored, type LoggedTransition } from "./history/TransitionLog";
export {
  AudioRouteContext,
  type AudioRouteContextFields,
} from "./route/AudioRouteContext";
export { AudioRouteController } from "./route/AudioRouteController";
export {
  AudioInputSelection,
  audioInputSelectionDescription,
  AudioRouteEffect,
  audioRouteEffectEquals,
  audioRouteEffectShortName,
  AudioRouteFailureMessage,
  AudioRouteTimer,
  audioRouteTimerDelayMs,
  audioRouteTimerEquals,
  audioRouteTimerKindKey,
  type AudioRouteEffectKind,
  type AudioRouteEffectOf,
} from "./route/AudioRouteEffect";
export type { AudioRouteEffectHandler } from "./route/AudioRouteEffectHandler";
export {
  AudioInterruptionCause,
  AudioRouteEvent,
  audioRouteEventEquals,
  audioRouteEventShortName,
  AudioStartOrigin,
  type AudioRouteEventKind,
  type AudioRouteEventOf,
  type BluetoothSettleOutcome,
} from "./route/AudioRouteEvent";
export {
  AudioFailureReason,
  AudioRouteState,
  AudioSuspensionCause,
  type AudioRouteStateKind,
} from "./route/AudioRouteState";
export {
  AudioRouteTransition,
  AudioRouteTransitions,
  type AudioRouteContextUpdate,
} from "./route/AudioRouteTransitions";
export { StateValue, type ReadonlyState } from "./state/StateValue";
export type { MonotonicClock } from "./time/MonotonicClock";
export type { TimerScheduler } from "./time/TimerScheduler";

// The adapter: the effect handler of the machines over the Rust half of the voice (koe-voice's engine).
export type { AgentEffects } from "./adapter/AgentEffects";
export { AudioCapture, SILENT_MS, TAP_STALE_MS, WATCHDOG_INTERVAL_MS, WATCHDOG_KEY } from "./adapter/AudioCapture";
export { type AudioRoutePlatform, EngineRoutePlatform } from "./adapter/AudioRoutePlatform";
export { PROCESSING_CHECK_MS, PROCESSING_FEEDBACK_KEY, ProcessingPulses } from "./adapter/ProcessingPulses";
export {
  recognitionResultOf,
  type RecognitionResult,
  TRANSCRIPTION_TIMEOUT_KEY,
  TRANSCRIPTION_TIMEOUT_MS,
  TranscriptionMatcher,
} from "./adapter/TranscriptionMatcher";
export {
  HELD_FLUSH_KEY,
  HELD_FLUSH_QUIET_MS,
  VoiceAudioAdapter,
  type VoiceAudioAdapterOptions,
  VoiceTts,
} from "./adapter/VoiceAudioAdapter";
export {
  type GateTransition,
  PROCESSING_SILENCE_MS,
  type RecognizerAvailability,
  type RecognizerChoice,
  type RecognizerResolution,
  type RecognizerSelection,
  type SpeechSettings,
  Tone,
  ToneSettings,
  toneSounds,
  USER_SILENCE_DEFAULT_SEC,
  VoiceAudioFailure,
  type VoiceAudioListener,
  type VoiceAudioSettings,
  voiceAudioSettings,
} from "./adapter/VoiceAudioTypes";
export {
  type EngineCommand,
  type EngineEvent,
  samplesFromBase64,
  samplesToBase64,
  type TtsOutcome,
  type VoiceEngineConnection,
} from "./adapter/VoiceEngineProtocol";
export { MicrotaskVoiceLoop, type VoiceLoop } from "./adapter/VoiceLoop";
export { LoopTimerScheduler, systemClock } from "./adapter/LoopTimers";

// Voice mode: one voice machine per session fed by KoeWire, and what it asks of the sessions.
export { type SpokenPhrases, VoicePhrases, type VoicePhrasesOptions, routeFailureKey } from "./mode/VoicePhrases";
export { type ObservedSession, VoiceSessionReader } from "./mode/VoiceSessionReader";
export { VoiceAgent } from "./mode/VoiceAgent";
export { VoiceError, type VoiceErrorHelp } from "./mode/VoiceError";
export { VoiceModeLog } from "./mode/VoiceModeLog";
export { SessionAgentEffects, type SessionAgentEffectsOptions } from "./mode/SessionAgentEffects";
export { VoiceUiState } from "./mode/VoiceUiState";
export { voiceStateLabelKey } from "./mode/VoiceStateLabels";
export {
  AUDIO_FAILURE_KEYS,
  CAPTURE_FAILURE_KEYS,
  captureFailureKey,
  MODEL_FAILURE_KEYS,
  modelFailureKey,
  ROUTE_FAILURE_KEYS,
  VOICE_FAILURE_UNKNOWN,
  voiceFailureKey,
} from "./mode/VoiceFailureTexts";
export {
  type MissingModel,
  type ModelCatalogIpc,
  type ModelEntry,
  type ModelState,
  MODELS_POLL_KEY,
  MODELS_POLL_MS,
  settingsVoice,
  type VoiceEntry,
  VoiceModels,
} from "./mode/VoiceModels";
export {
  canSpeak,
  type ModelsNeeded,
  showsControls,
  spoken,
  VoiceTone,
  voiceIn,
  voiceTone,
  VoiceViewModel,
  type VoiceViewModelOptions,
} from "./mode/VoiceViewModel";
export type { VoiceModeControls } from "./mode/VoiceModeControls";
export {
  HANDOFF_TIMER_KEY,
  HANDOFF_WAIT_MS,
  type HandoffEngines,
  HandoffFrames,
  HandoffLink,
  type HandoffMessage,
  VoiceHandoff,
  type VoiceHandoffOptions,
} from "./mode/VoiceHandoff";
export { AUTO_READ_DELAY_MS, AUTO_READ_KEY, VoiceCoordinator, type VoiceCoordinatorOptions } from "./mode/VoiceCoordinator";
export { tauriMicrophonePrivacy, tauriModelCatalog, tauriVoiceEngine, tauriVoiceLog, VOICE_PLUGIN, type VoicePluginIpc } from "./mode/TauriVoiceEngine";
export {
  VOICE_EXCHANGE_RENEWAL_MS,
  VOICE_EXCHANGE_TIMER_KEY,
  type VoiceExchangeSend,
  VoiceExchangeReporter,
  type VoiceExchangeReporterOptions,
  voiceExchangeSession,
} from "./mode/VoiceExchange";
export { startVoiceMode, voiceBar, voiceFeature, voiceMode, voiceTestOpen } from "./feature";
export {
  defaultVoiceLocale,
  readVoicePreferences,
  TONE_VOLUMES,
  type ToneVolume,
  toneVolume,
  VoicePreferences,
  VoiceSettingKeys,
  type VoiceSettingsEditor,
  VoiceSettingsStore,
  VoiceSilence,
  VoiceSpeed,
} from "./settings/VoicePreferences";
export { followingSettings, type VoiceReading, VoiceSettingsReader } from "./settings/VoiceSettingsReader";
export { readVoiceBehavior, VOICE_BEHAVIOR_DEFAULTS, VOICE_STORE_ID, type VoiceBehavior, VoiceBehaviorKeys, VoiceBehaviorStore, voiceBehaviorOf } from "./settings/VoiceBehavior";
export { languageName, languagePart, PARAKEET_LANGUAGES, voiceDisplayName, voiceLanguages, voicesOf } from "./settings/VoiceCatalog";
export { EngineVoiceSpeech, SPEECH_TEST_FIRST_MESSAGE, type VoiceSpeech } from "./settings/VoiceSpeech";
export { VoiceSettingsState, VoiceSettingsViewModel, type VoiceSettingsViewModelOptions, type VoiceTestKind } from "./settings/VoiceSettingsViewModel";
export { ConversationSettings, ConversationSettingsView } from "./settings/ConversationSettings";
export {
  formatBytes,
  holdsBar,
  missingModelText,
  PROVISIONAL_FADE_MS,
  ProvisionalMessageView,
  VoiceMeter,
  VoiceNotesView,
  VoiceSkipView,
  VoiceStartView,
  VoiceFinishView,
  WaveButtonView,
} from "./bar/VoiceBar";
export { VoiceStatusIndicator, VoiceStatusIndicatorView, voiceIndicatorLabel } from "./bar/VoiceStatusIndicator";
export {
  MicUnavailableError,
  PERMISSION_DENIED,
  VOICE_TEST_STEPS,
  type VoiceDownload,
  VoiceTestFailure,
  type VoiceTestModels,
  VoiceTestPhase,
  VoiceTestStep,
  VoiceTestViewModel,
  type VoiceTrial,
} from "./trial/VoiceTestViewModel";
export {
  EngineVoiceTrial,
  type EngineVoiceTrialOptions,
  VOICE_TRIAL_FIRST_ID,
  VOICE_TRIAL_ROUTES_KEY,
  VOICE_TRIAL_ROUTES_WAIT_MS,
  VOICE_TRIAL_SILENCE_SEC,
} from "./trial/EngineVoiceTrial";
export { VOICE_TEST_WELCOME_ORDER, VoiceTest, VoiceTestDialog, VoiceTestView, VoiceTestWelcomeStep } from "./trial/VoiceTestView";
