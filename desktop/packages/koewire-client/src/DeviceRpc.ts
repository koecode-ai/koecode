import { KoeValue, KoeWireError, type RpcErrorCode, type RpcMethod } from "@koecode/koewire";
import type { ConnectionLogger } from "./ConnectionLogger";
import type { RpcFields } from "./ProtocolSession";
import type { DeviceAnswer, DeviceRpcResponder } from "./SessionContext";
import type { EngineId } from "./transport";

/** How long a device call may take before the engine gets `internal` (Android's `DeviceRpcResponder.TIMEOUT_MS`). */
export const DEVICE_RPC_TIMEOUT_MS = 10_000;

/** The answer's text when {@link DEVICE_RPC_TIMEOUT_MS} passes. */
export const DEVICE_RPC_TIMEOUT_MESSAGE = "device did not answer in time";

function messageOf(e: unknown): string {
  return e instanceof Error && e.message !== "" ? e.message : String(e);
}

/**
 * Asks `responder` within {@link DEVICE_RPC_TIMEOUT_MS}, turning a timeout or a failure into `internal`
 * (logged): what a session does with a device call before writing its answer (Android's `answerSafely`).
 * It never rejects. Past the time limit the responder's `signal` is aborted and whatever it answers later
 * is dropped.
 */
export function answerSafely(
  responder: DeviceRpcResponder,
  engineId: string,
  method: string,
  params: RpcFields | undefined,
  logger: ConnectionLogger,
): Promise<DeviceAnswer> {
  const abort = new AbortController();
  return new Promise((resolve) => {
    let answered = false;
    const finish = (answer: DeviceAnswer): void => {
      if (answered) return;
      answered = true;
      clearTimeout(timer);
      resolve(answer);
    };
    const timer = setTimeout(() => {
      logger("p4_device_rpc_timeout", { method });
      finish({ kind: "error", code: "internal", message: DEVICE_RPC_TIMEOUT_MESSAGE });
      abort.abort(new Error(DEVICE_RPC_TIMEOUT_MESSAGE));
    }, DEVICE_RPC_TIMEOUT_MS);
    Promise.resolve()
      .then(() => responder(engineId, method, params, abort.signal))
      .then(finish, (e: unknown) => {
        if (answered) return;
        logger("p4_device_rpc_failed", { method, error: String(e) });
        finish({ kind: "error", code: "internal", message: messageOf(e) });
      });
  });
}

/** One call of the engine to this client, as a handler gets it. */
export interface DeviceCall<P = RpcFields | undefined> {
  /** The engine that calls: `own`, or its `engine_id`. */
  readonly engineId: EngineId;
  /** The method's wire name (`clipboard.copy`). */
  readonly method: string;
  /** The params as they came, or typed by {@link deviceMethod}. */
  readonly params: P;
  /** Aborted when the call's time ran out: the engine was already answered `internal`. */
  readonly signal: AbortSignal;
}

/**
 * Who serves one device method (`Feature.deviceMethods`): a KoeWire method with `x-callee: client`. A handler
 * that rejects answers `internal` with the error's message; one that takes more than
 * {@link DEVICE_RPC_TIMEOUT_MS} answers `internal` too.
 */
export interface DeviceMethodHandler {
  readonly method: string;
  handle(call: DeviceCall): Promise<DeviceAnswer>;
}

/** A device call's error answer, thrown by a typed handler ({@link deviceMethod}): `message` is protocol text (English, never shown). */
export class DeviceRpcError extends Error {
  readonly code: RpcErrorCode;

  constructor(code: RpcErrorCode, message: string) {
    super(message);
    this.name = "DeviceRpcError";
    this.code = code;
  }
}

const NO_FIELDS: RpcFields = new Map();

/**
 * A {@link DeviceMethodHandler} over the method's descriptor of koewire, so its params and its result
 * are typed: `deviceMethod(RpcMethods.ClipboardCopy, async ({ params }) => ({ copied: true }))`.
 * Params that cannot be read answer `invalid_params` without calling `handle`; a {@link DeviceRpcError}
 * thrown answers its code; anything else thrown answers `internal`.
 */
export function deviceMethod<P, R>(method: RpcMethod<P, R>, handle: (call: DeviceCall<P>) => Promise<R> | R): DeviceMethodHandler {
  if (method.callee !== "client") throw new Error(`not a device method (x-callee: ${method.callee}): ${method.name}`);
  return {
    method: method.name,
    async handle(call) {
      let params: P;
      try {
        params = method.params.fromValue(KoeValue.obj(call.params ?? NO_FIELDS));
      } catch (e) {
        if (e instanceof KoeWireError) return { kind: "error", code: "invalid_params", message: e.message };
        throw e;
      }
      try {
        const result = await handle({ engineId: call.engineId, method: call.method, params, signal: call.signal });
        return { kind: "result", value: KoeValue.asMap(method.result.toValue(result)) ?? NO_FIELDS };
      } catch (e) {
        if (e instanceof DeviceRpcError) return { kind: "error", code: e.code, message: e.message };
        throw e;
      }
    },
  };
}

/**
 * The dispatcher of the engine's calls to this client: the features' handlers by method, and
 * {@link answer} as the {@link DeviceRpcResponder} of every engine's connection. A method nobody
 * registered is `unknown_method`; the time limit and the failures are the session's (`answerSafely`),
 * which also keeps the calls off its read path and serves none on a pairing connection.
 */
export class DeviceRpcDispatcher {
  private readonly handlers = new Map<string, DeviceMethodHandler>();

  constructor(handlers: Iterable<DeviceMethodHandler> = []) {
    for (const handler of handlers) this.register(handler);
  }

  /** A method registered twice is an error that names it. */
  register(handler: DeviceMethodHandler): void {
    if (this.handlers.has(handler.method)) throw new Error(`device method registered twice: ${handler.method}`);
    this.handlers.set(handler.method, handler);
  }

  /** The methods served, in registration order. */
  get methods(): string[] {
    return [...this.handlers.keys()];
  }

  /** Whether any method is served: what puts `device_rpc` in the `hello`. */
  get isEmpty(): boolean {
    return this.handlers.size === 0;
  }

  readonly answer: DeviceRpcResponder = (engineId, method, params, signal) => {
    const handler = this.handlers.get(method);
    if (handler === undefined) return Promise.resolve({ kind: "unknown" });
    return handler.handle({ engineId, method, params, signal });
  };
}
