import { encodeFrame, frameOf, KoeValue, type RpcMethod, RpcMethods, type SessionSendParams } from "@koecode/koewire";

/** What a call takes in its frame. Reserve the longest request counter. Use the same binary codec as KoeWireSession. */
export function requestBytes<P>(method: RpcMethod<P, unknown>, params: P): number {
  return encodeFrame(frameOf({ type: "rpc", id: "a9007199254740991", method: method.name,
    params: KoeValue.asMap(method.params.toValue(params))! })).byteLength;
}

export function promptBytes(params: SessionSendParams): number {
  return requestBytes(RpcMethods.SessionSend, params);
}
