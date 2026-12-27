import { type ActionResult, type ClientDispatcher, type ClientState, isKoe, type SessionRef, sameRef } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";
import type { VoiceState } from "../fsm/VoiceState";
import type { ReadonlyState } from "../state/StateValue";
import type { TimerScheduler } from "../time/TimerScheduler";
import { VoiceModeLog } from "./VoiceModeLog";
import type { VoiceUiState } from "./VoiceUiState";

/** The client repeats an exchange every minute; the engine forgets it after two without one. */
export const VOICE_EXCHANGE_RENEWAL_MS = 60_000;
/** The renewal's key on the shared TimerScheduler. */
export const VOICE_EXCHANGE_TIMER_KEY = "voiceMode.exchange";

/**
 * The session the voice exchange is with: `session`, the one voice follows, when the voice machine is busy
 * ({@link VoiceState.isBusy}) and it is Koe (`role: orchestrator`) on an engine whose sessions are loaded and that the
 * app may call `session.voice_exchange` on (its role). Each engine has its own Koe: the
 * exchange goes to the engine of the session, never to another. Once a connection drops its engine forgets the
 * exchange; the next one has it again as soon as its sessions arrive.
 *
 * Android's `voiceExchangeSession` (VoiceExchange.kt) and Swift's `VoiceExchangeReporter.exchangeSession`.
 */
export function voiceExchangeSession(state: VoiceState, session: SessionRef | null, client: ClientState): SessionRef | null {
  if (session === null || !state.isBusy) return null;
  const engine = client.engine(session.engineId)?.state;
  if (engine === undefined || !engine.sessionsCurrent) return null;
  const koe = engine.sessions.get(session.sessionId);
  if (koe === undefined || !isKoe(koe)) return null;
  return engine.canCall(RpcMethods.SessionVoiceExchange) ? session : null;
}

/** Sends one report: `session.voice_exchange {session_id, active}` to `ref`'s engine. It never throws. */
export type VoiceExchangeSend = (ref: SessionRef, active: boolean) => Promise<void>;

export interface VoiceExchangeReporterOptions {
  readonly send: VoiceExchangeSend;
  /** The renewals' timer; the voice loop's in the app, the fake clock's in the tests. */
  readonly timers: TimerScheduler;
  readonly renewalMs?: number;
}

/**
 * `session.voice_exchange`: while the user talks with Koe by voice here,
 * its engine holds Koe's notices, so a wake neither opens a turn over the user's voice nor starts an answer over the
 * one being read.
 *
 * The exchange is with the session {@link update} names (null: with none). That one gets `active: true`, again every
 * {@link VOICE_EXCHANGE_RENEWAL_MS}, and `active: false` when it ends or the exchange moves to another session, before
 * the new one's `true`. Naming the same session again sends nothing. The reports go one at a time and in order: one
 * still on its way ends before the next goes (a request already sent cannot be taken back, as in Swift). One that
 * cannot go (no connection, an error) is only logged by its `send`; the renewal sends it again.
 *
 * Swift's `VoiceExchangeReporter` and Android's `reportVoiceExchange` (VoiceExchange.kt).
 */
export class VoiceExchangeReporter {
  private readonly options: VoiceExchangeReporterOptions;
  private readonly renewalMs: number;
  private reported: SessionRef | null = null;
  /** The reports in order: each starts when the one before it is answered. */
  private queue: Promise<void> = Promise.resolve();
  private stopFollowing: (() => void) | null = null;

  constructor(options: VoiceExchangeReporterOptions) {
    this.options = options;
    this.renewalMs = options.renewalMs ?? VOICE_EXCHANGE_RENEWAL_MS;
  }

  /** The session reported as in an exchange; null when none is. */
  get session(): SessionRef | null {
    return this.reported;
  }

  /** The exchange is now with `session` (null: with none): the one that ended gets `false`, the new one `true` and its renewals. */
  update(session: SessionRef | null): void {
    if (sameRef(session, this.reported)) return;
    this.options.timers.cancel(VOICE_EXCHANGE_TIMER_KEY);
    const ended = this.reported;
    this.reported = session;
    if (ended !== null) this.report(ended, false);
    if (session === null) return;
    this.report(session, true);
    this.renewLater(session);
  }

  /**
   * Follows voice mode (`ui`: the machine's state and the session voice follows) and the engines' sessions (`client`:
   * whether that one is Koe, loaded, and callable). The function returned stops following, as {@link close} does.
   */
  follow(ui: ReadonlyState<VoiceUiState>, client: ReadonlyState<ClientState>): () => void {
    this.stopFollowing?.();
    const check = () => this.update(voiceExchangeSession(ui.value.state, ui.value.session, client.value));
    const stops = [ui.subscribe(check), client.subscribe(check)];
    check();
    const stop = () => {
      for (const each of stops) each();
      if (this.stopFollowing === stop) this.stopFollowing = null;
    };
    this.stopFollowing = stop;
    return stop;
  }

  /**
   * Ends the exchange, if any (the app closes, voice mode stops): it stops following, the session gets `false`, and the
   * promise returned settles once every report sent is answered.
   */
  close(): Promise<void> {
    this.stopFollowing?.();
    this.update(null);
    return this.queue;
  }

  private renewLater(session: SessionRef): void {
    this.options.timers.schedule(VOICE_EXCHANGE_TIMER_KEY, this.renewalMs, () => {
      if (!sameRef(this.reported, session)) return;
      this.report(session, true);
      this.renewLater(session);
    });
  }

  private report(ref: SessionRef, active: boolean): void {
    const send = this.options.send;
    this.queue = this.queue.then(() => send(ref, active)).catch(() => {});
  }

  /**
   * The reports over the app's dispatcher: `session.voice_exchange` on the session's engine, unless the app may not call
   * it there. What does not go out (not connected, refused, no answer) is a line of the voice log, never shown.
   */
  static sender(dispatcher: Pick<ClientDispatcher, "request">, log: VoiceModeLog = VoiceModeLog.NONE): VoiceExchangeSend {
    return async (ref, active) => {
      const notSent = (reason: string, detail: string | null) =>
        log.log("voice_exchange_not_sent", { engine_id: ref.engineId, session_id: ref.sessionId, active, reason, detail });
      let result: ActionResult<unknown>;
      try {
        result = await dispatcher.request(ref, RpcMethods.SessionVoiceExchange, { sessionId: ref.sessionId, active });
      } catch (error) {
        notSent("error", error instanceof Error ? error.message : String(error));
        return;
      }
      if (result.kind === "failed") notSent(result.error.code ?? result.error.kind, result.error.message);
      else if (result.kind !== "done") notSent(result.kind, null);
    };
  }
}
