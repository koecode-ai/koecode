/* Why an action was not done: how it ended, and the engine's code and reason when it refused it. */
import { CallError } from "@koe/koewire-client";
import { describe, expect, it } from "vitest";
import { ActionResult, actionProblem } from "../src/index";

const METHOD = "permission.answer";
const detail = { code: "device_not_found", args: new Map(), text: "Device pixel not found" };

describe("actionProblem", () => {
  it("done is no problem; what may not be called, or an engine away, is said as such", () => {
    expect(actionProblem(ActionResult.done(undefined))).toBeNull();
    expect(actionProblem(ActionResult.unavailable)).toEqual({ kind: "unavailable" });
    expect(actionProblem(ActionResult.notConnected)).toEqual({ kind: "not_connected" });
  });

  it("a refusal keeps its code and its reason; no answer has neither", () => {
    expect(actionProblem(ActionResult.failed(CallError.remote(METHOD, { code: "invalid_params", message: "x", detail })))).toEqual({ kind: "failed", code: "invalid_params", detail });
    expect(actionProblem(ActionResult.failed(CallError.remote(METHOD, { code: "internal", message: "boom" })))).toEqual({ kind: "failed", code: "internal" });
    expect(actionProblem(ActionResult.failed(CallError.timeout(METHOD, 1_000)))).toEqual({ kind: "failed" });
    expect(actionProblem(ActionResult.failed(CallError.disconnected(METHOD, null, true)))).toEqual({ kind: "failed" });
  });
});
