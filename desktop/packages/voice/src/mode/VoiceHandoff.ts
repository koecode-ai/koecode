import type { EngineId } from "@koe/koewire-client";
import type { ClientStore } from "@koe/state";
import type { VoiceHandoff as HandoffFrame } from "@koecode/koewire";
import type { VoiceLoop } from "../adapter/VoiceLoop";
import type { TimerScheduler } from "../time/TimerScheduler";
import { VoiceModeLog } from "./VoiceModeLog";

/** A `voice.handoff` as voice mode builds it (the `type` is the link's). */
export type HandoffMessage = Omit<HandoffFrame, "type">;

/**
 * The engines the voice handoff talks to: every connected one (an engine relays `voice.handoff` to its other
 * clients). {@link HandoffLink.of} in the app; a fake in the tests. Android's `HandoffLink`.
 */
export interface HandoffLink {
  /**
   * Sends `frame` in the background: to every connected engine, or only to engine `to` (the one a `request` came
   * from). False when none of them is connected.
   */
  send(frame: HandoffMessage, to?: EngineId): boolean;
  /** Hears every `voice.handoff` an engine sends, with the engine it came from, from now on; the function returned stops it. */
  subscribe(onFrame: (frame: HandoffMessage, from?: EngineId) => void): () => void;
}

/** The engines {@link HandoffLink.of} talks to: the app's stores, and the events of every engine. */
export type HandoffEngines = Pick<ClientStore, "stores" | "onEvent">;

export const HandoffLink = {
  /** No engine: nothing is sent, nothing arrives (voice proceeds at once). */
  NONE: Object.freeze<HandoffLink>({ send: () => false, subscribe: () => () => {} }),

  /**
   * The one place the handoff touches the connections: `send` on the open protocol session of each engine of
   * `engines` (a failure is only logged), and the `voice.handoff` stream frames of every engine, also of the ones
   * paired later.
   */
  of(engines: HandoffEngines, log: VoiceModeLog = VoiceModeLog.NONE): HandoffLink {
    return {
      send(frame, to) {
        const open = engines
          .stores()
          .filter((store) => to === undefined || store.engineId === to)
          .flatMap((store) => {
            const session = store.link.session.value;
            return session === null ? [] : [{ engineId: store.engineId, session }];
          });
        for (const { engineId, session } of open) {
          session.send({ message: { ...frame, type: "voice.handoff" } }).catch((error: unknown) => {
            log.log("voice_handoff_not_sent", { engine_id: engineId, error: error instanceof Error ? error.message : String(error) });
          });
        }
        return open.length > 0;
      },
      subscribe(onFrame) {
        return engines.onEvent("*", (engineId, event) => {
          if (event.kind !== "stream" || event.frame.message.type !== "voice.handoff") return;
          const { type: _type, ...frame } = event.frame.message as HandoffFrame;
          onFrame(frame, engineId);
        });
      },
    };
  },
};

/** The frames of the handoff. */
export const HandoffFrames = {
  REQUEST: Object.freeze<HandoffMessage>({ handoff: "request" }),
  RESPONSE: Object.freeze<HandoffMessage>({ handoff: "response" }),
  ACTIVE: Object.freeze<HandoffMessage>({ active: true }),
};

/** How long a claim waits for a `response`, as on the iPhone. */
export const HANDOFF_WAIT_MS = 1_500;
/** The claim's key on the shared TimerScheduler. */
export const HANDOFF_TIMER_KEY = "voiceMode.handoff";

export interface VoiceHandoffOptions {
  readonly link: HandoffLink;
  readonly timers: TimerScheduler;
  /** The voice loop: what arrives is posted to it, and the timers fire on it. */
  readonly loop: VoiceLoop;
  readonly log?: VoiceModeLog;
  /** Turns voice off here: another device takes it. */
  readonly stopVoice: () => void;
  /**
   * Settings › Conversation › «Pasar la voz entre dispositivos», read at each use (on unless said). Off, voice starts
   * here without asking, says nothing when it goes on, and another device's voice does not stop it (a `request` is
   * still answered, so that device does not wait).
   */
  readonly enabled?: () => boolean;
  /** A claim started or stopped waiting ({@link VoiceHandoff.isWaiting}). */
  readonly onWaitingChanged?: () => void;
}

/**
 * Only one device holds voice (the iPhone's handoff, `VoiceServicesAdapter.activateVoiceWithHandoff`; `voice.handoff`
 * in KoeWire):
 *
 * - **Turning voice on** ({@link claim}) asks the other devices for it: `request` to every connected engine, and voice
 *   starts when one answers `response` or after {@link HANDOFF_WAIT_MS}, whatever comes first. With no engine
 *   connected it starts at once. A second {@link claim} while waiting is ignored.
 * - **Another device's `request`** stops voice here (`stopVoice`, or the claim waiting is dropped) and is answered
 *   `response` through the engine it came from, also when voice was off: the other device then goes on without
 *   waiting.
 * - **Another device's `active: true`** (the safety net, sent when it turned voice on) stops voice here.
 * - **Voice turned on here** ({@link announceActive}) sends that safety net to the others.
 *
 * Runs on the voice loop: {@link start} posts what arrives to it, and the timers fire there.
 *
 * Android's `voice/VoiceHandoff.kt`.
 */
export class VoiceHandoff {
  private readonly options: VoiceHandoffOptions;
  private readonly log: VoiceModeLog;
  /** What runs once the other devices let go; null when no claim waits. */
  private waiting: (() => void) | null = null;

  constructor(options: VoiceHandoffOptions) {
    this.options = options;
    this.log = options.log ?? VoiceModeLog.NONE;
  }

  /** A claim waits for the other devices. */
  get isWaiting(): boolean {
    return this.waiting !== null;
  }

  /** Settings' «Traspaso de voz entre dispositivos». */
  private get enabled(): boolean {
    return this.options.enabled?.() ?? true;
  }

  /** Hears the engines' handoff frames from now on; the function returned stops it. */
  start(): () => void {
    return this.options.link.subscribe((frame, from) => this.options.loop.post(() => this.onReceived(frame, from)));
  }

  /** Asks the other devices for voice and runs `proceed` when they let go, or after {@link HANDOFF_WAIT_MS}. */
  claim(proceed: () => void): void {
    if (this.waiting !== null) return;
    if (!this.enabled) {
      this.log.log("voice_handoff_off");
      proceed();
      return;
    }
    if (!this.options.link.send(HandoffFrames.REQUEST)) {
      this.log.log("voice_handoff_skipped");
      proceed();
      return;
    }
    this.log.log("voice_handoff_requested");
    this.waiting = proceed;
    this.options.onWaitingChanged?.();
    this.options.timers.schedule(HANDOFF_TIMER_KEY, HANDOFF_WAIT_MS, () => {
      this.log.log("voice_handoff_timeout");
      this.release()?.();
    });
  }

  /** The user turned voice off while a claim waited: it is dropped. False when none waited. */
  cancel(): boolean {
    return this.release() !== null;
  }

  /** Voice went on here: the other devices turn theirs off (the safety net of the handoff). */
  announceActive(): void {
    if (this.enabled) this.options.link.send(HandoffFrames.ACTIVE);
  }

  /** A `voice.handoff` from another device, through engine `from` (a `request` is answered through it; every engine when unknown). */
  onReceived(frame: HandoffMessage, from?: EngineId): void {
    this.log.log("voice_handoff_received", { handoff: frame.handoff ?? null, active: frame.active ?? null });
    switch (frame.handoff) {
      case "request":
        if (this.enabled) this.stopHere();
        this.options.link.send(HandoffFrames.RESPONSE, from);
        return;
      case "response":
        this.release()?.();
        return;
      case undefined:
        // Only `true` is acted upon; with a `handoff` the safety net is not read, as on the iPhone.
        if (frame.active === true && this.enabled) this.stopHere();
        return;
      default:
        // A value this version does not know.
        return;
    }
  }

  /** Another device takes voice: a claim waiting is dropped (the iPhone's `stopVoiceMode`), or voice stops. */
  private stopHere(): void {
    if (!this.cancel()) this.options.stopVoice();
  }

  /** Ends the claim waiting and returns what it was to run. */
  private release(): (() => void) | null {
    const proceed = this.waiting;
    if (proceed === null) return null;
    this.waiting = null;
    this.options.timers.cancel(HANDOFF_TIMER_KEY);
    this.options.onWaitingChanged?.();
    return proceed;
  }
}
