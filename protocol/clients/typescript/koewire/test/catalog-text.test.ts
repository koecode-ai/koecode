// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, test } from "vitest";
import {
  type CatalogText,
  type CatalogTextArgument,
  type CatalogTextArgumentKind,
  KoeValue,
  type RpcError,
  RpcErrorCode,
  Text,
  Unknown,
  argInt,
  argString,
  argText,
  argTextList,
  catalogText,
  catalogTextArguments,
  catalogTextCode,
  catalogTextCodes,
  catalogTextEnglishTemplate,
  catalogTextEnglishTemplates,
  decodeFrame,
  textListValue,
} from "../src/index";
import { fixtureBytes, schemaDir } from "./paths";

/*
 * CatalogText, generated from texts.yaml, and the Text helpers on the
 * `rpc_result@error_detail*` fixtures: a received Text becomes the typed case
 * of its code when the code is known and its arguments fit, and the unknown
 * case with the text as it came otherwise.
 */

/** A Text, without `args` when there are none. */
function text(code: string, txt: string, args?: Record<string, KoeValue>): Text {
  return args === undefined ? { code, text: txt } : { code, args: new Map(Object.entries(args)), text: txt };
}

const notFound = text("plan_error_plan_not_found", "That plan no longer exists.");
const notRunning = text("plan_error_plan_not_launched", "The plan is no longer running.");

function held(reason: KoeValue | undefined, agent: KoeValue | undefined): Text {
  const args: Record<string, KoeValue> = {};
  if (reason !== undefined) args["reason"] = reason;
  if (agent !== undefined) args["agent"] = agent;
  return text("alert_plan_agent_held", "Codex is held: That plan no longer exists.", args);
}

/** The error of fixture `rpc_result@<variant>` from one of its files. */
function errorFrom(variant: string, ext: "msgpack" | "json"): RpcError {
  const r = decodeFrame(fixtureBytes(`rpc_result@${variant}.${ext}`));
  if (!r.ok) throw r.error;
  const m = r.frame.message;
  if (m.type !== "rpc_result") throw new Error(`${variant}.${ext}: not an rpc_result`);
  if (m.error === undefined) throw new Error(`${variant}.${ext}: not an error answer`);
  return m.error;
}

/** The error of fixture `rpc_result@<variant>`, the same from both files. */
function error(variant: string): RpcError {
  const mp = errorFrom(variant, "msgpack");
  expect(errorFrom(variant, "json"), `${variant}: msgpack and json differ`).toEqual(mp);
  return mp;
}

function detail(variant: string): Text {
  const d = error(variant).detail;
  if (d === undefined) throw new Error(`${variant}: no error detail`);
  return d;
}

describe("CatalogText", () => {
  test("known code", () => {
    const t = held(Text.toValue(notFound), KoeValue.str("Codex"));
    const c = catalogText(t);
    const want: CatalogText = {
      code: "alert_plan_agent_held",
      reason: { code: "plan_error_plan_not_found" },
      agent: "Codex",
    };
    expect(c).toEqual(want);
    expect(catalogTextCode(c)).toBe("alert_plan_agent_held");
    expect(catalogTextEnglishTemplate(c)).toBe("{agent} is held: {reason}");
    expect(catalogText(notRunning)).toEqual({ code: "plan_error_plan_not_launched" });
    expect(catalogTextEnglishTemplate({ code: "plan_error_plan_not_launched" })).toBe("The plan is no longer running.");
    // The discriminant narrows to the case's arguments.
    if (c.code === "alert_plan_agent_held") expect(c.agent).toBe("Codex");
  });

  test("catalog lists", () => {
    // Sorted, and holding the codes these tests use (the catalog grows).
    expect([...catalogTextCodes].sort()).toEqual(catalogTextCodes);
    expect(catalogTextCodes).toEqual(
      expect.arrayContaining([
        "alert_plan_agent_held",
        "plan_error_no_steps",
        "plan_error_plan_not_launched",
        "plan_error_plan_not_found",
      ]),
    );
    expect(new Set(catalogTextEnglishTemplates.keys())).toEqual(new Set(catalogTextCodes));
  });

  test("unknown code from a fixture", () => {
    const d = detail("error_detail_unknown");
    const c = catalogText(d);
    expect(c).toEqual({ code: Unknown, text: d });
    expect(catalogTextCode(c)).toBe("update_error_from_a_newer_engine");
    expect(catalogTextEnglishTemplate(c)).toBeUndefined();
    if (c.code !== Unknown) throw new Error("want the unknown case");
    expect(c.text.text).toBe("Update 9.1.0 failed 3 times: a reason this client does not know");
    expect(argString(c.text, "version")).toBe("9.1.0");
  });

  test("nested unknown code", () => {
    const review = text("sample_review", "Review");
    const c = catalogText(held(Text.toValue(review), KoeValue.str("Codex")));
    expect(c).toEqual({
      code: "alert_plan_agent_held",
      reason: { code: Unknown, text: review },
      agent: "Codex",
    });
  });

  test("arguments that do not fit", () => {
    // A string where the catalog says text.
    const asString = held(KoeValue.str("That plan no longer exists."), KoeValue.str("Codex"));
    expect(catalogText(asString)).toEqual({ code: Unknown, text: asString });
    // A missing argument.
    const missing = held(Text.toValue(notFound), undefined);
    expect(catalogText(missing)).toEqual({ code: Unknown, text: missing });
    // No args at all.
    const none = text("alert_plan_agent_held", "x");
    expect(catalogText(none)).toEqual({ code: Unknown, text: none });
    // A map that is not a text.
    const notText = held(KoeValue.of({ x: 1 }), KoeValue.str("Codex"));
    expect(catalogText(notText)).toEqual({ code: Unknown, text: notText });
    // An int that does not fit a number.
    const huge = text("agent_server_exited", "x", { agent: KoeValue.str("Codex"), exit_code: KoeValue.int(2n ** 53n) });
    expect(catalogText(huge)).toEqual({ code: Unknown, text: huge });
    // An argument the catalog does not declare is ignored.
    const base = held(Text.toValue(notFound), KoeValue.str("Codex"));
    const extra: Text = { ...base, args: new Map([...(base.args ?? []), ["task", KoeValue.int(1)]]) };
    expect(catalogText(extra)).toEqual({
      code: "alert_plan_agent_held",
      reason: { code: "plan_error_plan_not_found" },
      agent: "Codex",
    });
  });

  /**
   * The arguments of every code as texts.yaml declares them, read from its
   * flow-style `args: { name: kind, … }` lines (what koegen accepts there).
   */
  function yamlArguments(): Map<string, CatalogTextArgument[]> {
    const kinds = new Set<string>(["string", "int", "duration_ms", "time_ms", "text", "text_list"]);
    const out = new Map<string, CatalogTextArgument[]>();
    let code: string | undefined;
    for (const line of readFileSync(join(schemaDir, "texts.yaml"), "utf8").split("\n")) {
      if (line.startsWith("#") || line.trim() === "") continue;
      if (!line.startsWith(" ") && line.endsWith(":")) {
        code = line.slice(0, -1);
        out.set(code, []);
        continue;
      }
      const trimmed = line.trim();
      if (code === undefined || !trimmed.startsWith("args:")) continue;
      const body = trimmed.slice("args:".length).trim().replace(/^\{/, "").replace(/\}$/, "");
      out.set(
        code,
        body.split(",").map((pair) => {
          const [name, kind] = pair.split(":").map((s) => s.trim());
          expect(kinds.has(kind!), `${code}: kind ${kind}`).toBe(true);
          return { name: name!, kind: kind as CatalogTextArgumentKind };
        }),
      );
    }
    return out;
  }

  test("arguments match the catalog", () => {
    const want = yamlArguments();
    expect(new Set(want.keys())).toEqual(new Set(catalogTextCodes));
    expect(catalogTextArguments).toEqual(want);
    expect(catalogTextArguments.get("agent_start_timeout")).toEqual([
      { name: "agent", kind: "string" },
      { name: "timeout", kind: "duration_ms" },
      { name: "error", kind: "string" },
    ]);
    expect(catalogTextArguments.get("plan_error_plan_not_launched")).toEqual([]);
    for (const [code, args] of catalogTextArguments) {
      const template = catalogTextEnglishTemplates.get(code);
      expect(template, code).toBeDefined();
      for (const a of args) expect(template, `${code}: ${a.name}`).toContain(`{${a.name}}`);
    }
  });
});

describe("Text fixtures", () => {
  test("detail with string and int", () => {
    const e = error("error_detail");
    expect(e.code).toBe(RpcErrorCode.Unavailable);
    const d = detail("error_detail");
    expect(d.code).toBe("agent_start_timeout");
    expect(d.text).toBe("Codex did not start within 30 s.");
    expect(argString(d, "agent")).toBe("Codex");
    expect(argInt(d, "seconds")).toBe(30);
    expect(d.args?.size).toBe(2);
    // Another kind than the one asked for is only absent.
    expect(argInt(d, "agent")).toBeUndefined();
    expect(argText(d, "seconds")).toBeUndefined();
  });

  test("nested text and list", () => {
    const d = detail("error_detail_nested");
    expect(d.code).toBe("sample_missing");
    expect(argText(d, "item")).toEqual(text("sample_design", "Design"));
    expect(argText(d, "item")?.args, "absent args stay absent").toBeUndefined();
    const missing = argTextList(d, "missing");
    if (missing === undefined) throw new Error("no missing list");
    expect(missing.map((t) => t.code)).toEqual(["sample_requirements", "sample_group"]);
    expect(missing[0]!.text).toBe("Requirements");
    expect(missing[1]!.text).toBe("Entries of group #1");
    expect(argInt(missing[1]!, "group")).toBe(1);
    expect(argText(missing[1]!, "item")).toEqual(text("sample_breakdown", "Entries"));

    // Built in TypeScript, the same text is the same value.
    const built = text(d.code, d.text, {
      item: Text.toValue(text("sample_design", "Design")),
      missing: textListValue([
        text("sample_requirements", "Requirements"),
        text("sample_group", "Entries of group #1", {
          item: Text.toValue(text("sample_breakdown", "Entries")),
          group: KoeValue.int(1),
        }),
      ]),
    });
    expect(built).toEqual(d);
  });

  test("unknown code keeps its args and fallback", () => {
    const d = detail("error_detail_unknown");
    expect(d.code).toBe("update_error_from_a_newer_engine");
    expect(d.text).toBe("Update 9.1.0 failed 3 times: a reason this client does not know");
    expect(d.args).toEqual(
      new Map<string, KoeValue>([
        ["version", KoeValue.str("9.1.0")],
        ["attempts", KoeValue.int(3)],
        ["since", KoeValue.int(1_763_030_400_000)],
        ["reason", KoeValue.of({ code: "update_reason_not_known_either", text: "a reason this client does not know" })],
      ]),
    );
    expect(argText(d, "reason")?.text).toBe("a reason this client does not know");
  });

  test("error without detail", () => {
    expect(error("error").detail).toBeUndefined();
  });
});
