/*
 * The sidebar's foot as tall as the Mac's (a component test cannot lay it out, so its style sheets are read): Koe's
 * band 6 + 16 + 1 + 12 + 6 = 41 (apple/Shared/Views/SessionRowView.swift), its devices row and «Configuración»
 * 8 + 16 + 8 = 32 (DeviceConnectionIndicator.swift, SidebarBottomView.swift); and the computer under «Koe»
 * whole, its left edge not cut by the subtitle.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const css = (path: string): string => readFileSync(resolve(import.meta.dirname, path), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
const tokens = css("../../shell/src/theme/tokens.css");
const koe = css("../src/koe/koe.css");
const devices = css("../../engines/src/devices/devices.css");
const shell = css("../../shell/src/styles.css");

/** The value of `property` in the rule of `selector` of `sheet` (the rule written on one line, as these sheets do). */
function declared(sheet: string, selector: string, property: string): string | undefined {
  const line = sheet.split("\n").find((each) => each.startsWith(`${selector} {`));
  return line === undefined ? undefined : new RegExp(`(?:^|[;{ ])${property}:\\s*([^;}]+)`, "u").exec(line.slice(selector.length))?.[1]?.trim();
}

/** A `--koe-…` length of the tokens, in px. */
function px(token: string): number {
  const value = new RegExp(`${token}:\\s*(\\d+)px;`, "u").exec(tokens)?.[1];
  if (value === undefined) throw new Error(`no ${token} in px`);
  return Number(value);
}

describe("the sidebar's foot, as the Mac's", () => {
  it("has the Mac's one-line leading: 16 for .body, 12 for .caption2", () => {
    expect(px("--koe-line-body")).toBe(16);
    expect(px("--koe-line-caption")).toBe(12);
  });

  it("makes Koe's band 41 tall: 6 above and below, «Koe» 16, 1 apart, the engine 12", () => {
    expect(declared(koe, ".koe-band.koe-ui-list-row", "padding")).toBe("var(--koe-space-3) var(--koe-sidebar-row-button-inset) var(--koe-space-3) var(--koe-space-6)");
    expect(declared(koe, ".koe-band.koe-ui-list-row", "line-height")).toBe("var(--koe-line-body)");
    expect(declared(koe, ".koe-band > .koe-ui-list-row-text", "gap")).toBe("1px");
    expect(declared(koe, ".koe-band .koe-ui-list-row-subtitle", "line-height")).toBe("var(--koe-line-caption)");
    // A block, so the line is the subtitle's 12 and not taller by an inline box's baseline.
    expect(declared(koe, ".koe-band-engine", "display")).toBe("flex");
    expect(6 + px("--koe-line-body") + 1 + px("--koe-line-caption") + 6).toBe(41);
  });

  it("makes the devices row and «Configuración» 32 tall: 8 above and below a 16 line", () => {
    for (const [sheet, selector] of [
      [devices, ".koe-device-indicator"],
      [shell, ".koe-sidebar-settings"],
    ] as const) {
      expect(declared(sheet, selector, "padding"), selector).toBe("var(--koe-space-4) var(--koe-space-6)");
      expect(declared(sheet, selector, "line-height"), selector).toBe("var(--koe-line-body)");
    }
  });

  it("does not cut the computer under «Koe»: the engine's line cuts its own name, the subtitle does not clip", () => {
    // The icon's stroke reaches just past its box (Icon.tsx), at the subtitle's left edge.
    expect(declared(koe, ".koe-band .koe-ui-list-row-subtitle:has(> .koe-band-engine)", "overflow")).toBe("visible");
    expect(declared(koe, ".koe-band-engine", "max-width")).toBe("100%");
    expect(declared(koe, ".koe-band-engine-name", "overflow")).toBe("hidden");
    expect(declared(koe, ".koe-band-engine-name", "text-overflow")).toBe("ellipsis");
  });
});
