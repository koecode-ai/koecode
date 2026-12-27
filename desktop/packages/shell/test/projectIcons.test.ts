/*
 * The icons a project may choose (`PROJECT_ICONS`) are their one source's (../assets/project-icons/icons.json), which
 * the engine and the Mac read too, in its order; their names are its names in both languages. The drawings are this
 * app's own art: every icon of the source has one.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { PROJECT_ICONS, PROJECT_SYMBOLS, projectIconName } from "../src/index";

const REPO = resolve(import.meta.dirname, "../../../..");

type SourceIcon = { name: string; symbol: string; en: string; es: string };

/** The source as it is on disk. */
function source(): SourceIcon[] {
  return JSON.parse(readFileSync(resolve(REPO, "assets/project-icons/icons.json"), "utf8")) as SourceIcon[];
}

describe("PROJECT_ICONS", () => {
  it("are the common source's icons, in its order", () => {
    const icons = source();
    expect(icons.length).toBeGreaterThan(10);
    expect(PROJECT_ICONS).toEqual(icons.map(({ name, symbol }) => ({ name, symbol })));
  });

  it("each one is drawn", () => {
    for (const { symbol } of PROJECT_ICONS) expect(PROJECT_SYMBOLS[symbol], symbol).toBeDefined();
  });

  it("each one is named with the source's name in English and in Spanish", () => {
    for (const icon of source()) {
      expect(projectIconName(icon.name, "en")).toBe(icon.en);
      expect(projectIconName(icon.name, "es")).toBe(icon.es);
    }
  });

  it("an unknown icon is named by its name", () => {
    expect(projectIconName("no-such-icon", "es")).toBe("no-such-icon");
  });
});
