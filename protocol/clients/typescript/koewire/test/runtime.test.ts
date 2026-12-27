// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { describe, expect, test } from "vitest";
import { C } from "../src/convert";
import {
  AgentProvider,
  ChatItem,
  ChatItemKind,
  ChatTool,
  ChatToolState,
  CloseCode,
  EngineNoticeLevel,
  type Frame,
  KoeContext,
  KoeValue,
  KoeWireError,
  MIN_PROTOCOL_VERSION,
  MessageType,
  PROTOCOL_VERSION,
  RpcErrorCode,
  RpcMethods,
  type Session,
  SessionActivity,
  SessionKind,
  SessionStatus,
  TerminalSubscribeParams,
  type TerminalSubscribeResult,
  Unknown,
  base64Encode,
  decodeFrame,
  encodeFrame,
  encodeFrameJson,
  frameOf,
  frameToValue,
  frameType,
  isMessagePack,
  jsonRead,
  jsonWrite,
  messageInfo,
  msgpackRead,
  msgpackWrite,
  rpcCall,
  rpcFailure,
  rpcOutcome,
  rpcParams,
  rpcSuccess,
} from "../src/index";

/*
 * The runtime's reading and writing rules,
 * plus the cases a JavaScript number adds: integers at ±2^53, and a frame of
 * 1 MiB.
 */

const utf8 = new TextEncoder();

function strBytes(s: string): number[] {
  const u = [...utf8.encode(s)];
  if (u.length >= 32) throw new Error("fixstr only");
  return [0xa0 | u.length, ...u];
}

function binBytes(...b: number[]): number[] {
  return [0xc4, b.length, ...b];
}

/**
 * Builds a MessagePack map by hand, so a test controls the exact encoding of
 * each value (an integer as uint8, int32, uint64, a str where a bin goes…).
 */
class MP {
  private readonly pairs: [string, number[]][] = [];

  static frame(type: string): MP {
    return new MP().str("type", type);
  }

  put(key: string, ...raw: number[]): MP {
    this.pairs.push([key, raw]);
    return this;
  }

  str(key: string, s: string): MP {
    return this.put(key, ...strBytes(s));
  }

  get data(): Uint8Array {
    if (this.pairs.length >= 16) throw new Error("fixmap only");
    const out = [0x80 | this.pairs.length];
    for (const [k, v] of this.pairs) out.push(...strBytes(k), ...v);
    return new Uint8Array(out);
  }
}

const bytes = (...b: number[]) => new Uint8Array(b);

/** A frame that must decode (`ok`). */
function decoded(data: Uint8Array | string): Frame {
  const r = decodeFrame(data);
  if (!r.ok) throw new Error(`not decoded: ${r.error.message}`);
  return r.frame;
}

/** The error of bytes that are not a frame. */
function notDecoded(data: Uint8Array | string): KoeWireError {
  const r = decodeFrame(data);
  if (r.ok) throw new Error(`decoded: ${frameType(r.frame)}`);
  return r.error;
}

/** resync_complete {last_seq: <raw>, replayed: 3, gap: <gap>}. */
function resyncComplete(lastSeq: number[], gap: number[] = [0xc2]): Uint8Array {
  return MP.frame("resync_complete").put("last_seq", ...lastSeq).put("replayed", 0x03).put("gap", ...gap).data;
}

function fieldError(f: Frame): KoeWireError {
  if (f.decodeError === undefined) throw new Error(`want a field error, got ${String(f.message.type)}`);
  expect(f.decodeError.kind).toBe("field");
  expect(f.message.type).toBe(Unknown);
  return f.decodeError;
}

function expectFieldError(data: Uint8Array | string, path: string, reason: string): Frame {
  const f = decoded(data);
  const e = fieldError(f);
  expect({ path: e.path, reason: e.reason }).toEqual({ path, reason });
  return f;
}

function lastSeq(data: Uint8Array): number {
  const m = decoded(data).message;
  if (m.type !== "resync_complete") throw new Error(`got ${String(m.type)}`);
  return m.lastSeq;
}

/** A value that must be thrown as a KoeWireError of this kind. */
function expectWireError(kind: KoeWireError["kind"], f: () => unknown): KoeWireError {
  try {
    f();
  } catch (e) {
    expect(e).toBeInstanceOf(KoeWireError);
    expect((e as KoeWireError).kind).toBe(kind);
    return e as KoeWireError;
  }
  throw new Error(`no ${kind} error`);
}

function expectRoundTrips(f: Frame): void {
  const mp = encodeFrame(f);
  expect(isMessagePack(mp)).toBe(true);
  const back = decoded(mp);
  expect(back.decodeError).toBeUndefined();
  expect(back).toEqual(f);
  const js = encodeFrameJson(f);
  expect(decoded(js), js).toEqual(f);
  expect(encodeFrame(f), "deterministic").toEqual(mp);
}

describe("strings", () => {
  test("a string field takes str only", () => {
    expect(decoded(MP.frame("close").str("code", "revoked").str("message", "bye").data)).toEqual({
      message: { type: "close", code: CloseCode.Revoked, message: "bye" },
    });
    expectFieldError(
      MP.frame("close").str("code", "revoked").put("message", ...binBytes(0x62, 0x79, 0x65)).data,
      "message",
      "want string, got binary",
    );
    expectFieldError(`{"type":"close","code":"revoked","message":5}`, "message", "want string, got integer");
  });
});

describe("integers", () => {
  test("any width and sign", () => {
    const widths = [
      [0xcc, 0xc8], // uint8
      [0xcd, 0x00, 0xc8], // uint16
      [0xce, 0, 0, 0, 0xc8], // uint32
      [0xcf, 0, 0, 0, 0, 0, 0, 0, 0xc8], // uint64
      [0xd1, 0x00, 0xc8], // int16
      [0xd2, 0, 0, 0, 0xc8], // int32
      [0xd3, 0, 0, 0, 0, 0, 0, 0, 0xc8], // int64
    ];
    const encoded = new Set<string>();
    for (const w of widths) {
      const f = decoded(resyncComplete(w));
      expect(f.decodeError, String(w)).toBeUndefined();
      expect(f.message).toEqual({ type: "resync_complete", lastSeq: 200, replayed: 3, gap: false });
      encoded.add(String(encodeFrame(f)));
    }
    expect(encoded.size, "every width encodes back the same (shortest)").toBe(1);

    // Negative fixint and int8.
    expect(lastSeq(resyncComplete([0xff]))).toBe(-1);
    expect(lastSeq(resyncComplete([0xd0, 0xfb]))).toBe(-5);

    // A float64 holding a whole number is not an integer.
    const d200 = new Uint8Array(8);
    new DataView(d200.buffer).setFloat64(0, 200);
    expectFieldError(resyncComplete([0xcb, ...d200]), "last_seq", "want integer, got double");
  });

  test("±(2^53 − 1) fit a typed field; beyond is an error, never a rounded number", () => {
    // 2^53 − 1 = 0x1f_ffff_ffff_ffff as uint64 and as int64.
    expect(lastSeq(resyncComplete([0xcf, 0, 0x1f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff]))).toBe(Number.MAX_SAFE_INTEGER);
    // −(2^53 − 1) = 0xffe0_0000_0000_0001 as int64.
    expect(lastSeq(resyncComplete([0xd3, 0xff, 0xe0, 0, 0, 0, 0, 0, 0x01]))).toBe(Number.MIN_SAFE_INTEGER);
    // 2^53 and −2^53.
    expectFieldError(
      resyncComplete([0xcf, 0, 0x20, 0, 0, 0, 0, 0, 0]),
      "last_seq",
      "integer 9007199254740992 is not a safe JavaScript integer",
    );
    expectFieldError(
      resyncComplete([0xd3, 0xff, 0xe0, 0, 0, 0, 0, 0, 0]),
      "last_seq",
      "integer -9007199254740992 is not a safe JavaScript integer",
    );
    // Long.MAX_VALUE, and uint64 above int64.
    fieldError(decoded(resyncComplete([0xcf, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff])));
    expectFieldError(
      resyncComplete([0xcf, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff]),
      "last_seq",
      "integer 18446744073709551615 is not a safe JavaScript integer",
    );
    // The same in JSON.
    const json = (n: string) => `{"type":"resync_complete","last_seq":${n},"replayed":3,"gap":false}`;
    expect(lastSeq(utf8.encode(json("9007199254740991")))).toBe(Number.MAX_SAFE_INTEGER);
    expect(lastSeq(utf8.encode(json("-9007199254740991")))).toBe(Number.MIN_SAFE_INTEGER);
    expect(fieldError(decoded(json("9007199254740992"))).path).toBe("last_seq");
    expect(fieldError(decoded(json("-9007199254740992"))).path).toBe("last_seq");

    // A typed field never writes a number that is not a safe integer.
    expect(() => C.int.write(2 ** 53)).toThrow(RangeError);
    expect(() => C.int.write(1.5)).toThrow(RangeError);
  });

  test("a free value keeps any int64 or uint64 exact", () => {
    for (const n of [2n ** 53n, -(2n ** 53n), 2n ** 63n - 1n, -(2n ** 63n), 2n ** 64n - 1n]) {
      const v = KoeValue.int(n);
      expect(v).toEqual({ kind: "int", value: n });
      expect(msgpackRead(msgpackWrite(v)), String(n)).toEqual(v);
      expect(jsonWrite(v)).toBe(String(n));
      expect(jsonRead(String(n))).toEqual(v);
    }
    // Safe integers are numbers, whichever way they are built.
    expect(KoeValue.int(2n ** 53n - 1n)).toEqual({ kind: "int", value: Number.MAX_SAFE_INTEGER });
    expect(jsonRead("9007199254740991")).toEqual({ kind: "int", value: Number.MAX_SAFE_INTEGER });
    // Outside 64 bits, or not an integer.
    expect(() => KoeValue.int(2n ** 64n)).toThrow(RangeError);
    expect(() => KoeValue.int(-(2n ** 63n) - 1n)).toThrow(RangeError);
    expect(() => KoeValue.int(0.5)).toThrow(RangeError);
    // A JSON literal beyond uint64 is a double, so it is not an integer.
    expect(jsonRead("18446744073709551616").kind).toBe("double");

    // In an unknown field of a frame and in rpc params, exact through both encodings.
    const f = decoded(`{"type":"rpc","id":"1","method":"future.method","params":{"big":18446744073709551615,"neg":-9223372036854775808}}`);
    const m = f.message;
    if (m.type !== "rpc") throw new Error("want rpc");
    expect(m.params?.get("big")).toEqual({ kind: "int", value: 2n ** 64n - 1n });
    expect(m.params?.get("neg")).toEqual({ kind: "int", value: -(2n ** 63n) });
    expect(decoded(encodeFrame(f))).toEqual(f);
    expect(decoded(encodeFrameJson(f))).toEqual(f);
  });

  test("JSON integers are integer literals only", () => {
    expect(decoded(`{"type":"resync_complete","last_seq":200,"replayed":3,"gap":false}`).message).toEqual({
      type: "resync_complete",
      lastSeq: 200,
      replayed: 3,
      gap: false,
    });
    for (const bad of ["200.0", "2e2", "2E2", "true", `"200"`, "18446744073709551615", "9223372036854775808"]) {
      const f = decoded(`{"type":"resync_complete","last_seq":${bad},"replayed":3,"gap":false}`);
      expect(fieldError(f).path, bad).toBe("last_seq");
    }
  });

  test("bools and floats are not integers", () => {
    expectFieldError(resyncComplete([0xc3]), "last_seq", "want integer, got bool");
    expectFieldError(resyncComplete([0xca, 0x41, 0x20, 0, 0]), "last_seq", "want integer, got double");
  });
});

describe("numbers and booleans", () => {
  test("a number takes a float or an integer", () => {
    const ctx = KoeContext.frame(false);
    expect(C.double.read(KoeValue.double(1.5), ctx)).toBe(1.5);
    expect(C.double.read(KoeValue.int(3), ctx)).toBe(3);
    expect(C.double.read(msgpackRead(bytes(0xca, 0x3f, 0x80, 0, 0)), ctx), "float32").toBe(1);
    expect(C.double.read(jsonRead("1e3"), ctx)).toBe(1000);
    expect(C.double.read(jsonRead("7"), ctx)).toBe(7);
    expectWireError("field", () => C.double.read(KoeValue.bool(true), ctx));
    expectWireError("field", () => C.double.read(KoeValue.str("1.5"), ctx));
    expectWireError("field", () => C.double.read(KoeValue.nil, ctx));
    // A double is written as a double: 1.0, not 1.
    expect(jsonWrite(KoeValue.double(1))).toBe("1.0");
    expect(jsonRead(jsonWrite(KoeValue.double(1)))).toEqual(KoeValue.double(1));
    expect(() => jsonWrite(KoeValue.double(Number.NaN))).toThrow(RangeError);
  });

  test("a boolean takes bool only", () => {
    expect(decoded(resyncComplete([0x01], [0xc3])).message).toEqual({
      type: "resync_complete",
      lastSeq: 1,
      replayed: 3,
      gap: true,
    });
    expectFieldError(resyncComplete([0x01], [0x01]), "gap", "want boolean, got integer");
    expectFieldError(resyncComplete([0x01], [0x00]), "gap", "want boolean, got integer");
    expectFieldError(`{"type":"resync_complete","last_seq":1,"replayed":3,"gap":1}`, "gap", "want boolean, got integer");
    expectFieldError(`{"type":"resync_complete","last_seq":1,"replayed":3,"gap":"true"}`, "gap", "want boolean, got string");
  });
});

describe("bin", () => {
  test("in MessagePack a bin field is bin only", () => {
    const ok = decoded(MP.frame("terminal.out").str("session_id", "S").str("slot", "agent").put("data", ...binBytes(0xde, 0xad)).data);
    expect(ok.decodeError).toBeUndefined();
    expect(ok.message).toEqual({ type: "terminal.out", sessionId: "S", slot: "agent", data: bytes(0xde, 0xad) });
    // The base64 text as a MessagePack str is an error, not its bytes.
    expectFieldError(
      MP.frame("terminal.out").str("session_id", "S").str("slot", "agent").str("data", "3q0=").data,
      "data",
      "want bytes, got string",
    );
  });

  test("in JSON a bin field is base64", () => {
    const ok = decoded(`{"type":"terminal.out","session_id":"S","slot":"agent","data":"3q0="}`);
    expect(ok.decodeError).toBeUndefined();
    expect(ok.message).toEqual({ type: "terminal.out", sessionId: "S", slot: "agent", data: bytes(0xde, 0xad) });
    expectFieldError(`{"type":"terminal.out","session_id":"S","slot":"agent","data":"not base64!"}`, "data", "want base64 bytes");
    expectFieldError(`{"type":"terminal.out","session_id":"S","slot":"agent","data":[222,173]}`, "data", "want bytes, got array");
  });

  test("in an rpc_result a bin field takes either form", () => {
    // Typed params/results travel inside the free `result` map, whose frame
    // encoding the typed helper does not know: bin or base64 are both read.
    const want: TerminalSubscribeResult = { buffer: bytes(1, 2, 0xff), cols: 80, rows: 24 };
    const frame = frameOf(rpcSuccess("1", RpcMethods.TerminalSubscribe, want));

    const viaMsgPack = decoded(encodeFrame(frame)).message;
    if (viaMsgPack.type !== "rpc_result") throw new Error("want rpc_result");
    expect(viaMsgPack.result?.get("buffer")?.kind).toBe("bin");
    expect(rpcOutcome(viaMsgPack, RpcMethods.TerminalSubscribe)).toEqual({ kind: "ok", result: want });

    const viaJson = decoded(encodeFrameJson(frame)).message;
    if (viaJson.type !== "rpc_result") throw new Error("want rpc_result");
    expect(viaJson.result?.get("buffer")?.kind).toBe("str");
    expect(rpcOutcome(viaJson, RpcMethods.TerminalSubscribe)).toEqual({ kind: "ok", result: want });

    expectWireError("field", () =>
      RpcMethods.TerminalSubscribe.result.fromValue(KoeValue.of({ buffer: "not base64!", cols: 1, rows: 1 })),
    );
  });
});

describe("nil", () => {
  const reason = "null is not allowed: omit the field";

  test("in a typed field it is an error", () => {
    // Required field.
    expectFieldError(MP.frame("close").str("code", "revoked").put("message", 0xc0).data, "message", reason);
    // Optional field: nil is not "absent".
    const text = [0x82, ...strBytes("code"), ...strBytes("c"), ...strBytes("text"), ...strBytes("m")];
    const opt = expectFieldError(
      MP.frame("engine.notice").put("seq", 0x05).str("level", "info").put("message", ...text).put("session_id", 0xc0).data,
      "session_id",
      reason,
    );
    expect(opt.seq).toBe(5);
    expectFieldError(
      `{"type":"engine.notice","seq":5,"level":"info","message":{"code":"c","text":"m"},"session_id":null}`,
      "session_id",
      reason,
    );
    // Nested, with the dotted path.
    expectFieldError(
      `{"type":"hello","protocol_version":5,"min_protocol_version":5,"client":{"kind":"android","device_name":"P","app_version":"1","os_version":null}}`,
      "client.os_version",
      reason,
    );
    // An element of a typed array.
    expectFieldError(
      `{"type":"session.patch","seq":1,"session_id":"S","rev":2,"changes":{},"unset":["a",null]}`,
      "unset.1",
      "want string, got null",
    );
    // The same frame without the nil field is fine.
    expect(decoded(`{"type":"engine.notice","seq":5,"level":"info","message":{"code":"c","text":"m"}}`)).toEqual({
      message: { type: "engine.notice", level: EngineNoticeLevel.Info, message: { code: "c", text: "m" } },
      seq: 5,
    });
    // seq: nil is an error too.
    expect(notDecoded(`{"type":"engine.notice","seq":null,"level":"info","message":{"code":"c","text":"m"}}`).kind).toBe("bad_seq");
  });

  test("inside a free value it is kept", () => {
    const f = decoded(`{"type":"rpc","id":"1","method":"future.method","params":{"a":null,"b":[1,null,{"c":null}]}}`);
    expect(f.decodeError).toBeUndefined();
    const rpc = f.message;
    if (rpc.type !== "rpc") throw new Error("want rpc");
    expect(rpc.params?.get("a")).toEqual(KoeValue.nil);
    expect(rpc.params?.get("b")).toEqual(KoeValue.of([1, null, { c: null }]));
    expect(decoded(encodeFrame(f))).toEqual(f);
    expect(decoded(encodeFrameJson(f))).toEqual(f);

    const tool = ChatTool.fromValue(KoeValue.of({ tool_use_id: "t", name: "Edit", state: "running", input: { x: null } }));
    expect(tool.input?.get("x")).toEqual(KoeValue.nil);
    // The free map itself sent as nil is still an error.
    expectFieldError(`{"type":"rpc","id":"1","method":"engine.ping","params":null}`, "params", reason);
  });
});

describe("unknown fields, types and enum values", () => {
  test("unknown fields are ignored", () => {
    const plain = resyncComplete([0x07]);
    const extra = MP.frame("resync_complete")
      .put("last_seq", 0x07)
      .put("replayed", 0x03)
      .put("gap", 0xc2)
      .put("brand_new", 0x93, 0x01, 0xc0, 0xc3)
      .put("ext", 0xd4, 0x01, 0xff)
      .str("more", "x").data;
    const f = decoded(extra);
    expect(f.decodeError).toBeUndefined();
    expect(f).toEqual(decoded(plain));

    const j = decoded(`{"type":"session.removed","seq":9,"session_id":"S","why":null,"extra":{"a":1}}`);
    expect(j.decodeError).toBeUndefined();
    expect(j.message).toEqual({ type: "session.removed", sessionId: "S" });
  });

  test("an unknown type is kept", () => {
    const f = decoded(MP.frame("future.thing").put("seq", 0x07).put("x", 0x2a).put("n", 0xc0).data);
    expect(f.decodeError).toBeUndefined();
    expect(f.seq).toBe(7);
    expect(frameType(f)).toBe("future.thing");
    expect(f.message).toEqual({ type: Unknown, rawType: "future.thing", fields: KoeValue.asMap(KoeValue.of({ x: 42, n: null })) });
    expect(MessageType.isKnown(frameType(f))).toBe(false);
    expect(messageInfo("future.thing")).toBeUndefined();
    expect(decoded(encodeFrame(f))).toEqual(f);
    expect(decoded(encodeFrameJson(f))).toEqual(f);
  });

  test("an unknown enum value is kept", () => {
    const f = decoded(`{"type":"close","code":"too_many_tabs","message":"m"}`);
    const c = f.message;
    if (c.type !== "close") throw new Error("want close");
    expect(c.code).toBe(CloseCode.of("too_many_tabs"));
    expect(CloseCode.isKnown(c.code)).toBe(false);
    expect(CloseCode.isKnown(CloseCode.Revoked)).toBe(true);
    expect(KoeValue.asMap(frameToValue(f))?.get("code")).toEqual(KoeValue.str("too_many_tabs"));
    expect(decoded(encodeFrame(f))).toEqual(f);
  });
});

describe("malformed frames", () => {
  test("a missing required field gives the unknown message and the error, without throwing", () => {
    const f = expectFieldError(`{"type":"session.removed","seq":3}`, "session_id", "required field missing");
    expect(f.seq).toBe(3);
    expect(f.message).toEqual({ type: Unknown, rawType: "session.removed", fields: new Map() });
    expect(MessageType.isKnown(frameType(f))).toBe(true);
    // The connection goes on: the next frame decodes.
    expect(decoded(`{"type":"session.removed","seq":4,"session_id":"S"}`).message).toEqual({
      type: "session.removed",
      sessionId: "S",
    });
    expectFieldError(
      `{"type":"chat.upsert","seq":1,"item":{"id":"i","session_id":"S","rev":1,"ts":1,"kind":"tool","tool":{"name":"Edit","state":"running"}}}`,
      "item.tool.tool_use_id",
      "required field missing",
    );
  });

  test("seq is an integer of at least 1", () => {
    expect(decoded(`{"type":"session.removed","seq":1,"session_id":"S"}`).seq).toBe(1);
    expect(decoded(`{"type":"engine.ping"}`).seq).toBeUndefined();
    for (const bad of ["0", "-1", "1.0", "true", `"1"`, "18446744073709551615"]) {
      const e = notDecoded(`{"type":"session.removed","seq":${bad},"session_id":"S"}`);
      expect({ kind: e.kind, path: e.path }, bad).toEqual({ kind: "bad_seq", path: "session.removed" });
    }
    expect(() => encodeFrame({ message: { type: "session.removed", sessionId: "S" }, seq: 0 })).toThrow(RangeError);
  });

  test("not a frame", () => {
    expect(notDecoded(bytes(0x93, 1, 2, 3)).kind).toBe("not_a_frame");
    expect(notDecoded("[1]").kind).toBe("not_a_frame");
    expect(notDecoded(bytes()).kind).toBe("not_a_frame");
    expect(notDecoded(`{"seq":1}`).kind).toBe("no_type");
    expect(notDecoded(`{"type":null}`).kind).toBe("no_type");
    expect(notDecoded(new MP().put("type", ...binBytes(0x61)).data).kind).toBe("no_type");
    expect(notDecoded(bytes(0x81, 0xa4)).kind).toBe("malformed"); // truncated
    // A map key must be a str.
    expectWireError("malformed", () => msgpackRead(bytes(0x81, 0xc4, 0x01, 0x61, 0x01)));
    // JSON bytes that are not UTF-8.
    expect(notDecoded(bytes(0x7b, 0x22, 0xff, 0x22, 0x3a, 0x31, 0x7d)).kind).toBe("malformed");
  });

  test("hostile input", () => {
    expectWireError("malformed", () => msgpackRead(bytes(0xdd, 0xff, 0xff, 0xff, 0xff)));
    expectWireError("malformed", () => msgpackRead(bytes(0xc6, 0x7f, 0xff, 0xff, 0xff)));
    const deep = new Uint8Array(10_001).fill(0x91);
    deep[10_000] = 0;
    expectWireError("malformed", () => msgpackRead(deep));
    expectWireError("malformed", () => jsonRead("[".repeat(10_000)));
    expectWireError("malformed", () => msgpackRead(bytes(0xa2, 0xff, 0xfe))); // not UTF-8
    expectWireError("malformed", () => msgpackRead(bytes(0x01, 0x02))); // trailing bytes
    for (const bad of ["{", `{"a":}`, "[1,]", "tru", "{} x", "NaN", "[Infinity]"]) {
      expectWireError("malformed", () => jsonRead(bad));
    }
    // decodeFrame never throws on them.
    expect(notDecoded(`{"type":"x","a":${"[".repeat(10_000)}`).kind).toBe("malformed");
    const deepFrame = new Uint8Array([0x82, ...strBytes("type"), ...strBytes("x"), ...strBytes("a"), ...deep]);
    expect(notDecoded(deepFrame).kind).toBe("malformed");
  });
});

describe("writing", () => {
  test("encoding rules", () => {
    // Absent optionals are not written; bin stays bin; type and seq are set.
    const f = frameOf({ type: "terminal.out", sessionId: "S", slot: "agent", data: bytes(1, 2) });
    expect(msgpackRead(encodeFrame(f))).toEqual(KoeValue.of({ type: "terminal.out", session_id: "S", slot: "agent", data: bytes(1, 2) }));
    const notice = frameOf({ type: "engine.notice", level: EngineNoticeLevel.Warning, message: { code: "c", text: "m" } }, 3);
    expect([...(KoeValue.asMap(msgpackRead(encodeFrame(notice)))?.keys() ?? [])]).toEqual(["level", "message", "seq", "type"]);
    expect(encodeFrameJson(notice)).not.toContain("null");

    // Integers in their shortest form, doubles as float64.
    const cases: [KoeValue, Uint8Array][] = [
      [KoeValue.int(0), bytes(0x00)],
      [KoeValue.int(127), bytes(0x7f)],
      [KoeValue.int(128), bytes(0xcc, 0x80)],
      [KoeValue.int(256), bytes(0xcd, 0x01, 0x00)],
      [KoeValue.int(70000), bytes(0xce, 0x00, 0x01, 0x11, 0x70)],
      [KoeValue.int(-1), bytes(0xff)],
      [KoeValue.int(-33), bytes(0xd0, 0xdf)],
      [KoeValue.int(-(2n ** 63n)), bytes(0xd3, 0x80, 0, 0, 0, 0, 0, 0, 0)],
      [KoeValue.int(2n ** 64n - 1n), bytes(0xcf, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff)],
      [KoeValue.int(Number.MAX_SAFE_INTEGER), bytes(0xcf, 0, 0x1f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff)],
      [KoeValue.double(1), bytes(0xcb, 0x3f, 0xf0, 0, 0, 0, 0, 0, 0)],
      [KoeValue.bin(bytes(7)), bytes(0xc4, 0x01, 0x07)],
      [KoeValue.nil, bytes(0xc0)],
    ];
    for (const [v, want] of cases) {
      expect(msgpackWrite(v), jsonWrite(v)).toEqual(want);
      expect(msgpackRead(msgpackWrite(v))).toEqual(v);
    }
  });
});

describe("round trips of generated types", () => {
  test("a session with a pending question", () => {
    const session: Session = {
      id: "6f9619ff-8b86-d011-b42d-00c04fc964ff",
      rev: 41,
      name: "koecode",
      kind: SessionKind.Agent,
      projectId: "0a1b2c3d-0000-4000-8000-000000000001",
      path: "koecode",
      fullPath: "/home/u/koecode",
      sortOrder: 2,
      isOrchestrator: false,
      provider: AgentProvider.ClaudeCode,
      status: SessionStatus.Running,
      activity: SessionActivity.WaitingPermission,
      activeSubagentIds: ["agent-1"],
      pendingPermission: {
        requestId: "0a1b2c3d-0000-4000-8000-0000000000aa",
        toolUseId: "toolu_1",
        tool: "AskUserQuestion",
        message: { code: "permission_message", args: new Map([["message", KoeValue.str("Which one?")]]), text: "Which one?" },
        allowAlways: false,
        question: {
          questions: [
            {
              question: "Pick a colour",
              header: "Colour",
              options: [{ label: "Red", description: "warm" }, { label: "Blue" }],
            },
          ],
          currentIndex: 0,
          answers: [],
        },
      },
      awaitingReplySince: 1_762_780_800_000,
      holdingPeerMessage: false,
    };
    const f = frameOf({ type: "session.upsert", session }, 12);
    expectRoundTrips(f);
    const v = KoeValue.asMap(msgpackRead(encodeFrame(f)))?.get("session");
    const question = KoeValue.asMap(KoeValue.asMap(KoeValue.asMap(v)?.get("pending_permission"))?.get("question"));
    expect(question?.get("current_index")).toEqual(KoeValue.int(0));
    expect(KoeValue.asMap(v)?.has("web_view")).toBe(false);
  });

  test("a chat tool item with a diff", () => {
    const item: ChatItem = {
      id: "toolu_01EDIT",
      sessionId: "S",
      rev: 2,
      ts: 1_762_780_802_250,
      kind: ChatItemKind.Tool,
      tool: {
        toolUseId: "toolu_01EDIT",
        name: "Edit",
        agentId: "agent-1",
        input: new Map([
          ["file_path", KoeValue.str("/tmp/a.go")],
          ["replace_all", KoeValue.bool(false)],
          ["n", KoeValue.double(0.5)],
        ]),
        state: ChatToolState.Succeeded,
        detail: { primaryInfo: "a.go", secondaryInfo: "+2 -1" },
        diff: {
          filePath: "/tmp/a.go",
          isNewFile: false,
          hunks: [{ oldStart: 10, oldLines: 3, newStart: 10, newLines: 4, lines: [" a", "-b", "+c", "+d", " e"] }],
        },
      },
    };
    expectRoundTrips(frameOf({ type: "chat.upsert", item }, 175));
    expect(ChatItem.fromValue(jsonRead(jsonWrite(ChatItem.toValue(item))))).toEqual(item);
  });

  test("terminal.out in MessagePack and JSON", () => {
    const data = bytes(0x1b, 0x5b, 0x31, 0x6d, 0, 0x80, 0xff, 0x0d, 0x0a);
    const f = frameOf({ type: "terminal.out", sessionId: "S", slot: "agent", data });
    expectRoundTrips(f);
    expect(KoeValue.asMap(msgpackRead(encodeFrame(f)))?.get("data")).toEqual(KoeValue.bin(data));
    const js = encodeFrameJson(f);
    const b64 = Buffer.from(data).toString("base64");
    expect(base64Encode(data)).toBe(b64);
    expect(js).toContain(`"data":"${b64}"`);
    expect(KoeValue.asMap(jsonRead(js))?.get("data")).toEqual(KoeValue.str(b64));
    const back = decoded(js).message;
    if (back.type !== "terminal.out") throw new Error("want terminal.out");
    expect(back.data).toEqual(data);
  });

  test("a frame of 1 MiB", () => {
    // The largest frame KoeWire allows (welcome's max frame size): bin32 and str32.
    const size = 1 << 20;
    const data = new Uint8Array(size);
    for (let i = 0; i < size; i++) data[i] = (i * 31 + 7) & 0xff;
    const out = frameOf({ type: "terminal.out", sessionId: "S", slot: "agent", data });
    const mp = encodeFrame(out);
    expect(mp.length).toBeGreaterThan(size);
    expect(decoded(mp)).toEqual(out);
    expect(decoded(encodeFrameJson(out))).toEqual(out);

    const text = "ñ".repeat(size / 2);
    const notice = frameOf({ type: "engine.notice", level: EngineNoticeLevel.Info, message: { code: "c", text } }, 1);
    expect(decoded(encodeFrame(notice))).toEqual(notice);
    expect(decoded(encodeFrameJson(notice))).toEqual(notice);
  });
});

describe("catalog and rpc helpers", () => {
  test("message type catalog", () => {
    expect(MessageType.of("session.patch")).toBe("session.patch");
    expect(MessageType.values).toContain("chat.upsert");
    expect(MessageType.isKnown("nope")).toBe(false);
    for (const t of MessageType.values) {
      expect(MessageType.isKnown(t)).toBe(true);
      expect(messageInfo(t), t).toBeDefined();
    }
    expect(messageInfo("session.patch")?.ephemeral).toBe(false);
    expect(messageInfo("terminal.out")?.ephemeral).toBe(true);
    expect(PROTOCOL_VERSION).toBe(5);
    expect(MIN_PROTOCOL_VERSION).toBe(5);
  });

  test("rpc helpers", () => {
    const call = rpcCall("1", RpcMethods.TerminalSubscribe, TerminalSubscribeParams.fromValue(KoeValue.of({ session_id: "S", slot: "agent" })));
    expect(call.method).toBe("terminal.subscribe");
    const back = decoded(encodeFrame(frameOf(call))).message;
    if (back.type !== "rpc") throw new Error("want rpc");
    const params = rpcParams(back, RpcMethods.TerminalSubscribe);
    expect(params.ok && params.value.sessionId).toBe("S");
    // Params that do not fit are an error, not an exception.
    const bad = rpcParams({ type: "rpc", id: "1", method: "terminal.subscribe", params: new Map() }, RpcMethods.TerminalSubscribe);
    expect(bad.ok).toBe(false);

    const fail = rpcFailure("2", RpcErrorCode.NotFound, "no");
    const r = decoded(encodeFrameJson(frameOf(fail))).message;
    if (r.type !== "rpc_result") throw new Error("want rpc_result");
    const outcome = rpcOutcome(r, RpcMethods.DeviceRevoke);
    expect(outcome.kind === "error" && outcome.error.code).toBe(RpcErrorCode.NotFound);
    // A result that does not fit its method is malformed.
    const wrong = rpcOutcome({ type: "rpc_result", id: "3", result: new Map([["buffer", KoeValue.int(1)]]) }, RpcMethods.TerminalSubscribe);
    expect(wrong.kind).toBe("malformed");
  });
});
