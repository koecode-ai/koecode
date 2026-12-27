/*
 * When the engine of this computer is older than the one the app carries: the Mac's `EngineVersions.isEngine`.
 */
import { describe, expect, it } from "vitest";
import { isEngineOlderThan } from "../src/index";

describe("isEngineOlderThan", () => {
  it("orders plain dotted versions by their numbers, with or without a v", () => {
    expect(isEngineOlderThan("1.2.0", "1.3.0")).toBe(true);
    expect(isEngineOlderThan("v1.2.9", "1.10.0")).toBe(true);
    expect(isEngineOlderThan("1.3", "1.3.0")).toBe(false);
    expect(isEngineOlderThan("1.3.1", "1.3.0")).toBe(false);
    expect(isEngineOlderThan("2.0.0", "1.9.9")).toBe(false);
  });

  it("is never older when equal", () => {
    expect(isEngineOlderThan("1.3.0", "1.3.0")).toBe(false);
    expect(isEngineOlderThan(" dev ", "dev")).toBe(false);
  });

  it("is older when the two differ and either does not order (dev, a git describe suffix)", () => {
    expect(isEngineOlderThan("dev", "1.3.0")).toBe(true);
    expect(isEngineOlderThan("1.3.0", "1.3.0-4-gabc")).toBe(true);
    expect(isEngineOlderThan("1..3", "1.3")).toBe(true);
  });
});
