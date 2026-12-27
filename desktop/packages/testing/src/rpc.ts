import { KoeValue, KoeWireError, type RpcErrorCode, type RpcMethod, type Text } from "@koecode/koewire";

/** The params or the result of a call, as they travel: a free map. */
export type RpcFields = ReadonlyMap<string, KoeValue>;

const noFields: RpcFields = new Map();

/**
 * The error a fake answers a call with: its `code`, the English `message` for logs and, as the real
 * engine does, the reason a person reads as `detail` when it has one. A handler returns it or throws it.
 */
export class FakeRpcError extends Error {
  readonly code: RpcErrorCode;
  readonly detail: Text | undefined;
  readonly retryAfterMs: number | undefined;

  constructor(code: RpcErrorCode, message: string = code, o: { detail?: Text; retryAfterMs?: number } = {}) {
    super(message);
    this.name = "FakeRpcError";
    this.code = code;
    this.detail = o.detail;
    this.retryAfterMs = o.retryAfterMs;
  }
}

/** The typed params of `method` in `fields`; `invalid_params` when they do not fit. */
export function readParams<P>(method: RpcMethod<P, unknown>, fields: RpcFields | undefined): P {
  try {
    return method.params.fromValue(KoeValue.obj(fields ?? noFields));
  } catch (e) {
    if (e instanceof KoeWireError) throw new FakeRpcError("invalid_params", e.message);
    throw e;
  }
}

/** The typed result of `method` as it travels. */
export function resultFields<R>(method: RpcMethod<unknown, R>, result: R): RpcFields {
  return KoeValue.asMap(method.result.toValue(result)) ?? noFields;
}

/** The typed params of `method` as they travel. */
export function paramsFields<P>(method: RpcMethod<P, unknown>, params: P): RpcFields {
  return KoeValue.asMap(method.params.toValue(params)) ?? noFields;
}
