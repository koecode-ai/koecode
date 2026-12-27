import { createTexts } from "@koe/texts";
import { describe, expect, it } from "vitest";
import { effortName, isModelAlias, modelName, modelSelectOptions } from "../src/index";

const t = createTexts("es").t;
const MODELS = [
  { value: "opus", displayName: "Opus" },
  { value: "sonnet", displayName: "Sonnet" },
  { value: "claude-opus-4-1-20250805", displayName: "Opus 4.1" },
  { value: "claude-3-5-haiku-20241022", displayName: "Haiku 3.5" },
];
const FIRST = { value: "", label: "El del agente" };

describe("the model pickers", () => {
  it("tell an alias from a pinned version, and name each by its value", () => {
    expect(MODELS.map(isModelAlias)).toEqual([true, true, false, false]);
    expect(modelName(MODELS, "opus")).toBe("Opus");
    expect(modelName(MODELS, "claude-old-1")).toBe("claude-old-1");
  });

  it("list the aliases first and the pinned versions behind «Otras versiones…»", () => {
    expect(modelSelectOptions(MODELS, FIRST, "", false, t).map((o) => o.label)).toEqual(["El del agente", "Opus", "Sonnet", "Otras versiones…"]);
    expect(modelSelectOptions(MODELS, FIRST, "", true, t).map((o) => o.label)).toEqual(["El del agente", "Opus", "Sonnet", "Opus 4.1", "Haiku 3.5"]);
    // A pinned version chosen shows them all; one the agent no longer lists stays, by its value.
    expect(modelSelectOptions(MODELS, FIRST, "claude-opus-4-1-20250805", false, t).map((o) => o.label)).toContain("Opus 4.1");
    expect(modelSelectOptions(MODELS, FIRST, "gone", false, t).map((o) => o.value)).toContain("gone");
  });

  it("name the effort levels in the app's language", () => {
    expect(["low", "medium", "high", "xhigh", "max"].map((v) => effortName(v, undefined, t))).toEqual(["Baja", "Media", "Alta", "Muy alta", "Máxima"]);
    expect(effortName("turbo", "Turbo", t)).toBe("Turbo");
  });
});
