// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { Text } from "./generated/defs";
import { KoeValue } from "./value";

/*
 * Helpers for Text (defs/Text.json): its args are a free map on the wire, so
 * these read an argument as one of the kinds texts.yaml declares, and turn
 * texts into the value they take as the argument of another.
 *
 * Reading never fails on a code the client does not know or an argument of an
 * unexpected kind: the text is kept as it came, and its `text` is the English
 * fallback to show.
 */

/** The texts as a `text_list` argument value. */
export function textListValue(texts: readonly Text[]): KoeValue {
  return KoeValue.arr(texts.map((t) => Text.toValue(t)));
}

/** The argument `name` as a string. */
export function argString(t: Text, name: string): string | undefined {
  return KoeValue.asString(t.args?.get(name));
}

/**
 * The argument `name` as an integer (`int`, `duration_ms`, `time_ms`); one
 * outside ±(2^53 − 1) does not fit a `number` and reads as absent.
 */
export function argInt(t: Text, name: string): number | undefined {
  const v = t.args?.get(name);
  return v?.kind === "int" && typeof v.value === "number" ? v.value : undefined;
}

/** The argument `name` as a nested text. */
export function argText(t: Text, name: string): Text | undefined {
  const v = t.args?.get(name);
  return v === undefined ? undefined : textOrUndefined(v);
}

/** The argument `name` as a list of texts, in order. */
export function argTextList(t: Text, name: string): readonly Text[] | undefined {
  const items = KoeValue.asList(t.args?.get(name));
  if (items === undefined) return undefined;
  const out: Text[] = [];
  for (const it of items) {
    const x = textOrUndefined(it);
    if (x === undefined) return undefined;
    out.push(x);
  }
  return out;
}

function textOrUndefined(v: KoeValue): Text | undefined {
  if (v.kind !== "obj") return undefined;
  try {
    return Text.fromValue(v);
  } catch {
    return undefined;
  }
}
