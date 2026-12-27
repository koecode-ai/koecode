/*
 * Translation of the Mac's `EngineTextRendererTests.swift`, case by case and with its names: every
 * render fixes its language, so the tests do not depend on the language of the machine. Differences: durations and
 * dates are the desktop's own formats (`EngineTextRenderer.duration`, `Intl`), so they are compared by their digits;
 * the default language is the app's (`useEngineText`), not a bundle's. The table is the one the build generates
 * from the common catalog (vite/engineTexts.ts); its coverage is EngineTextCatalogTests.test.ts's.
 */
import { KoeValue, Text, textListValue } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { EngineTextRenderer, GENERATED_ENGINE_TEXTS, engineText } from "../src/engineText";

const renderer = new EngineTextRenderer();

function text(code: string, args?: Record<string, KoeValue>, fallback = "FALLBACK"): Text {
  return { code, text: fallback, ...(args === undefined ? {} : { args: new Map(Object.entries(args)) }) };
}

const value = (t: Text): KoeValue => Text.toValue(t);
const str = (s: string): KoeValue => KoeValue.str(s);
const int = (n: number | bigint): KoeValue => KoeValue.int(n);

/** The real catalog plus codes no real text uses yet: `time_ms`, `text_list`, a repeated argument and a wrapper to nest without end. */
function injected(): EngineTextRenderer {
  const spanish = new Map(GENERATED_ENGINE_TEXTS.spanishTemplates);
  const english = new Map(GENERATED_ENGINE_TEXTS.englishTemplates);
  const args = new Map(GENERATED_ENGINE_TEXTS.arguments);
  for (const [code, es, en, declared] of [
    ["test_since", "Desde {since}", "Since {since}", [{ name: "since", kind: "time_ms" }]],
    ["test_waiting", "Esperando {items}.", "Waiting for {items}.", [{ name: "items", kind: "text_list" }]],
    ["test_twice", "{x} y otra vez {x}", "{x} and again {x}", [{ name: "x", kind: "string" }]],
    ["test_wrap", "<{inner}>", "[{inner}]", [{ name: "inner", kind: "text" }]],
  ] as const) {
    spanish.set(code, es);
    english.set(code, en);
    args.set(code, declared);
  }
  return new EngineTextRenderer({ arguments: args, englishTemplates: english, spanishTemplates: spanish });
}

const actions = [text("permission_edit_file", undefined, "Edit file"), text("permission_write_file", undefined, "Write file"), text("permission_run_bash", undefined, "Run bash command")];
const digits = (s: string): string => s.replace(/\D/g, "");

describe("EngineTextRendererTests", () => {
  it("testUS1_1_stringArgumentsInEachLanguage", () => {
    const t = text("update_available_notice", { version: str("0.4.0") }, "Engine update available: 0.4.0");
    expect(renderer.render(t, "en")).toBe("Engine update available: 0.4.0");
    expect(renderer.render(t, "es")).toBe("Hay una actualización del motor: 0.4.0");
  });

  it("testUS1_2_durationFormattedForTheLanguage", () => {
    const t = text("agent_start_timeout", { agent: str("Codex"), timeout: int(30_000), error: str("context deadline exceeded") });
    const enOut = renderer.render(t, "en");
    const esOut = renderer.render(t, "es");
    expect(enOut).toBe(`The Codex server did not answer within ${EngineTextRenderer.duration(30_000, "en")}: context deadline exceeded`);
    expect(esOut).toBe(`El servidor de Codex no respondió en ${EngineTextRenderer.duration(30_000, "es")}: context deadline exceeded`);
    expect(enOut.includes("30000") || esOut.includes("30000")).toBe(false);
    expect(digits(EngineTextRenderer.duration(90_000, "es"))).toBe("130");
  });

  it("testUS1_3_nestedTextsTranslatedInTheTemplatesOrder", () => {
    const t = text("plan_stop_cut_off", {
      reason: value(text("permission_edit_file", undefined, "Edit file")),
    });
    expect(renderer.render(t, "es")).toBe("Su agente se interrumpió dos veces sin terminar el paso. La última vez: Editar archivo");
    expect(renderer.render(t, "en")).toBe("Its agent was interrupted twice without finishing the step. The last time: Edit file");
  });

  it("testUS1_4_integersInPlainDigits", () => {
    const exited = text("agent_server_exited", { agent: str("Claude"), exit_code: int(137) });
    expect(renderer.render(exited, "es")).toBe("El servidor de Claude terminó (estado de salida 137)");
    expect(renderer.render(exited, "en")).toBe("The Claude server ended (exit status 137)");
    const blocked = text("alert_plan_step_stopped", { number: int(1234n), title: str("Sync"), why: value(text("permission_write_file", undefined, "Write file")) });
    expect(renderer.render(blocked, "es")).toBe("El paso #1234 «Sync» está parado. Escribir archivo");
    expect(renderer.render(blocked, "en")).toBe("Step #1234 “Sync” is stopped. Write file");
  });

  it("testUS1_5_timeAndListFromAnInjectedCatalog", () => {
    const r = injected();
    const since = text("test_since", { since: int(1_763_030_400_000) });
    for (const language of ["es", "en"] as const) {
      const out = r.render(since, language);
      const expected = new Intl.DateTimeFormat(language, { dateStyle: "medium", timeStyle: "short" }).format(new Date(1_763_030_400_000));
      expect(out).toBe((language === "es" ? "Desde " : "Since ") + expected);
      expect(out).toContain("2025");
      expect(out).not.toContain("1763030400000");
    }
    expect(r.render(since, "es").toLowerCase()).toContain("nov");

    const waiting = text("test_waiting", { items: textListValue(actions) });
    expect(r.render(waiting, "es")).toBe("Esperando Editar archivo, Escribir archivo y Ejecutar comando bash.");
    expect(r.render(waiting, "en")).toBe("Waiting for Edit file, Write file, and Run bash command.");
  });

  it("testUS1_6_defaultLanguageIsTheAppsInterface", () => {
    const t = text("permission_write_file", undefined, "Write file");
    expect(engineText(t, "es")).toBe(renderer.render(t, "es"));
    expect(engineText(t, "en")).toBe("Write file");
  });

  it("testEngineTextDisplayIsTheDefaultRender", () => {
    const known = text("agent_server_exited", { agent: str("Claude"), exit_code: int(1) });
    const unknown = text("from_a_newer_engine", undefined, "New");
    expect(engineText(known, "es")).toBe(renderer.render(known, "es"));
    expect(engineText(unknown, "es")).toBe("New");
  });

  it("testUS2_2_missingOrMistypedArgumentGivesText", () => {
    const missing = text("agent_server_exited", { agent: str("Claude") }, "fallback missing");
    const mistyped = text("agent_server_exited", { agent: str("Claude"), exit_code: str("137") }, "fallback mistyped");
    const noArgs = text("agent_server_exited", undefined, "fallback none");
    for (const language of ["es", "en"] as const) {
      expect(renderer.render(missing, language)).toBe("fallback missing");
      expect(renderer.render(mistyped, language)).toBe("fallback mistyped");
      expect(renderer.render(noArgs, language)).toBe("fallback none");
    }
    const nestedNotAMap = text("plan_stop_cut_off", { reason: str("x") }, "fb");
    expect(renderer.render(nestedNotAMap, "es")).toBe("fb");
  });

  it("testUS2_3_extraArgumentIsIgnored", () => {
    const t = text("agent_server_exited", { agent: str("Claude"), exit_code: int(2), signal: str("KILL") });
    expect(renderer.render(t, "es")).toBe("El servidor de Claude terminó (estado de salida 2)");
  });

  it("testUS2_4_unknownNestedShowsItsText", () => {
    const t = text("plan_stop_cut_off", {
      reason: value(text("plan_step_from_the_future", undefined, "Review")),
    });
    expect(renderer.render(t, "es")).toBe("Su agente se interrumpió dos veces sin terminar el paso. La última vez: Review");
  });

  it("testUS2_5_valuesAreNotReadAgainAsPlaceholders", () => {
    const t = text("agent_not_found", { agent: str("{command}"), command: str("{agent} }{") });
    expect(renderer.render(t, "en")).toBe("{command}'s {agent} }{ command was not found");
    expect(renderer.render(t, "es")).toBe("No se encontró el comando {agent} }{ de {command}");
  });

  it("testUnknownCodeGivesTextInBothLanguages", () => {
    const t = text("update_error_from_a_newer_engine", { version: str("9.1.0") }, "Update 9.1.0 failed");
    expect(renderer.render(t, "es")).toBe("Update 9.1.0 failed");
    expect(renderer.render(t, "en")).toBe("Update 9.1.0 failed");
  });

  // --- Edge cases

  it("testDeepNestingStopsAtTheLimit", () => {
    const r = injected();
    let t = text("permission_write_file", undefined, "Write file");
    const levels = 12;
    for (let i = levels - 1; i >= 0; i--) t = text("test_wrap", { inner: value(t) }, `L${i}`);
    const depth = EngineTextRenderer.maxDepth + 1;
    expect(r.render(t, "es")).toBe("<".repeat(depth) + `L${depth}` + ">".repeat(depth));
  });

  it("testLongListsStopAtTheLimit", () => {
    const r = injected();
    const item = text("permission_write_file", undefined, "Write file");
    const atLimit = text("test_waiting", { items: textListValue(Array.from({ length: EngineTextRenderer.maxListItems }, () => item)) }, "too many");
    const over = text("test_waiting", { items: textListValue(Array.from({ length: EngineTextRenderer.maxListItems + 1 }, () => item)) }, "too many");
    expect(r.render(atLimit, "es").startsWith("Esperando Escribir archivo, Escribir archivo")).toBe(true);
    expect(r.render(over, "es")).toBe("too many");
    const empty = text("test_waiting", { items: KoeValue.arr([]) }, "none");
    expect(r.render(empty, "en")).not.toContain("{");
    const notTexts = text("test_waiting", { items: KoeValue.arr([str("a")]) }, "not texts");
    expect(r.render(notTexts, "en")).toBe("not texts");
  });

  it("testExtremeDurations", () => {
    const timeout = (ms: KoeValue): Text => text("agent_start_timeout", { agent: str("A"), timeout: ms, error: str("e") }, "the text");
    const twoDaysThreeHoursFourMinutes = 183_840_000;
    const samples = [0, 1, 250, 999, 1_000, 59_999, 3_600_000, twoDaysThreeHoursFourMinutes, 2_147_483_647];
    for (const language of ["es", "en"] as const) {
      for (const ms of samples) {
        const formatted = EngineTextRenderer.duration(ms, language);
        expect(formatted, `${ms} in ${language}`).not.toBe("");
        const out = renderer.render(timeout(int(ms)), language);
        expect(out, `${ms} in ${language}`).toContain(formatted);
        expect(out).not.toBe("the text");
      }
      expect(EngineTextRenderer.duration(250, language)).toContain("250");
      expect(digits(EngineTextRenderer.duration(twoDaysThreeHoursFourMinutes, language)), "at most the two largest units").toBe("23");
      expect(renderer.render(timeout(int(-1)), language)).toBe("the text");
      expect(renderer.render(timeout(str("30s")), language)).toBe("the text");
    }
  });

  it("testTimesOutOfRangeGiveText", () => {
    const r = injected();
    for (const ms of [int(-1), int(EngineTextRenderer.maxTimeMs + 1), int(9_223_372_036_854_775_807n), int(18_446_744_073_709_551_615n)]) {
      expect(r.render(text("test_since", { since: ms }, "the text"), "es")).toBe("the text");
    }
    expect(r.render(text("test_since", { since: int(0) }, "the text"), "es")).not.toBe("the text");
    expect(r.render(text("test_since", { since: int(EngineTextRenderer.maxTimeMs) }, "the text"), "en")).not.toBe("the text");
  });

  it("testRepeatedArgumentFilledEverywhere", () => {
    const r = injected();
    const t = text("test_twice", { x: str("hola") });
    expect(r.render(t, "es")).toBe("hola y otra vez hola");
    expect(r.render(t, "en")).toBe("hola and again hola");
  });

  it("testCodesWithoutArgumentsAndTemplatesThatAreOneArgument", () => {
    expect(renderer.render(text("permission_write_file", undefined, "Write file"), "es")).toBe("Escribir archivo");
    expect(renderer.render(text("permission_write_file", undefined, "Write file"), "en")).toBe("Write file");
    const error = text("agent_error", { message: str("boom {x}") }, "boom {x}");
    expect(renderer.render(error, "es")).toBe("boom {x}");
    expect(renderer.render(error, "en")).toBe("boom {x}");
    const empty = text("agent_error", { message: str("") }, "the text");
    expect(renderer.render(empty, "es"), "never an empty string when text is not").toBe("the text");
  });

  it("testMissingOrMalformedSpanishAtRunTimeGivesText", () => {
    const t = text("permission_write_file", undefined, "Write file");
    const withSpanish = (spanishTemplates: Map<string, string>) => new EngineTextRenderer({ ...GENERATED_ENGINE_TEXTS, spanishTemplates });
    expect(withSpanish(new Map()).render(t, "es")).toBe("Write file");
    expect(withSpanish(new Map([["permission_write_file", "Escribir archivo {"]])).render(t, "es")).toBe("Write file");
    expect(withSpanish(new Map([["permission_write_file", "Escribir archivo {other}"]])).render(t, "es")).toBe("Write file");
    expect(withSpanish(new Map()).render(t, "en")).toBe("Write file");
  });

  it("testTemplateParser", () => {
    expect(EngineTextRenderer.placeholders("{a} y {b_2} y {a}")).toEqual(["a", "b_2", "a"]);
    expect(EngineTextRenderer.placeholders("sin nada")).toEqual([]);
    for (const bad of ["{a", "a}", "{}", "{A}", "{a b}", "{{a}}", "{a-b}"]) {
      expect(EngineTextRenderer.placeholders(bad), bad).toBeUndefined();
    }
  });
});
