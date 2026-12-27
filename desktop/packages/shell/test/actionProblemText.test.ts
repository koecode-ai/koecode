/* The line of an action that was not done, in both languages: the engine's reason first, then what the screen says. */
import { createTexts } from "@koe/texts";
import { describe, expect, it } from "vitest";
import { type ProblemTexts, actionProblemText, textOf } from "../src/index";

const SAY: ProblemTexts = { failed: "organization_action_failed", refusals: { conflict: "organization_error_conflict" } };

describe.each(["en", "es"] as const)("actionProblemText in %s", (language) => {
  const texts = createTexts(language);

  it("shows the engine's reason in the app's language, whatever the code", () => {
    const shown = actionProblemText(texts, { kind: "failed", code: "conflict", detail: textOf("device_not_found", { device: "pixel" }, "raw") }, SAY);
    expect(shown).toContain("pixel");
    expect(shown).not.toBe("raw");
  });

  it("shows the engine's own text for a reason this app does not know, and never an empty line", () => {
    expect(actionProblemText(texts, { kind: "failed", detail: textOf("from_the_future", {}, "Something new") }, SAY)).toBe("Something new");
    expect(actionProblemText(texts, { kind: "failed", detail: textOf("from_the_future", {}, " ") }, SAY)).toBe(texts.t("organization_action_failed"));
  });

  it("without a reason, the code's text of the screen or its generic one", () => {
    expect(actionProblemText(texts, { kind: "failed", code: "conflict" }, SAY)).toBe(texts.t("organization_error_conflict"));
    expect(actionProblemText(texts, { kind: "failed", code: "internal" }, SAY)).toBe(texts.t("organization_action_failed"));
    expect(actionProblemText(texts, { kind: "failed" }, SAY)).toBe(texts.t("organization_action_failed"));
    expect(actionProblemText(texts, { kind: "unavailable" }, SAY)).toBe(texts.t("organization_action_unavailable"));
    expect(actionProblemText(texts, { kind: "not_connected" }, SAY)).toBe(texts.t("engine_action_not_connected"));
  });
});
