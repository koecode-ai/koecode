import { type DesktopOs, hostOs } from "@koe/state";
import { Channel, invoke, isTauri } from "@tauri-apps/api/core";
import type { EngineCommand, EngineEvent, VoiceEngineConnection } from "../adapter/VoiceEngineProtocol";
import { VoiceModeLog } from "./VoiceModeLog";
import type { ModelCatalogIpc, ModelEntry, VoiceEntry } from "./VoiceModels";

/** The plugin of the Rust half of the voice: its commands are `plugin:koe-voice|…`. */
export const VOICE_PLUGIN = "koe-voice";

/** How the app reaches the plugin: Tauri's `invoke` and `Channel`, a fake in the tests. */
export interface VoicePluginIpc {
  invoke(command: string, args: Record<string, unknown>): Promise<unknown>;
  channel(onMessage: (event: EngineEvent) => void): unknown;
}

const TAURI_IPC: VoicePluginIpc = {
  invoke: (command, args) => invoke(`plugin:${VOICE_PLUGIN}|${command}`, args),
  channel: (onMessage) => {
    const channel = new Channel<EngineEvent>();
    channel.onmessage = onMessage;
    return channel;
  },
};

/**
 * The voice engine of the app over the `koe-voice` plugin (`subscribe` and `command`). The engine starts in the plugin
 * on first use, so nothing reaches it until voice is turned on: the subscription goes with the first command. The
 * commands are invoked one after another, each when the one before it was taken, so they run in the order sent.
 * Outside Tauri (the tests of other packages, a browser) nothing is sent and nothing arrives.
 *
 * @param onError a command the plugin refused, for the log (never shown as is).
 */
export function tauriVoiceEngine(
  onError: (command: string, error: unknown) => void,
  ipc: VoicePluginIpc | null = isTauri() ? TAURI_IPC : null,
): VoiceEngineConnection {
  let onEvent: ((event: EngineEvent) => void) | null = null;
  let subscribed = false;
  let tail: Promise<void> = Promise.resolve();
  const call = (command: string, args: Record<string, unknown>) => {
    if (ipc === null) return;
    tail = tail.then(
      () => ipc.invoke(command, args).then(
        () => undefined,
        (error: unknown) => onError(command, error),
      ),
    );
  };
  return {
    send(command: EngineCommand): void {
      // An engine never started has nothing to stop: shutting it down would start it.
      if (!subscribed && command.cmd === "shutdown") return;
      if (!subscribed && onEvent !== null && ipc !== null) {
        subscribed = true;
        const deliver = onEvent;
        call("subscribe", { onEvent: ipc.channel((event) => deliver(event)) });
      }
      call("command", { command });
    },
    subscribe(listener: (event: EngineEvent) => void): void {
      onEvent = listener;
    },
  };
}

/**
 * The models' catalog of the `koe-voice` plugin (`models`, `voices`, `model_download`, `model_cancel`,
 * `model_delete`): it needs no voice engine, so it starts nothing. Null outside Tauri.
 */
export function tauriModelCatalog(ipc: VoicePluginIpc | null = isTauri() ? TAURI_IPC : null): ModelCatalogIpc | null {
  if (ipc === null) return null;
  return {
    models: async () => (await ipc.invoke("models", {})) as readonly ModelEntry[],
    voices: async (language) => (await ipc.invoke("voices", { language })) as readonly VoiceEntry[],
    download: async (id) => {
      await ipc.invoke("model_download", { id });
    },
    cancel: async (id) => {
      await ipc.invoke("model_cancel", { id });
    },
    remove: async (id) => {
      await ipc.invoke("model_delete", { id });
    },
  };
}

/**
 * Voice mode's lines of the voice log, written by the `koe-voice` plugin (`log`) to the same `voice.jsonl` as the
 * services' lines. A line that cannot be written goes to the console. Nothing outside Tauri.
 */
export function tauriVoiceLog(ipc: VoicePluginIpc | null = isTauri() ? TAURI_IPC : null): VoiceModeLog {
  if (ipc === null) return VoiceModeLog.NONE;
  return {
    log(event, facts) {
      ipc.invoke("log", { event, facts: facts ?? {} }).catch((error: unknown) => console.error(`[koe-voice] log ${event}`, error));
    },
  };
}

/**
 * Opens the system's privacy settings of the microphone (the plugin's `open_microphone_privacy`), for a microphone the
 * system denies the app. Available on Windows and macOS in Tauri. Whatever fails goes to
 * `onError`, for the log.
 */
export function tauriMicrophonePrivacy(
  onError: (error: unknown) => void,
  os: DesktopOs = hostOs(),
  ipc: VoicePluginIpc | null = isTauri() ? TAURI_IPC : null,
): (() => void) | null {
  if (ipc === null || (os !== "macos" && os !== "windows")) return null;
  return () => {
    ipc.invoke("open_microphone_privacy", {}).catch(onError);
  };
}
