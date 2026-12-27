import { type AppContext, type Feature, slot } from "@koe/shell";
import { type EngineId, StateValue, deviceMethod } from "@koe/koewire-client";
import { promptTaps } from "@koe/sessions";
import { type SessionRef, sameRef, sessionRef } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";
import { LoopTimerScheduler, systemClock } from "./adapter/LoopTimers";
import type { EngineEvent, VoiceEngineConnection } from "./adapter/VoiceEngineProtocol";
import { MicrotaskVoiceLoop } from "./adapter/VoiceLoop";
import { VoiceBarButton, VoiceBarNotes, VoiceBarRow, VoiceChatTail } from "./bar/VoiceBar";
import { VoiceStatusIndicator } from "./bar/VoiceStatusIndicator";
import { runningVoice, voiceTestOpen } from "./mode/running";
import { tauriMicrophonePrivacy, tauriModelCatalog, tauriVoiceEngine, tauriVoiceLog } from "./mode/TauriVoiceEngine";
import { VoiceAgent } from "./mode/VoiceAgent";
import { VoiceCoordinator } from "./mode/VoiceCoordinator";
import { VoiceExchangeReporter } from "./mode/VoiceExchange";
import { HandoffLink } from "./mode/VoiceHandoff";
import { type ModelCatalogIpc, type ModelState, VoiceModels } from "./mode/VoiceModels";
import { VoiceModeLog } from "./mode/VoiceModeLog";
import { VoicePhrases } from "./mode/VoicePhrases";
import { VoiceUiState } from "./mode/VoiceUiState";
import { VoiceViewModel } from "./mode/VoiceViewModel";
import { ConversationSettings } from "./settings/ConversationSettings";
import { VOICE_STORE_ID, voiceBehaviorOf } from "./settings/VoiceBehavior";
import { defaultVoiceLocale, VoiceSettingsStore } from "./settings/VoicePreferences";
import { followingSettings, VoiceSettingsReader } from "./settings/VoiceSettingsReader";
import { VoiceSettingsViewModel } from "./settings/VoiceSettingsViewModel";
import { EngineVoiceSpeech } from "./settings/VoiceSpeech";
import type { ReadonlyState } from "./state/StateValue";
import { EngineVoiceTrial } from "./trial/EngineVoiceTrial";
import { VOICE_TEST_WELCOME_ORDER, VoiceTestWelcomeStep } from "./trial/VoiceTestView";
import { VoiceTestViewModel } from "./trial/VoiceTestViewModel";
import { followOtherSessionTone } from "./mode/OtherSessionTone";

export { voiceBar, voiceMode, voiceTestOpen } from "./mode/running";

/**
 * `engine` as voice mode's adapter sees it: its `model` events are also told to `models` (the adapter ignores them),
 * and the speech of the settings' «Probar» and everything the voice test does are theirs alone.
 */
function sharedEngine(
  engine: VoiceEngineConnection,
  models: VoiceModels,
  speech: EngineVoiceSpeech,
  trial: () => EngineVoiceTrial | null,
): VoiceEngineConnection {
  return {
    send: (command) => engine.send(command),
    subscribe: (onEvent) =>
      engine.subscribe((event: EngineEvent) => {
        // The voice test's, also once it closed.
        if (trial()?.handle(event) === true || EngineVoiceTrial.owns(event)) return;
        if (speech.handle(event)) return;
        if (event.event === "model") models.modelChanged(event.id, event.state as ModelState);
        onEvent(event);
      }),
  };
}

/**
 * Starts voice mode in the app: the connection to the `koe-voice` plugin, the voice loop with its timers, the
 * {@link VoiceCoordinator} over the app's sessions and dispatcher with the handoff over every engine, the voice exchange
 * with each engine's Koe, the models' catalog and the voice bar's model. What it returns stops voice (Koe's engine
 * hears the exchange end first) and lets the plugin's services go, when the app closes.
 *
 * @param engine the voice engine; the plugin's unless said (the tests' fake).
 * @param catalog the models' catalog; the plugin's unless said (none outside Tauri: nothing is missing).
 * @param log voice mode's lines of the voice log; the plugin's unless said.
 * @param microphonePrivacy opens the system's privacy settings of the microphone; the plugin's on Windows and macOS unless said.
 */
export function startVoiceMode(
  app: AppContext,
  engine?: VoiceEngineConnection,
  catalog: ModelCatalogIpc | null = tauriModelCatalog(),
  log: VoiceModeLog = tauriVoiceLog(),
  microphonePrivacy?: (() => void) | null,
): () => void {
  const loop = new MicrotaskVoiceLoop((error) => console.error("[koe-voice] voice loop", error));
  const timers = new LoopTimerScheduler(loop);
  // This computer's voice settings, read at each use: a change applies from the next utterance, sentence or tone.
  const store = new VoiceSettingsStore(app.store(VOICE_STORE_ID), defaultVoiceLocale(app.language));
  // Settings › Conversation, read at each use too.
  const behavior = voiceBehaviorOf(app);
  const saveFailed = new StateValue(false);
  const stopSaving = app.store(VOICE_STORE_ID).onSave?.(saved => {
    if (!saved) {
      store.reload();
      behavior.reload();
    }
    saveFailed.set(!saved);
  });
  const models = new VoiceModels(catalog, timers, (command, error) => console.error(`[koe-voice] ${command}`, error));
  const reader = new VoiceSettingsReader(store.preferences, () => defaultVoiceLocale(app.language), undefined, models.entries);
  // Koe speaks with Koe's voice; every other session with the general one.
  let following: () => SessionRef | null = () => null;
  // The recognizer's hotwords are the followed session's voice vocabulary, worked out by its engine
  // (`Session.voice_vocabulary`).
  const settings = followingSettings(reader, app.client.state, () => following());
  const phrases = new VoicePhrases({ voiceLocale: () => reader.locale(), interfaceLanguage: () => app.language });
  const voiceEngine = engine ?? tauriVoiceEngine((command, error) => console.error(`[koe-voice] ${command}`, error));
  const speech = new EngineVoiceSpeech(voiceEngine);
  let trial: EngineVoiceTrial | null = null;
  const coordinator = new VoiceCoordinator({
    client: app.client.state,
    agent: VoiceAgent.of(app.dispatcher),
    engine: sharedEngine(voiceEngine, models, speech, () => trial),
    loop,
    clock: systemClock,
    timers,
    settings,
    phrases,
    engineText: (text) => phrases.engineText(text),
    // Only one device holds voice: the handoff talks to every engine connected.
    handoffLink: HandoffLink.of(app.client, log),
    behavior: () => behavior.value,
    log,
  });
  // While the user talks with Koe by voice, its engine holds Koe's notices (`session.voice_exchange`).
  const exchange = new VoiceExchangeReporter({ send: VoiceExchangeReporter.sender(app.dispatcher, log), timers });
  following = () => coordinator.ui.value.session;
  // macOS: a microphone the system denies offers its privacy settings.
  const openMicrophonePrivacy = microphonePrivacy === undefined ? tauriMicrophonePrivacy((error) => console.error("[koe-voice] open_microphone_privacy", error)) : microphonePrivacy;
  const bar = new VoiceViewModel({ voiceUi: coordinator.ui, controls: () => coordinator, models, settings, openMicrophonePrivacy, behavior: behavior.state });
  const stopTaps = promptTaps(app.dispatcher).subscribe((tap) => bar.promptTapped(tap));
  const voiceModeOn = derivedState(coordinator.ui, (ui) => ui.running || VoiceUiState.isActive(ui));
  const settingsModel = () =>
    new VoiceSettingsViewModel({
      preferences: store.preferences,
      editor: store,
      reader,
      catalog,
      models,
      speech,
      testPhrase: (locale) => new VoicePhrases({ voiceLocale: () => locale, interfaceLanguage: () => app.language }).testPhrase(),
      voiceModeOn,
      openVoiceTest: () => voiceTestOpen.set(true),
    });
  // The voice test on the same engine: voice mode stops first, and it is not turned on again when the test closes.
  const testModel = () => {
    const engineTrial = new EngineVoiceTrial({
      engine: voiceEngine,
      settings: () => reader.current(),
      timers,
      stopVoiceMode: async () => {
        coordinator.deactivate();
        // Once voice mode's stop reached the engine (it is posted to the voice loop, and posts its own steps).
        await new Promise<void>((resolve) => loop.post(() => loop.post(resolve)));
      },
      missingModels: (current) => models.missing(current),
      speakNow: () => phrases.speakNow(),
      response: (heard) => phrases.testResponse(heard),
      onRelease: () => {
        if (trial === engineTrial) trial = null;
      },
    });
    trial?.release();
    trial = engineTrial;
    return new VoiceTestViewModel(engineTrial, models);
  };
  coordinator.start(behavior.value.autoActivateVoice ? app.selectedSession() : null, (ref) => {
    void bar.wave(ref, () => behavior.value.autoActivateVoice && sameRef(ref, app.selectedSession()) &&
      app.client.state.value.session(ref)?.status === "running" && app.client.state.value.engine(ref.engineId)?.isConnected === true);
  });
  exchange.follow(coordinator.ui, app.client.state);
  // In voice mode, a tone when another session finishes (the notification preferences' switch).
  const stopTone = followOtherSessionTone(app, coordinator.ui, voiceEngine, settings);
  const running = { coordinator, bar, saveFailed, settings: store, settingsModel, testModel, openMicrophonePrivacy };
  runningVoice.set(running);
  return () => {
    stopSaving?.();
    stopTaps();
    stopTone();
    speech.stop();
    trial?.release();
    voiceTestOpen.set(false);
    // Before voice stops: the exchange ends with `active: false`, while the connections are still open.
    void exchange.close();
    bar.close();
    models.close();
    coordinator.shutdown();
    timers.cancelAll();
    if (runningVoice.value === running) runningVoice.set(null);
  };
}

/** `source` read through `read`, for as long as the app runs. */
function derivedState<T, R>(source: ReadonlyState<T>, read: (value: T) => R): ReadonlyState<R> {
  const value = new StateValue<R>(read(source.value));
  source.subscribe((each) => value.set(read(each)));
  return value;
}

/**
 * `voice.end`: the agent of a session turned voice mode off (its `end_voice_mode`). The engine sends it only to the
 * device whose spoken prompt the agent last took; the answer says whether voice was on in that session here
 * ({@link VoiceCoordinator.endByAgent}). Before the app started voice, or after it stopped, it is off.
 */
const voiceEnd = deviceMethod(RpcMethods.VoiceEnd, async ({ engineId, params }) => {
  const coordinator = runningVoice.value?.coordinator;
  if (coordinator === undefined) return { ended: false };
  return { ended: await coordinator.endByAgent(sessionRef(engineId as EngineId, params.sessionId.toLowerCase())) };
});

/**
 * The voice of the app: voice mode over every engine's sessions, its «Modo voz» tag in the Agent tab's status bar,
 * its parts of the session's chat bar (the wave, its row, its notes and what the user is saying), and its settings in Settings › Conversation (this computer's, so with no engine picker).
 */
export const voiceFeature: Feature = {
  id: "voice",
  slots: [
    // «Modo voz», last in the Agent tab's status bar: after the state (0), the tool and usage, and git (10).
    slot("session.agentStatus", { id: "voice", order: 30, render: ({ ref }) => <VoiceStatusIndicator sessionRef={ref} /> }),
    // Its parts of the chat bar, there on every tab: voice follows the session on screen.
    slot("session.barButton", { id: "voice", order: 0, render: ({ ref }) => <VoiceBarButton sessionRef={ref} /> }),
    slot("session.barVoice", { id: "voice", order: 0, render: ({ ref, part }) => <VoiceBarRow sessionRef={ref} part={part} /> }),
    slot("session.barNotes", { id: "voice", order: 0, render: ({ ref }) => <VoiceBarNotes sessionRef={ref} /> }),
    slot("session.chatTail", { id: "voice", order: 0, render: ({ ref }) => <VoiceChatTail sessionRef={ref} /> }),
  ],
  settingsSections: [
    { id: "voice", category: "conversation", order: 10, title: "voice_mode", scope: "app", titledGroups: true, render: () => <ConversationSettings /> },
    { id: "voice.diagnostics", category: "help", order: 400, title: "settings_diagnostics", icon: "mic", scope: "app", render: () => <ConversationSettings diagnostics /> },
  ],
  // «Probar la voz», between the requirements and remote access; it stays optional until successful.
  onboardingSteps: [
    {
      id: "voice-test",
      skippable: true,
      order: VOICE_TEST_WELCOME_ORDER,
      render: ({ setReady }) => <VoiceTestWelcomeStep setReady={setReady} />,
    },
  ],
  // The agent of the session voice follows turns voice mode off.
  deviceCapabilities: ["voice_end"],
  deviceMethods: [voiceEnd],
  start: (app) => startVoiceMode(app),
};
