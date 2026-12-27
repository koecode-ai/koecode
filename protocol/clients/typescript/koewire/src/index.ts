// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

/*
 * @koecode/koewire: the TypeScript client of protocol KoeWire of the KoeCode
 * engine. The types and codecs of src/generated come from schema/koewire (koegen);
 * the rest is the hand-written runtime. Everything exported here is the
 * package's public surface.
 */

export { base64Decode, base64Encode } from "./base64";
export {
  type AnyRpcMethod,
  type RpcMethod,
  type RpcOutcome,
  type RpcRead,
  rpcCall,
  rpcFailure,
  rpcOutcome,
  rpcParams,
  rpcSuccess,
} from "./call";
export {
  type BinForm,
  type Codec,
  type Conv,
  type EnumCodec,
  type Known,
  KoeContext,
  Unknown,
  type UnknownEnumValue,
} from "./convert";
export { KoeWireError, type KoeWireErrorKind } from "./errors";
export {
  type DecodeResult,
  type Direction,
  type Frame,
  type MessageInfo,
  type UnknownMessage,
  decodeFrame,
  decodeFrameValue,
  encodeFrame,
  encodeFrameJson,
  encodeFrameJsonBytes,
  frameOf,
  frameToValue,
  frameType,
  isMessagePack,
  messageToValue,
  messageType,
} from "./frame";
export { JSON_MAX_DEPTH, jsonRead, jsonWrite } from "./json";
export { MSGPACK_MAX_DEPTH, msgpackRead, msgpackWrite } from "./msgpack";
export { argInt, argString, argText, argTextList, textListValue } from "./text";
export {
  type KoeArr,
  type KoeBin,
  type KoeBool,
  type KoeDouble,
  type KoeInt,
  type KoeNil,
  type KoeObj,
  type KoeStr,
  KoeValue,
  bytesEqual,
} from "./value";

export * from "./generated/defs";
export * from "./generated/enums";
export * from "./generated/messages";
export * from "./generated/registry";
export * from "./generated/rpc";
export * from "./generated/texts";
