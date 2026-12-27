import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import {
  decodePng,
  encodeIco,
  encodePng,
  expected,
  ICONS_DIR,
  type Image,
  LINUX_FILES,
  LINUX_SHAPE,
  MAC_CORNER_RADIUS,
  marginAt,
  radiusAt,
  readIcns,
  readIco,
  staleness,
  WINDOWS_SHAPE,
  WINDOWS_SIZES,
} from "../app-icons.ts";

const desktop = fileURLToPath(new URL("../..", import.meta.url));
const committed = (file: string) => readFileSync(join(desktop, ICONS_DIR, file));

const alpha = (image: Image, x: number, y: number) => image.rgba[(y * image.width + x) * 4 + 3];

/** The rows and columns that hold a pixel more than half opaque. */
function opaqueBox(image: Image): { left: number; top: number; right: number; bottom: number } {
  let [left, top, right, bottom] = [image.width, image.height, -1, -1];
  for (let y = 0; y < image.height; y++) {
    for (let x = 0; x < image.width; x++) {
      if (alpha(image, x, y) < 128) continue;
      left = Math.min(left, x);
      right = Math.max(right, x);
      top = Math.min(top, y);
      bottom = Math.max(bottom, y);
    }
  }
  return { left, top, right, bottom };
}

/** A rounded square with its margin: transparent corners and margin, opaque from the margin in, rounded corners. */
function expectShape(image: Image, size: number, margin: number, radius: number) {
  const name = `${size} px`;
  expect([image.width, image.height], name).toEqual([size, size]);
  const last = size - 1;
  for (const [x, y] of [[0, 0], [last, 0], [0, last], [last, last]]) expect(alpha(image, x, y), `${name}: corner ${x},${y}`).toBe(0);
  expect(opaqueBox(image), name).toEqual({ left: margin, top: margin, right: last - margin, bottom: last - margin });
  const mid = size >> 1;
  expect(alpha(image, mid, mid), `${name}: centre`).toBe(255);
  expect(alpha(image, margin, mid), `${name}: the shape's edge`).toBe(255);
  // The Mac's corners (22.5 % of the side, at least 3 px): the shape's corner pixel is all but transparent, and with a
  // radius of 6 px or more (from 32 px on) so is the next one along the diagonal.
  expect(alpha(image, margin, margin), `${name}: the shape's corner`).toBeLessThan(32);
  if (radius >= 6) expect(alpha(image, margin + 1, margin + 1), `${name}: inside the shape's corner`).toBeLessThan(128);
}

/** The share of the square (side n at margin m) its rounded corners leave transparent. */
function cutShare(image: Image, margin: number): number {
  const n = image.width - 2 * margin;
  let opaque = 0;
  for (let y = margin; y < margin + n; y++) for (let x = margin; x < margin + n; x++) opaque += alpha(image, x, y) / 255;
  return 1 - opaque / (n * n);
}

describe("the desktop app's icon (scripts/app-icons.ts)", () => {
  it("the committed icons are what the Mac's icon gives now", () => {
    for (const want of expected(desktop)) expect(staleness(want, committed(want.file)), want.file).toBeNull();
  });

  it("Linux: hicolor's sizes, in GNOME's square with its transparent margin (12 of 128 px), rounded", () => {
    for (const [file, size] of LINUX_FILES) {
      const margin = marginAt(LINUX_SHAPE, size);
      expect(margin).toBe((size * 12) / 128);
      expectShape(decodePng(committed(file), file), size, margin, radiusAt(LINUX_SHAPE, size));
    }
  });

  it("Windows: icon.ico has every size Windows 11 asks for, each in its square (3 of 48 px of margin), rounded", () => {
    const entries = readIco(committed("icon.ico"));
    expect(entries.map((e) => e.size)).toEqual([16, 20, 24, 32, 40, 48, 64, 256]);
    expect(WINDOWS_SIZES).toEqual([16, 20, 24, 32, 40, 48, 64, 256]);
    for (const entry of entries) {
      const margin = marginAt(WINDOWS_SHAPE, entry.size);
      expect(margin).toBe(Math.floor((entry.size * 3) / 48));
      expectShape(decodePng(entry.data, `icon.ico ${entry.size}`), entry.size, margin, radiusAt(WINDOWS_SHAPE, entry.size));
    }
  });

  it("Linux and Windows: the Mac's corners, the same share of the square cut as in the Mac's icon set", () => {
    const mac = decodePng(readIcns(committed("icon.icns")).find((e) => e.type === "ic10")!.data, "ic10");
    const macShare = cutShare(mac, 100);
    // A circle's corners of radius 22.5 % of the side: (4 - π) · 0.225² ≈ 4.35 %.
    expect(macShare).toBeCloseTo((4 - Math.PI) * MAC_CORNER_RADIUS ** 2, 3);
    const linux = decodePng(committed("icon.png"), "icon.png");
    const windows = decodePng(readIco(committed("icon.ico")).find((e) => e.size === 256)!.data, "icon.ico 256");
    for (const [name, image, shape] of [["Linux 512", linux, LINUX_SHAPE], ["Windows 256", windows, WINDOWS_SHAPE]] as const) {
      expect(shape.radius, name).toBe(MAC_CORNER_RADIUS);
      expect(Math.abs(cutShare(image, marginAt(shape, image.width)) / macShare - 1), name).toBeLessThan(0.05);
    }
  });

  it("the radius is in whole pixels and never under 3, so that the corners read at 16 px", () => {
    for (const size of WINDOWS_SIZES) expect(radiusAt(WINDOWS_SHAPE, size), `${size} px`).toBeGreaterThanOrEqual(3);
    for (const [, size] of LINUX_FILES) expect(Number.isInteger(radiusAt(LINUX_SHAPE, size))).toBe(true);
    expect(radiusAt(WINDOWS_SHAPE, 16)).toBe(3); // 14 px square
    expect(radiusAt(LINUX_SHAPE, 512)).toBe(94); // 416 px square
  });

  it("macOS: icon.icns is the Mac's icon set, the template's 824 px squircle in 1024", () => {
    const entries = readIcns(committed("icon.icns"));
    expect(entries.map((e) => e.type).sort()).toEqual(["ic07", "ic08", "ic09", "ic10", "ic11", "ic12", "ic13", "ic14", "icp4", "icp5"]);
    const large = decodePng(entries.find((e) => e.type === "ic10")!.data, "ic10");
    expect(large.width).toBe(1024);
    expect(opaqueBox(large)).toEqual({ left: 100, top: 100, right: 923, bottom: 923 });
    expect(alpha(large, 0, 0)).toBe(0);
  });

  it("a stale icon is named: other pixels, or an .ico without a size", () => {
    const [png, , , , ico] = expected(desktop);
    if (png.kind !== "png" || ico.kind !== "ico") throw new Error("unexpected order");
    const opaque: Image = { ...png.image, rgba: png.image.rgba.map((v, i) => (i % 4 === 3 ? 255 : v)) };
    expect(staleness(png, encodePng(opaque))).toBe("its pixels are not the source's");
    expect(staleness(png, undefined)).toBe("missing");
    const without20 = encodeIco(ico.images.filter((i) => i.width !== 20).map((i) => ({ size: i.width, png: encodePng(i) })));
    expect(staleness(ico, without20)).toBe("sizes 16, 24, 32, 40, 48, 64, 256, not 16, 20, 24, 32, 40, 48, 64, 256");
    expect(staleness(ico, Buffer.from("not an icon"))).toBe("icon.ico: not an .ico");
  });
});
