// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
/*
 * The space between the projects of the active list (a component test cannot lay it out, so its style sheets are read).
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, it } from "vitest";

const css = (path: string): string => readFileSync(resolve(import.meta.dirname, path), "utf8");

/** The `margin-top` of the rule of `selector` of `sheet`. */
function marginTop(sheet: string, selector: string): string | undefined {
  const line = sheet.split("\n").find((each) => each.startsWith(`${selector} {`));
  return line === undefined ? undefined : /margin-top:\s*([^;}]+)/u.exec(line)?.[1]?.trim();
}

it("sets the active list's projects as close as two rows of a list", () => {
  const rows = marginTop(css("../../shell/src/styles.css"), ".koe-session-item + .koe-session-item");
  expect(rows).toBeDefined();
  const active = '.koe-session-group[data-list="active"]';
  expect(marginTop(css("../src/sidebar/sidebar.css"), `${active} + ${active}`)).toBe(rows);
});
