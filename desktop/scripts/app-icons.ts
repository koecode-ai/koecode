/**
 * Writes the desktop app's icon for each system from the Mac app's icon, its one source (in ../apple):
 *
 *     node scripts/app-icons.ts           writes the icons of src-tauri/icons that are not up to date
 *     node scripts/app-icons.ts --check   writes nothing; fails, naming the file, when one is not what the source
 *                                         gives now
 *
 * The source:
 *
 *   ../apple/Shared/AppIcon.icon                     the Mac's icon (Icon Composer): its layers, composed in the
 *                                                  order of icon.json (the first is on top), make the square art,
 *                                                  full-bleed, without shape or margin
 *   ../apple/macOS/Assets.xcassets/AppIcon.appiconset   the Mac's icon set, already with the macOS shape and margin
 *
 * The files (all generated, all committed; tauri.conf.json's bundle.icon names them):
 *
 *   32x32.png, 128x128.png, 128x128@2x.png (256), icon.png (512)
 *       Linux: the .deb and the AppImage install them in hicolor (32x32, 128x128, 128x128@2, 512x512), and the
 *       first is the window's and the tray's icon on Linux (tauri-codegen's default window icon). The art in a
 *       square of 104 of 128 px with 12 px of transparent margin on every side: the square of the app icon grid of
 *       GNOME and Flathub (docs.flathub.org/img/app-icon-grid.svg). At 48 px that is a 39 px square, 4.5 px from the
 *       edge: KDE's colorful icons keep 4 px of margin at 48 (develop.kde.org/hig).
 *   icon.ico
 *       Windows (the executable's icon, the window's and the taskbar's, the installer's): 16, 20, 24, 32, 40, 48, 64
 *       and 256 px, PNG inside. The art in Windows 11's square keyline: 42 of 48 px, 3 px of margin
 *       (learn.microsoft.com, «Design guidelines for Windows app icons»).
 *   icon.icns
 *       macOS, only for `tauri dev` (its Dock icon; the Mac's app is the native one): the Mac's icon set as it is,
 *       the macOS template (an 824 px squircle in 1024, 100 px of margin).
 *
 * On Linux and on Windows the square's corners are the Mac's, not the guides' smaller radius (8 of 128 px in GNOME's
 * grid, 2 of 48 in Windows'): the icon is rounded as on the Mac, a choice of the brand. The Mac's icon set cuts its
 * 824 px square with circular corners of radius 185.4 (22.5 % of the side; measured on its 1024.png, the corners'
 * transparent area is a circle's), and so do these, with the margin and the radius in whole pixels at each size so
 * that the shape still reads at 16 to 32 px. The art goes whole into each shape, scaled, as the Mac's does. The pixels are deterministic (an
 * area average and a supersampled coverage of the shape, no system library), so --check compares the decoded pixels
 * of each PNG, not the bytes its compressor wrote; the .icns, which only copies the Mac's files, is compared byte for
 * byte. Exit code 1 when something is stale or the source is unreadable, 2 for a wrong argument.
 */
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { basename, dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { crc32, deflateSync, inflateSync } from "node:zlib";

const scriptDir = dirname(fileURLToPath(import.meta.url));

/** The Mac's icon, from desktop/. */
export const ICON_COMPOSER = "../apple/Shared/AppIcon.icon";
export const MAC_ICON_SET = "../apple/macOS/Assets.xcassets/AppIcon.appiconset";
/** The generated icons, from desktop/. */
export const ICONS_DIR = "src-tauri/icons";

/** A rounded square in a square canvas. */
export interface Shape {
  /** The transparent margin on each side, a fraction of the canvas's side; at each size, whole pixels (rounded down). */
  margin: number;
  /** The corners' radius, a fraction of the square's side; at each size, whole pixels (rounded). */
  radius: number;
}

/** The corners of the Mac's icon: radius 185.4 in its 824 px square (the macOS template). */
export const MAC_CORNER_RADIUS = 185.4 / 824;
/** GNOME's and Flathub's app icon grid: a 104 px square in 128; the Mac's corners. */
export const LINUX_SHAPE: Shape = { margin: 12 / 128, radius: MAC_CORNER_RADIUS };
/** Windows 11's grid: a 42 px square in 48; the Mac's corners. */
export const WINDOWS_SHAPE: Shape = { margin: 3 / 48, radius: MAC_CORNER_RADIUS };

/** The Linux files and their sizes (hicolor's 32x32, 128x128, 128x128@2 and 512x512). */
export const LINUX_FILES: ReadonlyArray<readonly [string, number]> = [
  ["32x32.png", 32],
  ["128x128.png", 128],
  ["128x128@2x.png", 256],
  ["icon.png", 512],
];
/** The sizes of icon.ico: every size Windows 11 asks for in context menus, title bars, the tray and the taskbar. */
export const WINDOWS_SIZES: readonly number[] = [16, 20, 24, 32, 40, 48, 64, 256];

/**
 * The .icns types of each image of the Mac's set (points and scale): PNG data for all, as iconutil writes them
 * from 10.7 on. The Dock of `tauri dev` takes the large ones.
 */
const ICNS_TYPES: Record<string, string> = {
  "16x16@1x": "icp4",
  "16x16@2x": "ic11",
  "32x32@1x": "icp5",
  "32x32@2x": "ic12",
  "128x128@1x": "ic07",
  "128x128@2x": "ic13",
  "256x256@1x": "ic08",
  "256x256@2x": "ic14",
  "512x512@1x": "ic09",
  "512x512@2x": "ic10",
};

export class IconError extends Error {}

/** An image: width, height and 8-bit RGBA, not premultiplied, row after row. */
export interface Image {
  width: number;
  height: number;
  rgba: Uint8Array;
}

// --- PNG -----------------------------------------------------------------------------------------------------

const PNG_SIGNATURE = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);

/** Decodes an 8-bit RGB or RGBA PNG, not interlaced (the Mac's sources and what this script writes). */
export function decodePng(data: Uint8Array, name = "PNG"): Image {
  const buf = Buffer.from(data.buffer, data.byteOffset, data.byteLength);
  if (buf.length < 8 || !buf.subarray(0, 8).equals(PNG_SIGNATURE)) throw new IconError(`${name}: not a PNG`);
  let width = 0;
  let height = 0;
  let channels = 0;
  const idat: Buffer[] = [];
  for (let at = 8; at + 8 <= buf.length; ) {
    const length = buf.readUInt32BE(at);
    const type = buf.toString("latin1", at + 4, at + 8);
    const body = buf.subarray(at + 8, at + 8 + length);
    if (type === "IHDR") {
      width = body.readUInt32BE(0);
      height = body.readUInt32BE(4);
      const [depth, colorType, , , interlace] = [body[8], body[9], body[10], body[11], body[12]];
      if (depth !== 8 || (colorType !== 2 && colorType !== 6) || interlace !== 0) {
        throw new IconError(`${name}: only 8-bit RGB or RGBA PNGs without interlacing (depth ${depth}, color type ${colorType}, interlace ${interlace})`);
      }
      channels = colorType === 6 ? 4 : 3;
    } else if (type === "IDAT") {
      idat.push(body);
    } else if (type === "IEND") {
      break;
    }
    at += 12 + length;
  }
  if (channels === 0) throw new IconError(`${name}: no IHDR`);
  const raw = inflateSync(Buffer.concat(idat));
  const stride = width * channels;
  if (raw.length !== height * (stride + 1)) throw new IconError(`${name}: ${raw.length} bytes of image data, ${height * (stride + 1)} expected`);
  const rows = new Uint8Array(height * stride);
  for (let y = 0; y < height; y++) {
    const filter = raw[y * (stride + 1)];
    const line = raw.subarray(y * (stride + 1) + 1, (y + 1) * (stride + 1));
    const out = rows.subarray(y * stride, (y + 1) * stride);
    const up = y > 0 ? rows.subarray((y - 1) * stride, y * stride) : new Uint8Array(stride);
    for (let i = 0; i < stride; i++) {
      const a = i >= channels ? out[i - channels] : 0;
      const b = up[i];
      const c = i >= channels ? up[i - channels] : 0;
      let predictor: number;
      switch (filter) {
        case 0: predictor = 0; break;
        case 1: predictor = a; break;
        case 2: predictor = b; break;
        case 3: predictor = (a + b) >> 1; break;
        case 4: predictor = paeth(a, b, c); break;
        default: throw new IconError(`${name}: unknown filter ${filter} in row ${y}`);
      }
      out[i] = (line[i] + predictor) & 0xff;
    }
  }
  if (channels === 4) return { width, height, rgba: rows };
  const rgba = new Uint8Array(width * height * 4);
  for (let p = 0; p < width * height; p++) {
    rgba[p * 4] = rows[p * 3];
    rgba[p * 4 + 1] = rows[p * 3 + 1];
    rgba[p * 4 + 2] = rows[p * 3 + 2];
    rgba[p * 4 + 3] = 255;
  }
  return { width, height, rgba };
}

function paeth(a: number, b: number, c: number): number {
  const p = a + b - c;
  const pa = Math.abs(p - a);
  const pb = Math.abs(p - b);
  const pc = Math.abs(p - c);
  return pa <= pb && pa <= pc ? a : pb <= pc ? b : c;
}

/** Encodes an image as an 8-bit RGBA PNG: each row with the filter that leaves the smallest sum, zlib level 9. */
export function encodePng(image: Image): Buffer {
  const { width, height, rgba } = image;
  const stride = width * 4;
  const raw = Buffer.alloc(height * (stride + 1));
  const candidate = Buffer.alloc(stride);
  for (let y = 0; y < height; y++) {
    const line = rgba.subarray(y * stride, (y + 1) * stride);
    const up = y > 0 ? rgba.subarray((y - 1) * stride, y * stride) : new Uint8Array(stride);
    let bestSum = Infinity;
    for (let filter = 0; filter <= 4; filter++) {
      let sum = 0;
      for (let i = 0; i < stride; i++) {
        const a = i >= 4 ? line[i - 4] : 0;
        const b = up[i];
        const c = i >= 4 ? up[i - 4] : 0;
        const predictor = filter === 0 ? 0 : filter === 1 ? a : filter === 2 ? b : filter === 3 ? (a + b) >> 1 : paeth(a, b, c);
        const v = (line[i] - predictor) & 0xff;
        candidate[i] = v;
        sum += v < 128 ? v : 256 - v;
      }
      if (sum < bestSum) {
        bestSum = sum;
        raw[y * (stride + 1)] = filter;
        candidate.copy(raw, y * (stride + 1) + 1);
      }
    }
  }
  const header = Buffer.alloc(13);
  header.writeUInt32BE(width, 0);
  header.writeUInt32BE(height, 4);
  header[8] = 8; // depth
  header[9] = 6; // RGBA
  return Buffer.concat([PNG_SIGNATURE, chunk("IHDR", header), chunk("IDAT", deflateSync(raw, { level: 9 })), chunk("IEND", Buffer.alloc(0))]);
}

function chunk(type: string, body: Buffer): Buffer {
  const out = Buffer.alloc(12 + body.length);
  out.writeUInt32BE(body.length, 0);
  out.write(type, 4, "latin1");
  body.copy(out, 8);
  out.writeUInt32BE(crc32(out.subarray(4, 8 + body.length)), 8 + body.length);
  return out;
}

// --- ICO and ICNS --------------------------------------------------------------------------------------------

/** An .ico with one PNG entry per image (Windows reads PNG entries since Vista; Tauri's own icons are so). */
export function encodeIco(pngs: ReadonlyArray<{ size: number; png: Buffer }>): Buffer {
  const header = Buffer.alloc(6 + 16 * pngs.length);
  header.writeUInt16LE(0, 0);
  header.writeUInt16LE(1, 2); // icon
  header.writeUInt16LE(pngs.length, 4);
  let offset = header.length;
  pngs.forEach(({ size, png }, i) => {
    const entry = 6 + 16 * i;
    header[entry] = size >= 256 ? 0 : size; // 0 is 256
    header[entry + 1] = size >= 256 ? 0 : size;
    header.writeUInt16LE(1, entry + 4); // planes
    header.writeUInt16LE(32, entry + 6); // bits per pixel
    header.writeUInt32LE(png.length, entry + 8);
    header.writeUInt32LE(offset, entry + 12);
    offset += png.length;
  });
  return Buffer.concat([header, ...pngs.map((p) => p.png)]);
}

/** The entries of an .ico: the size its directory gives and its data (a PNG, or a BMP this script never writes). */
export function readIco(data: Buffer): Array<{ size: number; data: Buffer }> {
  if (data.length < 6 || data.readUInt16LE(0) !== 0 || data.readUInt16LE(2) !== 1) throw new IconError("icon.ico: not an .ico");
  const count = data.readUInt16LE(4);
  return Array.from({ length: count }, (_, i) => {
    const entry = 6 + 16 * i;
    const size = data[entry] === 0 ? 256 : data[entry];
    const length = data.readUInt32LE(entry + 8);
    const offset = data.readUInt32LE(entry + 12);
    return { size, data: data.subarray(offset, offset + length) };
  });
}

export function encodeIcns(entries: ReadonlyArray<{ type: string; data: Buffer }>): Buffer {
  const parts = entries.map(({ type, data }) => {
    const head = Buffer.alloc(8);
    head.write(type, 0, "latin1");
    head.writeUInt32BE(8 + data.length, 4);
    return Buffer.concat([head, data]);
  });
  const head = Buffer.alloc(8);
  head.write("icns", 0, "latin1");
  head.writeUInt32BE(8 + parts.reduce((n, p) => n + p.length, 0), 4);
  return Buffer.concat([head, ...parts]);
}

export function readIcns(data: Buffer): Array<{ type: string; data: Buffer }> {
  if (data.length < 8 || data.toString("latin1", 0, 4) !== "icns") throw new IconError("icon.icns: not an .icns");
  const entries: Array<{ type: string; data: Buffer }> = [];
  for (let at = 8; at + 8 <= data.length; ) {
    const length = data.readUInt32BE(at + 4);
    if (length < 8) throw new IconError("icon.icns: an entry shorter than its header");
    entries.push({ type: data.toString("latin1", at, at + 4), data: data.subarray(at + 8, at + length) });
    at += length;
  }
  return entries;
}

// --- the art and the shapes ----------------------------------------------------------------------------------

/** The art in premultiplied floating point (0..1): width, height and RGBA per pixel. */
interface Art {
  size: number;
  px: Float64Array;
}

/** The Icon Composer file's square art: its layers composed in its order, the first on top, with no effects. */
export function readArt(desktop: string): Art {
  const dir = join(desktop, ICON_COMPOSER);
  let manifest: { groups?: Array<{ layers?: Array<{ "image-name"?: string; hidden?: boolean }> }> };
  try {
    manifest = JSON.parse(readFileSync(join(dir, "icon.json"), "utf8")) as typeof manifest;
  } catch (error) {
    throw new IconError(`${ICON_COMPOSER}/icon.json: ${(error as Error).message}`);
  }
  const layers = (manifest.groups ?? []).flatMap((g) => g.layers ?? []).filter((l) => l.hidden !== true);
  if (layers.length === 0) throw new IconError(`${ICON_COMPOSER}/icon.json: no layers`);
  let art: Art | undefined;
  for (const layer of [...layers].reverse()) {
    const name = layer["image-name"];
    if (name === undefined) throw new IconError(`${ICON_COMPOSER}/icon.json: a layer without image-name`);
    const image = decodePng(readFileSync(join(dir, "Assets", name)), `${ICON_COMPOSER}/Assets/${name}`);
    if (image.width !== image.height) throw new IconError(`${name}: ${image.width}x${image.height}, not square`);
    if (art === undefined) art = { size: image.width, px: new Float64Array(image.width * image.width * 4) };
    if (image.width !== art.size) throw new IconError(`${name}: ${image.width} px, the other layers ${art.size}`);
    for (let p = 0; p < art.size * art.size; p++) {
      const a = image.rgba[p * 4 + 3] / 255;
      for (let c = 0; c < 3; c++) art.px[p * 4 + c] = (image.rgba[p * 4 + c] / 255) * a + art.px[p * 4 + c] * (1 - a);
      art.px[p * 4 + 3] = a + art.px[p * 4 + 3] * (1 - a);
    }
  }
  return art!;
}

/** The art scaled to n x n by the area average of the pixels each output pixel covers. */
function scaleArt(art: Art, n: number): Float64Array {
  const weights = Array.from({ length: n }, (_, i) => {
    const scale = art.size / n;
    const x0 = i * scale;
    const x1 = (i + 1) * scale;
    const taps: Array<[number, number]> = [];
    for (let k = Math.floor(x0); k < Math.min(art.size, Math.ceil(x1)); k++) {
      taps.push([k, (Math.min(x1, k + 1) - Math.max(x0, k)) / scale]);
    }
    return taps;
  });
  const rows = new Float64Array(art.size * n * 4); // art.size rows of n columns
  for (let y = 0; y < art.size; y++) {
    for (let x = 0; x < n; x++) {
      for (const [k, w] of weights[x]) {
        for (let c = 0; c < 4; c++) rows[(y * n + x) * 4 + c] += art.px[(y * art.size + k) * 4 + c] * w;
      }
    }
  }
  const out = new Float64Array(n * n * 4);
  for (let y = 0; y < n; y++) {
    for (const [k, w] of weights[y]) {
      for (let x = 0; x < n; x++) {
        for (let c = 0; c < 4; c++) out[(y * n + x) * 4 + c] += rows[(k * n + x) * 4 + c] * w;
      }
    }
  }
  return out;
}

/** How much of the pixel (x, y) of an n-side square with corners of radius r is inside it, 16 x 16 samples. */
function coverage(x: number, y: number, n: number, r: number): number {
  const inCorner = (v: number) => v < r || v + 1 > n - r;
  if (!inCorner(x) || !inCorner(y)) return 1;
  let inside = 0;
  for (let sy = 0; sy < 16; sy++) {
    for (let sx = 0; sx < 16; sx++) {
      const px = x + (sx + 0.5) / 16;
      const py = y + (sy + 0.5) / 16;
      const dx = px - Math.min(Math.max(px, r), n - r);
      const dy = py - Math.min(Math.max(py, r), n - r);
      if (dx * dx + dy * dy <= r * r) inside++;
    }
  }
  return inside / 256;
}

/** The margin of a shape at this size, in whole pixels (rounded down). */
export function marginAt(shape: Shape, size: number): number {
  return Math.floor(size * shape.margin + 1e-9);
}

/** The corners' radius of a shape at this size, in whole pixels (rounded). */
export function radiusAt(shape: Shape, size: number): number {
  return Math.round((size - 2 * marginAt(shape, size)) * shape.radius);
}

/** The art in the shape at this size: a transparent margin and the rounded square, the art whole inside. */
export function render(art: Art, shape: Shape, size: number): Image {
  const m = marginAt(shape, size);
  const n = size - 2 * m;
  const r = radiusAt(shape, size);
  const scaled = scaleArt(art, n);
  const rgba = new Uint8Array(size * size * 4);
  for (let y = 0; y < n; y++) {
    for (let x = 0; x < n; x++) {
      const p = (y * n + x) * 4;
      const a = scaled[p + 3];
      const alpha = Math.round(a * coverage(x, y, n, r) * 255);
      if (alpha === 0) continue;
      const q = ((y + m) * size + x + m) * 4;
      for (let c = 0; c < 3; c++) rgba[q + c] = Math.round(Math.min(1, scaled[p + c] / a) * 255);
      rgba[q + 3] = alpha;
    }
  }
  return { width: size, height: size, rgba };
}

/** The images of the Mac's icon set by their .icns type, the bytes of each file as they are. */
export function readMacIconSet(desktop: string): Array<{ type: string; data: Buffer }> {
  const dir = join(desktop, MAC_ICON_SET);
  let contents: { images?: Array<{ idiom?: string; size?: string; scale?: string; filename?: string }> };
  try {
    contents = JSON.parse(readFileSync(join(dir, "Contents.json"), "utf8")) as typeof contents;
  } catch (error) {
    throw new IconError(`${MAC_ICON_SET}/Contents.json: ${(error as Error).message}`);
  }
  const byType = new Map<string, string>();
  for (const image of contents.images ?? []) {
    if (image.idiom !== "mac" || image.filename === undefined) continue;
    const type = ICNS_TYPES[`${image.size}@${image.scale}`];
    if (type !== undefined) byType.set(type, image.filename);
  }
  const missing = Object.entries(ICNS_TYPES).filter(([, type]) => !byType.has(type)).map(([key]) => key);
  if (missing.length > 0) throw new IconError(`${MAC_ICON_SET}: no mac image for ${missing.join(", ")}`);
  return Object.values(ICNS_TYPES).map((type) => ({ type, data: readFileSync(join(dir, byType.get(type)!)) }));
}

// --- the files -----------------------------------------------------------------------------------------------

/** What each file of src-tauri/icons must hold. */
export type Expected =
  | { file: string; kind: "png"; image: Image }
  | { file: string; kind: "ico"; images: Image[] }
  | { file: string; kind: "icns"; entries: Array<{ type: string; data: Buffer }> };

export function expected(desktop: string): Expected[] {
  const art = readArt(desktop);
  return [
    ...LINUX_FILES.map(([file, size]): Expected => ({ file, kind: "png", image: render(art, LINUX_SHAPE, size) })),
    { file: "icon.ico", kind: "ico", images: WINDOWS_SIZES.map((size) => render(art, WINDOWS_SHAPE, size)) },
    { file: "icon.icns", kind: "icns", entries: readMacIconSet(desktop) },
  ];
}

function samePixels(a: Image, b: Image): boolean {
  return a.width === b.width && a.height === b.height && Buffer.from(a.rgba).equals(Buffer.from(b.rgba));
}

/** Why the file on disk is not what it must hold, or null when it is. */
export function staleness(want: Expected, data: Buffer | undefined): string | null {
  if (data === undefined) return "missing";
  try {
    switch (want.kind) {
      case "png":
        return samePixels(decodePng(data, want.file), want.image) ? null : "its pixels are not the source's";
      case "ico": {
        const entries = readIco(data);
        const sizes = entries.map((e) => e.size);
        const wanted = want.images.map((i) => i.width);
        if (sizes.join(",") !== wanted.join(",")) return `sizes ${sizes.join(", ")}, not ${wanted.join(", ")}`;
        const stale = entries.filter((e, i) => !samePixels(decodePng(e.data, `${want.file} ${e.size}`), want.images[i])).map((e) => e.size);
        return stale.length === 0 ? null : `the pixels of ${stale.join(", ")} px are not the source's`;
      }
      case "icns":
        return encodeIcns(want.entries).equals(data) ? null : "not the Mac's icon set";
    }
  } catch (error) {
    if (error instanceof IconError) return error.message;
    throw error;
  }
}

function encode(want: Expected): Buffer {
  switch (want.kind) {
    case "png":
      return encodePng(want.image);
    case "ico":
      return encodeIco(want.images.map((image) => ({ size: image.width, png: encodePng(image) })));
    case "icns":
      return encodeIcns(want.entries);
  }
}

export function main(argv: readonly string[], desktop: string = join(scriptDir, "..")): number {
  if (argv.length > 1 || (argv.length === 1 && argv[0] !== "--check")) {
    console.error("usage: node scripts/app-icons.ts [--check]");
    return 2;
  }
  const check = argv[0] === "--check";
  let wants: Expected[];
  try {
    wants = expected(desktop);
  } catch (error) {
    if (!(error instanceof IconError)) throw error;
    console.error(`app-icons: ${error.message}`);
    return 1;
  }
  const stale: string[] = [];
  for (const want of wants) {
    const path = join(desktop, ICONS_DIR, want.file);
    const why = staleness(want, existsSync(path) ? readFileSync(path) : undefined);
    if (why === null) continue;
    if (check) {
      stale.push(`${ICONS_DIR}/${want.file}: ${why}`);
    } else {
      writeFileSync(path, encode(want));
      console.log(`app-icons: wrote ${ICONS_DIR}/${want.file} (${why})`);
    }
  }
  if (stale.length > 0) {
    console.error(`app-icons: not up to date with the Mac's icon (node scripts/app-icons.ts writes them):\n  ${stale.join("\n  ")}`);
    return 1;
  }
  console.log(`app-icons: ${ICONS_DIR} is up to date (${wants.length} files)`);
  return 0;
}

if (process.argv[1] !== undefined && basename(process.argv[1]) === "app-icons.ts") {
  process.exitCode = main(process.argv.slice(2));
}
