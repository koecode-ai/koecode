/* Which refusals of an answer there is nothing to tell of, and the generic line of these screens. */
import { CallError } from "@koe/koewire-client";
import { ActionResult } from "@koe/state";
import { createTexts } from "@koe/texts";
import { describe, expect, it } from "vitest";
import { actionProblemText, isAlreadyAnswered } from "../src/actionProblem";

const refused = (code: "conflict" | "internal") => ActionResult.failed(CallError.remote("permission.answer", { code, message: "boom" }));

describe("ActionProblemTest", () => {
  it("says nothing of what was done, and «no se pudo» of a refusal without a reason", () => {
    const texts = createTexts("es");
    expect(actionProblemText(texts, ActionResult.done(undefined))).toBeNull();
    expect(actionProblemText(texts, refused("conflict"))).toBe(texts.t("session_action_failed"));
  });

  it("a prompt no longer open is not a problem to tell", () => {
    expect(isAlreadyAnswered(refused("conflict"))).toBe(true);
    expect(isAlreadyAnswered(refused("internal"))).toBe(false);
    expect(isAlreadyAnswered(ActionResult.notConnected)).toBe(false);
  });
});
