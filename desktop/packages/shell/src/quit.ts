import { OWN_ENGINE_ID } from "@koe/koewire-client";
import type { ActionResult, ClientDispatcher, ClientStore } from "@koe/state";
import type { TextKey } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";

/**
 * How the app can be quit. The text of each one is its key in the texts of `@koe/shell`.
 * - `quit`: the app closes and the engine of this computer goes on with its sessions.
 * - `quit_and_stop_sessions`: the app asks its engine to stop (`engine.shutdown`) and closes when it has.
 */
export type QuitChoice = "quit" | "quit_and_stop_sessions";

/** The text of each choice of the question of quitting. */
export const QUIT_CHOICE_TEXTS: Readonly<Record<QuitChoice, TextKey>> = {
  quit: "quit_confirm_quit",
  quit_and_stop_sessions: "quit_and_stop_sessions",
};

/**
 * The ways of quitting to offer now. «Salir y detener las sesiones» only when the engine of this computer is
 * connected and `canCall('own', 'engine.shutdown')`: never on macOS, where the app's connection to its
 * socket has the role `cli`, nor with the own engine missing. Nothing else decides it.
 */
export function quitChoices(client: ClientStore): QuitChoice[] {
  const own = client.store(OWN_ENGINE_ID);
  const mayStop = own !== undefined && own.status.value === "connected" && client.canCall(OWN_ENGINE_ID, RpcMethods.EngineShutdown);
  return mayStop ? ["quit", "quit_and_stop_sessions"] : ["quit"];
}

/** How long the engine may take to close after it accepted `engine.shutdown` (its own limit is 9 s). */
export const ENGINE_STOP_TIMEOUT_MS = 15_000;

export interface QuitOptions {
  readonly client: ClientStore;
  readonly dispatcher: ClientDispatcher;
  /** Closes the app. Nothing of the app runs after it. */
  readonly exit: () => void | Promise<void>;
  /** {@link ENGINE_STOP_TIMEOUT_MS} unless said. */
  readonly stopTimeoutMs?: number;
}

/** How a quit ended. */
export type QuitResult =
  /** The app is closing. `engineStopped`: its engine was asked to stop and closed (false: it went on). */
  | { readonly kind: "quit"; readonly engineStopped: boolean }
  /** `quit_and_stop_sessions` could not be done and the app stays open: `result` is how `engine.shutdown` ended. */
  | { readonly kind: "not_stopped"; readonly result: Exclude<ActionResult<unknown>, { kind: "done" }> | { kind: "still_connected" } };

/** Quits as `choice` says. */
export function quitWith(choice: QuitChoice, options: QuitOptions): Promise<QuitResult> {
  return choice === "quit" ? quit(options) : quitAndStopSessions(options);
}

/** «Salir»: closes the app. Its engine is not touched, so the sessions go on and the next opening adopts it. */
export async function quit(options: Pick<QuitOptions, "exit">): Promise<QuitResult> {
  await options.exit();
  return { kind: "quit", engineStopped: false };
}

/**
 * «Salir y detener las sesiones»: calls `engine.shutdown` on the engine of this computer, waits until its
 * connection closes (the engine went) and then closes the app. When it is not offered ({@link quitChoices})
 * or the engine refuses, nothing is closed and the answer says why: the user can still «Salir».
 */
export async function quitAndStopSessions(options: QuitOptions): Promise<QuitResult> {
  const { client, dispatcher } = options;
  const own = client.store(OWN_ENGINE_ID);
  if (own === undefined || !quitChoices(client).includes("quit_and_stop_sessions")) {
    return { kind: "not_stopped", result: { kind: "unavailable" } };
  }

  // Listening before the call: the engine may close before it answers.
  let stop = (): void => {};
  let timer: ReturnType<typeof setTimeout> | undefined;
  const closed = new Promise<boolean>((resolve) => {
    stop = own.status.subscribe((status) => {
      if (status !== "connected") resolve(true);
    });
    if (own.status.value !== "connected") resolve(true);
  });
  try {
    const request = dispatcher.request(OWN_ENGINE_ID, RpcMethods.EngineShutdown, {});
    // The engine may go without answering: its closing is the answer then.
    const result = await Promise.race([request, closed.then(() => "closed" as const)]);
    if (result !== "closed") {
      // A connection lost on the way is the engine going before its answer arrived.
      const accepted = result.kind === "done" || (result.kind === "failed" && result.error.kind === "disconnected" && result.error.inFlight);
      if (!accepted) return { kind: "not_stopped", result };
    }

    const timedOut = new Promise<boolean>((resolve) => {
      timer = setTimeout(() => resolve(false), options.stopTimeoutMs ?? ENGINE_STOP_TIMEOUT_MS);
    });
    // Only the user can decide to exit with the engine still connected.
    const engineStopped = await Promise.race([closed, timedOut]);
    if (!engineStopped) return { kind: "not_stopped", result: { kind: "still_connected" } };
    await options.exit();
    return { kind: "quit", engineStopped };
  } finally {
    stop();
    if (timer !== undefined) clearTimeout(timer);
  }
}
