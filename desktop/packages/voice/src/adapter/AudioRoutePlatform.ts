import type { AudioInputSelection } from "../route/AudioRouteEffect";
import type { EngineEvent, VoiceEngineConnection } from "./VoiceEngineProtocol";

/**
 * What {@link VoiceAudioAdapter} needs from the platform's audio routes to run the effects of the
 * `AudioRouteController` and build its timers' events, synchronously (Kotlin's `AudioRoutePlatform`, without
 * `beginCapture`: the capture's source is the engine's). The other direction, the system's route events, goes through
 * `VoiceAudioAdapter.postRouteEvent`.
 *
 * Android's `adapter/AudioRoutePlatform.kt`.
 */
export interface AudioRoutePlatform {
  /** `DeactivateSession`: give the route back. */
  deactivateSession(): void;
  /** `SetPreferredInput`: which input the next capture prefers ("the last one wins"). */
  setPreferredInput(selection: AudioInputSelection): void;
  /** The ids of the Bluetooth inputs available now. */
  bluetoothInputIds(): ReadonlySet<string>;
  /** Whether the capture in use goes through a Bluetooth input. */
  routeHasBluetooth(): boolean;
  /** Whether the app still holds the microphone's permission (macOS can revoke it while capturing). */
  hasMicPermission(): boolean;
  /** The engine told the routes' facts again (`routes` event). */
  onSnapshot?(snapshot: Extract<EngineEvent, { event: "routes" }>): void;
}

/**
 * The routes of the app: the commands go to the engine, and the facts are the last ones it told (it tells them when a
 * capture starts, after a long silence, and when asked with `routes`).
 */
export class EngineRoutePlatform implements AudioRoutePlatform {
  private readonly engine: VoiceEngineConnection;
  private bluetoothIds: ReadonlySet<string> = new Set();
  private onBluetooth = false;
  private micPermission = true;

  constructor(engine: VoiceEngineConnection) {
    this.engine = engine;
  }

  deactivateSession(): void {
    this.engine.send({ cmd: "deactivateSession" });
  }

  setPreferredInput(selection: AudioInputSelection): void {
    this.engine.send({ cmd: "setPreferredInput", selection });
  }

  bluetoothInputIds(): ReadonlySet<string> {
    return this.bluetoothIds;
  }

  routeHasBluetooth(): boolean {
    return this.onBluetooth;
  }

  hasMicPermission(): boolean {
    return this.micPermission;
  }

  onSnapshot(snapshot: Extract<EngineEvent, { event: "routes" }>): void {
    this.bluetoothIds = new Set(snapshot.bluetoothInputIds);
    this.onBluetooth = snapshot.routeHasBluetooth;
    this.micPermission = snapshot.micPermission;
  }
}
