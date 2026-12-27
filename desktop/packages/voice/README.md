# @koe/voice

The TypeScript layer coordinates dictation, spoken replies and playback.
The [Rust plugin](../../crates/koe-voice/) handles audio and inference.

## From microphone to session

The adapter feeds events to the state machines in `src/fsm/` and
`src/route/`. These return effects for the adapter to perform. Keep
device changes and timers on the same event loop as voice commands.
`VoiceAudioSettings` supplies preferences and `VoiceAudioListener` receives
state changes. The session implements `AgentEffects` to send text and
answer prompts. `SpokenAnswers` matches spoken choices and `MarkdownText`
prepares agent messages for speech.

## Tauri connection

Keep `src/adapter/VoiceEngineProtocol.ts` in sync with
`crates/koe-voice/src/engine/protocol.rs`. Subscribe before sending the
first command. Route events include device changes and system suspend.

```ts
import { invoke, Channel } from "@tauri-apps/api/core";
import type { EngineCommand, EngineEvent, VoiceEngineConnection } from "@koe/voice";

const engine: VoiceEngineConnection = {
  send: (command: EngineCommand) => void invoke("plugin:koe-voice|command", { command }),
  subscribe: (onEvent: (event: EngineEvent) => void) => {
    const channel = new Channel<EngineEvent>();
    channel.onmessage = onEvent;
    void invoke("plugin:koe-voice|subscribe", { onEvent: channel });
  },
};
```

## Voice mode

`voiceFeature` (one line in `app/src/features.ts`) starts it with the app (`startVoiceMode`) and stops it when the app
closes. Everything runs on the voice loop of the adapter.

| Folder | What | Android |
|---|---|---|
| `src/mode/` | `VoiceCoordinator` (one `VoiceController` per `SessionRef`, the session on screen or the last one), `VoiceSessionReader` (KoeWire state → machine events), `SessionAgentEffects`/`VoiceAgent` (`AgentEffects` over the dispatcher), `VoicePhrases` (spoken phrases in the voice's language), `VoiceHandoff` (`voice.handoff` over every engine), `VoiceExchange` (`session.voice_exchange` with each engine's Koe), `VoiceModels` (the plugin's model catalog), `VoiceViewModel`, `VoiceStateLabels`, `VoiceFailureTexts`, `TauriVoiceEngine` (the plugin's engine, catalog and `log`) | `voice/*`, `feature/voice/*` |
| `src/bar/` | `VoiceBar`: voice's parts of the sessions' chat bar, by slot: the wave (`session.barButton`), voice's row (`session.barVoice`, held through `barVoice`), the notes and the floating provisional message (`session.barNotes`) and the provisional message at the end of the chat (`session.chatTail`, over `spoken`, the one rule of both: none with Show live transcript, `VoiceBehavior.showLiveTranscript`, off); and `VoiceStatusIndicator` (Voice mode in the Agent tab's status bar) | `VoiceBar.kt` |
| `src/settings/` | Settings › Conversation (an app section, no engine picker): `VoicePreferences`/`VoiceSettingsStore` (this computer's settings in the feature's store), `VoiceSettingsReader` (read at each use), `VoiceCatalog`, `VoiceSpeech` (Test), `VoiceSettingsViewModel` | `settings/*`, `VoiceSettingsViewModel.kt` |
| `src/trial/` | The voice test: `VoiceTestViewModel` over a `VoiceTrial`, `EngineVoiceTrial` (the app's voice engine), `VoiceTestView` (a dialog from Check recognition in Settings › Conversation, and the welcome's Test voice step, order 200, between the requirements and remote access, never holding Next) | `VoiceTestViewModel.kt`, `VoiceTestScreen.kt` |
| `src/texts.ts` | What the voice says and the words it understands: `SpokenTable` over the table the build generates from the common catalog's area `spoken` (`spokenTexts()` of `@koe/texts/vite`, module `virtual:koe-spoken`), `spokenText(language, key, …)` and `SpokenText`, the phrases of the iPhone's `VoiceLocalization` by their literal keys, in any language of the voice; every other text of the voice is in the catalog too, `../assets/texts/source` | `spoken/SpokenTable.kt`, `spoken/SpokenText.kt` |

Who uses the one voice engine of the app, and how their events are kept apart (`sharedEngine` in `src/feature.tsx`):

- voice mode's adapter: its own loads, capture runs and messages, numbered from 1;
- the settings' Test: messages above 1e9 (`EngineVoiceSpeech`);
- the voice test: loads, capture runs, messages and whole transcriptions numbered from 2e9 (`EngineVoiceTrial`),
  with voice mode stopped first and not turned on again when the test closes (Parakeet is unloaded then);
- the models' catalog hears the `model` events.

A capture the user starts and the microphone refuses is said in the bar with the engine's reason
(`CAPTURE_FAILURE_KEYS`): with no input device (Linux) voice stops; with one another app holds, voice waits for it as
on the iPhone. On macOS the system asks for the microphone with the app's usage description
(`src-tauri/Info.plist` and `src-tauri/macos/{en,es}.lproj/InfoPlist.strings`); when it is denied (or revoked while
capturing), the bar's note and the voice test offer Open Settings, which opens the microphone's privacy settings
through the plugin's `open_microphone_privacy` (`tauriMicrophonePrivacy`; nothing is offered on Linux).

The bar also says when the headphones go and Stop when headphones disconnect stops voice
(`VoiceAudioListener.onHeadphonesLost`), and, while voice's row holds the bar of a session whose engine is down, that
the engine is not connected (`VoiceUiState.engineDown`): voice goes on listening and what is dictated waits in the send
queue. Before its row holds the bar (voice starting), the chat bar says it itself (the field's glyph, or Offline
away from the chat), so it is said once.

The real tests (`real/`, project `voice-real`): the conversation against a real engine with a WAV as the capture
(skipped without Parakeet), the handoff with two real engines and the voice exchange with a real Koe (both with the fake
voice engine, never skipped).

## Linux packaging

- **Third-party components**: voice mode adds none. Its runtime dependencies are the app's own packages, the engine's
  KoeWire client and `@tauri-apps/api` (the app's); `react` is a peer. What the voice ships or downloads (sherpa-onnx and
  what it carries, espeak-ng, `cpal`, the models and voices) is in `crates/koe-voice/third-party.json`
  (`koe-third-party/1`). `test/thirdPartyTest.test.ts` fails if a new runtime dependency appears without a decision.
- **Native dependencies**: none of its own; the crate's are in its [README](../../crates/koe-voice/README.md#linux-packaging).
