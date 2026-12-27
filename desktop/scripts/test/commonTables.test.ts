/*
 * The quick check runs the tests of every table of assets/ that several apps follow (COMMON_TABLES in check.sh), and
 * the workflow runs when one changes: a table the desktop starts to read must be in both.
 */
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { DESKTOP_ROOT } from "../check-plugins.ts";

const read = (...path: string[]) => readFileSync(join(DESKTOP_ROOT, ...path), "utf8");
const check = read("scripts", "check.sh");
const tables = /^COMMON_TABLES=\((.*)\)$/m.exec(check)![1]!.split(" ");

/** The folders of assets/ whose cases the sources under `folder` read from disk. */
function tablesReadIn(folder: string): string[] {
  return readdirSync(join(DESKTOP_ROOT, folder), { recursive: true, encoding: "utf8" })
    .filter((path) => /\.(tsx?|rs)$/.test(path) && !/(^|[\\/])(node_modules|target)([\\/]|$)/.test(path))
    .flatMap((path) => [...read(folder, path).matchAll(/\.\.\/assets\/([a-z-]+)\/(?:[a-z-]*cases|[a-z-]*table)[a-z-]*\.json/g)].map((match) => match[1]!));
}

describe("the common tables", () => {
  it("are all known to the quick check, by a step of their own or among the common ones, each with its tests", () => {
    const readHere = new Set([...tablesReadIn("packages"), ...tablesReadIn("crates")]);
    expect(readHere.size).toBeGreaterThan(4);
    for (const table of readHere) if (!check.includes(`assets/${table}/*`)) expect(tables, `assets/${table}`).toContain(table);
    const branches = check.slice(check.indexOf("table_tests() {"), check.indexOf("step_table() {"));
    for (const table of tables) expect(branches).toMatch(new RegExp(`^\\t${table}\\)`, "m"));
  });

  it("start the workflow when they change", () => {
    const workflow = read("..", ".github", "workflows", "desktop.yml");
    for (const table of tables) expect(workflow.split(`"assets/${table}/**"`), table).toHaveLength(3);
  });
});
