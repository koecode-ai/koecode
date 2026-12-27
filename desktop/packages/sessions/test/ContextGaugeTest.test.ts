/*
 * The context gauge and the usage detail (usage.ts), by the rules every client follows: a gauge only when the agent
 * tells the share of its auto-compact window (`compactionWindowUsedPercent`), never one worked out from the tokens
 * or a window; the percent shown as told, the bar's fill clamped to 0…1, no zones; the panel's rows give the context's
 * count only, and the auto-compact window's row and note only with the percent.
 */
import { createTexts } from "@koe/texts";
import type { SessionUsage } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { compactionNote, contextGauge, contextGaugeHelp, contextGaugeText, percentText, tokenRows } from "../src/index";

const es = createTexts("es").t;
const en = createTexts("en").t;

describe("the context gauge", () => {
  it("only with the agent's percent: none from the tokens alone, nor before any usage", () => {
    expect(contextGauge(undefined)).toBeNull();
    expect(contextGauge({})).toBeNull();
    expect(contextGauge({ contextTokens: 50_600 })).toBeNull();
    expect(contextGauge({ inputTokens: 1_000, outputTokens: 200, contextTokens: 9_000, model: "gpt-5-codex" })).toBeNull();
    expect(contextGauge({ contextTokens: 50_600, compactionWindowUsedPercent: 13 })).toEqual({ percent: 13, fraction: 0.13 });
  });

  it("the percent as told, the fill clamped to 0…1", () => {
    expect(contextGauge({ compactionWindowUsedPercent: 0 })).toEqual({ percent: 0, fraction: 0 });
    expect(contextGauge({ compactionWindowUsedPercent: 100 })).toEqual({ percent: 100, fraction: 1 });
    expect(contextGauge({ compactionWindowUsedPercent: 104 })).toEqual({ percent: 104, fraction: 1 });
    expect(contextGauge({ compactionWindowUsedPercent: -3 })).toEqual({ percent: -3, fraction: 0 });
    expect(contextGauge({ compactionWindowUsedPercent: Number.NaN })).toBeNull();
    const over = contextGauge({ compactionWindowUsedPercent: 104 })!;
    expect(contextGaugeText(over, "en")).toBe("104%");
  });

  it("its text and its help are the percent, localized, with no zone", () => {
    const gauge = contextGauge({ compactionWindowUsedPercent: 13 })!;
    expect(percentText(13, "en")).toBe("13%");
    expect(percentText(13, "es")).toBe(new Intl.NumberFormat("es", { style: "percent" }).format(0.13));
    expect(contextGaugeText(gauge, "en")).toBe("13%");
    expect(contextGaugeText(gauge, "es")).toBe(percentText(13, "es"));
    expect(contextGaugeHelp(gauge, en, "en")).toBe("13% of the auto-compact window");
    expect(contextGaugeHelp(gauge, es, "es")).toBe(`${percentText(13, "es")} de la ventana de compactación`);
  });
});

describe("the usage panel's token rows", () => {
  it("the context is its token count only, never «of» a window", () => {
    const rows = tokenRows({ contextTokens: 120_000 }, es, "es");
    expect(rows).toEqual([{ kind: "context", label: es("usage_context"), value: "120.0K" }]);
    expect(rows.map((row) => row.value).join(" ")).not.toContain("200");
    expect(rows.map((row) => row.value).join(" ")).not.toContain("60");
    expect(compactionNote({ contextTokens: 120_000 }, es)).toBeNull();
  });

  it("the auto-compact window's row and its note only with the percent, after the context", () => {
    const claude: SessionUsage = { inputTokens: 184_250, outputTokens: 12_480, contextTokens: 50_600, compactionWindowUsedPercent: 13, model: "opus" };
    expect(tokenRows(claude, en, "en").map((row) => [row.label, row.value])).toEqual([
      ["Input", "184.3K"],
      ["Output", "12.5K"],
      ["Context", "50.6K"],
      ["Auto-compact window", "13% used"],
    ]);
    expect(tokenRows(claude, es, "es").at(-1)!.value).toBe(`${percentText(13, "es")} usado`);
    expect(compactionNote(claude, es)).toBe("El agente compacta antes del 100 %, y también cuando la sesión lleva un rato parada.");

    const codex: SessionUsage = { inputTokens: 184_250, outputTokens: 12_480, contextTokens: 50_600, model: "gpt-5-codex" };
    expect(tokenRows(codex, en, "en").map((row) => row.kind)).toEqual(["input", "output", "context"]);
    expect(compactionNote(codex, en)).toBeNull();
  });
});
