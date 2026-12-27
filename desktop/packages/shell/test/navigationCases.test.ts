/*
 * The common rule of the navigation stack, on the desktop's: every row for wide screens of assets/navigation/cases.json,
 * read in place, on the operations of `Navigation`. The number of rows is pinned, as in every app that reads the table.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { sessionRef } from "@koe/state";
import { describe, expect, it } from "vitest";
import { FeatureStores, MemoryFiles, Navigation, type NavigationState, SETTINGS_CATEGORIES, SHELL_STORE_ID, type SettingsCategory, type SettingsEntry } from "../src/index";

interface Entry {
  readonly kind: "home" | "koe" | "session" | "root" | "section" | "engine" | "agent" | "license";
  readonly id?: string;
}

interface Case {
  readonly name: string;
  readonly layout: "wide" | "phone";
  readonly before: readonly Entry[];
  readonly lastSection?: string;
  readonly op: "open" | "section" | "push" | "back" | "up" | "select";
  readonly arg?: Entry;
  readonly after: readonly Entry[];
  readonly lastSectionAfter?: string;
}

const CASES = (JSON.parse(readFileSync(resolve(import.meta.dirname, "../../../../assets/navigation/cases.json"), "utf8")) as { cases: readonly Case[] }).cases;
const WIDE = CASES.filter((row) => row.layout === "wide");

/** The table's label of a section as the desktop's category. */
function category(label: string): SettingsCategory {
  const id = label === "agents" ? "agent" : (label as SettingsCategory);
  if (!SETTINGS_CATEGORIES.includes(id)) throw new Error(`the desktop has no section «${label}»`);
  return id;
}

/** The session at the base: Koe's is one more session of the desktop. */
function base(entry: Entry | undefined) {
  switch (entry?.kind) {
    case "home":
      return null;
    case "koe":
      return sessionRef("own", "koe");
    case "session":
      return sessionRef("own", entry.id ?? "");
    default:
      throw new Error(`not a base: ${JSON.stringify(entry)}`);
  }
}

function settingsEntry(entry: Entry | undefined): SettingsEntry {
  const id = entry?.id ?? "";
  switch (entry?.kind) {
    case "section":
      return { kind: "section", id: category(id) };
    case "engine":
    case "agent":
    case "license":
      return { kind: entry.kind, id };
    default:
      throw new Error(`not an entry of Settings: ${JSON.stringify(entry)}`);
  }
}

function run(navigation: Navigation, row: Case): void {
  switch (row.op) {
    case "open":
      return navigation.openSettings();
    case "section":
      return navigation.showSection(category(row.arg?.id ?? ""));
    case "push":
      return navigation.push(settingsEntry(row.arg));
    case "back":
      return navigation.back();
    case "up":
      return navigation.up(settingsEntry(row.arg));
    case "select":
      return navigation.select(base(row.arg));
  }
}

const stackOf = (state: NavigationState) => ({ base: state.selected, settings: state.settings });
const expected = (entries: readonly Entry[]) => ({ base: base(entries[0]), settings: entries.slice(1).map(settingsEntry) });

/** A navigation with the row's stack, reached by its own operations. */
async function before(row: Case): Promise<Navigation> {
  const navigation = new Navigation((await FeatureStores.open(new MemoryFiles(), [SHELL_STORE_ID])).store(SHELL_STORE_ID));
  if (row.lastSection !== undefined) navigation.showSection(category(row.lastSection));
  navigation.select(base(row.before[0]));
  for (const entry of row.before.slice(1)) navigation.push(settingsEntry(entry));
  expect(stackOf(navigation.state.value), "the stack before").toEqual(expected(row.before));
  return navigation;
}

describe("the common table of the navigation stack (assets/navigation/cases.json)", () => {
  it("has the rows every app reads: 23 for wide screens, 13 for phones", () => {
    expect([CASES.length, WIDE.length, CASES.filter((row) => row.layout === "phone").length]).toEqual([36, 23, 13]);
  });

  it.each(WIDE.map((row) => [row.name, row] as const))("%s", async (_, row) => {
    const navigation = await before(row);
    const seen = navigation.state.value.lastSection;
    run(navigation, row);
    expect(stackOf(navigation.state.value)).toEqual(expected(row.after));
    expect(navigation.state.value.lastSection).toBe(row.lastSectionAfter === undefined ? seen : category(row.lastSectionAfter));
  });
});
