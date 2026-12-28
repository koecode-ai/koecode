/**
 * The screenshot harness: the window of the app over the fake engine of a made-up sample world, captured in light
 * and dark, so a change of design can be compared with the Mac.
 *
 *     npm run screenshots                  every screen, both themes
 *     npm run screenshots -- git files     only those screens, both themes
 *     npm run screenshots -- --measure     also measures every screen (scripts/measure.ts): writes measures.json
 *                                          beside the images and fails listing the sizes off the tokens
 *     npm run screenshots -- --os windows  emulates another system's window chrome: macos (default), windows,
 *                                          gnome or kde; the files of a system other than macos end in `-<os>`
 *     npm run screenshots -- --lang es     the app's texts in Spanish (default en); the files end in `-es`, and
 *                                          there is no comparison with the Mac, whose captures are in English
 *     npm run screenshots -- --account     the account's screens (`account-…`), the ones that need it against
 *                                          appsim, started for each capture (scripts/screenshotsAccount.ts);
 *                                          without it those are left out, saying so
 *     npm run screenshots -- --colors      also samples the points of the reference's colour table on the captures
 *                                          and fails when a channel is more than 3 off the colour measured on the Mac
 *
 * It starts the app's Vite dev server (the same config as `npm run dev:web`, port 1420 or `$KOE_SCREENSHOTS_PORT`), opens the harness page
 * (app/screens.html, development only) in Playwright's WebKit, the engine closest to Tauri's WebKitGTK and
 * WKWebView, and writes `<screen>-light.png` and `<screen>-dark.png` into `$KOECODE_BUILD_DIR/screenshots/`, or
 * `build/screenshots/` without it. Files of the same names are overwritten; others are left alone.
 *
 * The Mac reference is a JSON file named by `$KOE_MAC_REFERENCE`, or a
 * development default outside the published tree. For a screen and theme it has a Mac capture of, the run captures the
 * window again at the Mac capture's size and scale and writes `<screen>-<theme>-vs-mac.png`: the desktop on the left,
 * the Mac on the right. Without the file, or without an entry for a screen, it says so and goes on.
 *
 * The browser is installed once with `npx playwright install webkit` (`--with-deps` on Linux).
 *
 * The screens are the entries of app/screens/screens.ts, read from the page itself. Every shot is taken the same way,
 * so two runs give the same bytes: a 1280×800 window at scale 2 (a comparison: the Mac capture's; a screen may name a
 * scale of its own, say 1.5), the colour scheme
 * emulated (the app stays on its System theme), reduced motion, the page's clock fixed to the sample world's time, UTC
 * and en-US, animations off and the caret hidden; a screen may name an element the pointer rests on (its `hover`).
 * Each screen has 15 s to settle; the run fails naming the one that does not, or that ends blank. A screen may have a
 * window of its own size (`window`, say 800×500); on every window screen the run fails when the controls of the
 * window's bars (the system's buttons or their stand-in, the collapse button, the strip's) overlap or leave the window.
 */
import { createConnection } from "node:net";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, isAbsolute, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { SAMPLE_NOW } from "../app/screens/clock.ts";
import { DEFAULT_HARNESS_OS, HARNESS_OSES, type HarnessOs, harnessOsOf } from "../app/screens/os.ts";
import { type ChromeControl, chromeCollisions } from "../app/screens/standIns.ts";
import { type Measure, collectMeasures, outOfRange, report } from "./measure.ts";
import { accountSelection, attachBillingLocal } from "./screenshotsAccount.ts";

export const DESKTOP_ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");
/** The dev server's port: app/vite.config.ts, `strictPort`. */
export const PORT = 1420;

/** The harness's port: `$KOE_SCREENSHOTS_PORT`, to run beside a dev server of another checkout, else {@link PORT}. */
export function harnessPort(env: NodeJS.ProcessEnv = process.env): number {
  const named = env["KOE_SCREENSHOTS_PORT"];
  if (named === undefined || named === "") return PORT;
  const port = Number(named);
  if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error(`KOE_SCREENSHOTS_PORT is not a port: ${named}`);
  return port;
}
export const THEMES = ["light", "dark"] as const;
export type Theme = (typeof THEMES)[number];
/** How long a screen may take to settle, per theme. */
export const SCREEN_TIMEOUT_MS = 15_000;
export const VIEWPORT = { width: 1280, height: 800 } as const;

/** The measuring pass's output, beside the images. */
export const MEASURES_FILE = "measures.json";

/** Where the images go: `$KOECODE_BUILD_DIR/screenshots/`, else `desktop/build/screenshots/`. */
export function outputDir(env: NodeJS.ProcessEnv = process.env): string {
  const buildDir = env["KOECODE_BUILD_DIR"];
  return buildDir ? resolve(buildDir, "screenshots") : join(DESKTOP_ROOT, "build", "screenshots");
}

/** The screens to capture: all of them without names, else the ones named, in the harness's order. */
export function selectScreens(all: readonly string[], requested: readonly string[]): string[] {
  if (requested.length === 0) return [...all];
  const unknown = requested.filter((name) => !all.includes(name));
  if (unknown.length > 0) {
    throw new Error(`unknown screen${unknown.length > 1 ? "s" : ""}: ${unknown.join(", ")}\nthe screens are: ${all.join(", ")}`);
  }
  return all.filter((name) => requested.includes(name));
}

/**
 * The file of one capture, or of its comparison with the Mac (`vsMac`); a system other than macOS adds its name, so
 * the emulations never overwrite each other.
 */
export function fileName(screen: string, theme: Theme, os: HarnessOs = DEFAULT_HARNESS_OS, vsMac = false, lang: HarnessLanguage = "en"): string {
  return `${screen}-${theme}${vsMac ? "-vs-mac" : ""}${os === DEFAULT_HARNESS_OS ? "" : `-${os}`}${lang === "en" ? "" : `-${lang}`}.png`;
}

export interface Options {
  readonly screens: string[];
  readonly measure: boolean;
  readonly colors: boolean;
  readonly os: HarnessOs;
  /** The language of the app's texts. */
  readonly lang: HarnessLanguage;
  /** The account's screens, against appsim. */
  readonly account: boolean;
}

/** The languages the app's texts come in (packages/texts): the harness page's `lang`. */
export const HARNESS_LANGUAGES = ["en", "es"] as const;
export type HarnessLanguage = (typeof HARNESS_LANGUAGES)[number];

/**
 * The command line: screen names, `--measure`, `--colors`, `--account`, `--os <system>` (or `--os=<system>`) and
 * `--lang <language>` (or `--lang=<language>`).
 */
export function parseArgs(argv: readonly string[]): Options {
  const args = argv.filter((arg) => arg !== "--");
  const screens: string[] = [];
  let measure = false;
  let colors = false;
  let account = false;
  let os: HarnessOs = DEFAULT_HARNESS_OS;
  let lang: HarnessLanguage = "en";
  for (let i = 0; i < args.length; i++) {
    const arg = args[i]!;
    if (arg === "--measure") measure = true;
    else if (arg === "--colors") colors = true;
    else if (arg === "--account") account = true;
    else if (arg === "--os" || arg.startsWith("--os=")) {
      const value = arg === "--os" ? args[++i] : arg.slice("--os=".length);
      const parsed = harnessOsOf(value);
      if (parsed === null) throw new Error(`--os needs one of: ${HARNESS_OSES.join(", ")}${value === undefined ? "" : ` (not "${value}")`}`);
      os = parsed;
    } else if (arg === "--lang" || arg.startsWith("--lang=")) {
      const value = arg === "--lang" ? args[++i] : arg.slice("--lang=".length);
      const parsed = HARNESS_LANGUAGES.find((language) => language === value);
      if (parsed === undefined) throw new Error(`--lang needs one of: ${HARNESS_LANGUAGES.join(", ")}${value === undefined ? "" : ` (not "${value}")`}`);
      lang = parsed;
    } else if (arg.startsWith("--")) throw new Error(`unknown option ${arg}`);
    else screens.push(arg);
  }
  return { screens, measure, colors, os, lang, account };
}

// ---- The Mac reference ----

/** A region in pixels: CSS pixels of the window, or pixels of an image. */
export interface Box {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

/** A Mac capture of one harness screen in one theme. */
export interface ScreenReference {
  readonly screen: string;
  readonly theme: Theme;
  /** The capture, as an absolute path (a relative one in the file is relative to the file). */
  readonly image: string;
  /** Image pixels per CSS pixel: the desktop is captured at the same scale. */
  readonly scale: number;
  /** The window's size in CSS pixels: the desktop is captured at this size. */
  readonly viewport: { readonly width: number; readonly height: number };
  /** Where the window is in the image, in image pixels (the whole image without it). */
  readonly imageClip?: Box;
  /** The part of the window to compare, in CSS pixels (all of it without it). */
  readonly clip?: Box;
  /** Set while the harness screen does not exist yet: the entry is skipped. */
  readonly pending?: string;
}

/** A colour measured on a Mac capture, and the point of the harness screen where the desktop must show it. */
export interface ColorReference {
  readonly element: string;
  readonly token?: string;
  readonly theme: Theme;
  /** `#rrggbb`, sRGB. */
  readonly hex: string;
  readonly screen: string;
  /** In CSS pixels of the window the screen's reference gives (or the harness's own, without one). */
  readonly cssPoint: { readonly x: number; readonly y: number };
  /**
   * Where the desktop draws the same element, when its layout puts it elsewhere (a narrower sidebar, a header still to
   * come): the colour is checked there instead of at `cssPoint`. Same CSS pixels.
   */
  readonly desktopPoint?: { readonly x: number; readonly y: number };
}

/** The point of the desktop's capture where a colour of the table is checked. */
export function checkedPoint(entry: ColorReference): { readonly x: number; readonly y: number } {
  return entry.desktopPoint ?? entry.cssPoint;
}

export interface References {
  readonly file: string;
  readonly screens: readonly ScreenReference[];
  readonly colors: readonly ColorReference[];
}

/** The Mac reference when `$KOE_MAC_REFERENCE` does not name one: local references beside `desktop/`. */
export const DEFAULT_REFERENCES = join(DESKTOP_ROOT, "..", ".koecode", "mac-reference", "references.json");

/** The reference file: `$KOE_MAC_REFERENCE`, else {@link DEFAULT_REFERENCES}. */
export function referencesFile(env: NodeJS.ProcessEnv = process.env): string {
  const named = env["KOE_MAC_REFERENCE"];
  return named ? resolve(named) : DEFAULT_REFERENCES;
}

/**
 * The reference in `file`, its image paths made absolute; null, after a `warn`, when the file is missing (the published
 * tree has none). A file that exists but is not a reference fails: it must be fixed, not skipped.
 */
export function loadReferences(file: string, warn: (message: string) => void = console.warn): References | null {
  if (!existsSync(file)) {
    warn(`no Mac reference at ${file} (set KOE_MAC_REFERENCE): the screens are captured without comparisons`);
    return null;
  }
  let data: { screens?: unknown; colors?: unknown };
  try {
    data = JSON.parse(readFileSync(file, "utf8")) as { screens?: unknown; colors?: unknown };
  } catch (error) {
    throw new Error(`the Mac reference ${file} is not JSON: ${error instanceof Error ? error.message : String(error)}`);
  }
  if (!Array.isArray(data.screens) || !Array.isArray(data.colors)) throw new Error(`the Mac reference ${file} needs the lists "screens" and "colors"`);
  const base = dirname(file);
  const screens = (data.screens as ScreenReference[]).map((entry, i) => {
    if (typeof entry.screen !== "string" || !THEMES.includes(entry.theme) || typeof entry.image !== "string" || !(entry.scale > 0) || !(entry.viewport?.width > 0) || !(entry.viewport?.height > 0)) {
      throw new Error(`the Mac reference ${file}: screens[${i}] needs screen, theme (light or dark), image, scale and viewport`);
    }
    return { ...entry, image: isAbsolute(entry.image) ? entry.image : resolve(base, entry.image) };
  });
  const colors = data.colors as ColorReference[];
  colors.forEach((entry, i) => {
    if (typeof entry.screen !== "string" || !THEMES.includes(entry.theme) || hexChannels(entry.hex) === null || typeof entry.cssPoint?.x !== "number" || typeof entry.cssPoint?.y !== "number") {
      throw new Error(`the Mac reference ${file}: colors[${i}] needs screen, theme, hex (#rrggbb) and cssPoint`);
    }
    if (entry.desktopPoint !== undefined && (typeof entry.desktopPoint?.x !== "number" || typeof entry.desktopPoint?.y !== "number")) {
      throw new Error(`the Mac reference ${file}: colors[${i}].desktopPoint needs x and y`);
    }
  });
  return { file, screens, colors };
}

/** The reference of `screen` in `theme` to compare with, if there is one (not pending). */
export function referenceFor(references: References | null, screen: string, theme: Theme): ScreenReference | undefined {
  return references?.screens.find((entry) => entry.screen === screen && entry.theme === theme && entry.pending === undefined);
}

/** The screens and themes of the run without a Mac capture to compare with, as `screen (light, dark)`; empty: none. */
export function missingReferences(references: References | null, screens: readonly string[]): string[] {
  return screens.flatMap((screen) => {
    const missing = THEMES.filter((theme) => referenceFor(references, screen, theme) === undefined);
    return missing.length === 0 ? [] : [`${screen} (${missing.join(", ")})`];
  });
}

/** The red, green and blue of `#rrggbb`, or null. */
export function hexChannels(hex: unknown): [number, number, number] | null {
  if (typeof hex !== "string" || !/^#[0-9a-f]{6}$/i.test(hex)) return null;
  return [1, 3, 5].map((at) => Number.parseInt(hex.slice(at, at + 2), 16)) as [number, number, number];
}

/** How far a colour may be from the Mac's, per channel. */
export const COLOR_TOLERANCE = 3;

/** The largest difference of one channel between `hex` and `rgb`. */
export function channelDifference(hex: string, rgb: readonly [number, number, number]): number {
  const expected = hexChannels(hex);
  if (expected === null) throw new Error(`not a colour: ${hex}`);
  return Math.max(...expected.map((value, i) => Math.abs(value - rgb[i]!)));
}

export function toHex(rgb: readonly [number, number, number]): string {
  return `#${rgb.map((value) => value.toString(16).padStart(2, "0")).join("")}`;
}

/** Whether something already answers on `port` of this machine, over IPv4 or IPv6. */
async function portTaken(port: number): Promise<boolean> {
  const answers = (host: string) =>
    new Promise<boolean>((done) => {
      const socket = createConnection({ host, port });
      socket.once("connect", () => {
        socket.destroy();
        done(true);
      });
      socket.once("error", () => done(false));
    });
  const [v4, v6] = await Promise.all([answers("127.0.0.1"), answers("::1")]);
  return v4 || v6;
}

/** The grey gap between the two halves of a comparison, in CSS pixels of the captures. */
const GAP_CSS = 8;

async function main(): Promise<void> {
  const options = parseArgs(process.argv.slice(2));
  const port = harnessPort();
  if (await portTaken(port)) {
    throw new Error(
      `port ${port} is in use: another dev server (npm run dev, npm run dev:web) is running. Stop it first, or set KOE_SCREENSHOTS_PORT to a free port, so the harness never captures another app.`,
    );
  }
  const references = loadReferences(referencesFile());
  const { createServer } = await import("vite");
  const { webkit } = await import("playwright");
  const appDir = join(DESKTOP_ROOT, "app");
  const server = await createServer({ root: appDir, configFile: join(appDir, "vite.config.ts"), logLevel: "error", server: { open: false, port, strictPort: true } });
  let browser: Awaited<ReturnType<typeof webkit.launch>> | undefined;
  const stop = async () => {
    await browser?.close().catch(() => {});
    await server.close().catch(() => {});
  };
  const interrupted = () => void stop().finally(() => process.exit(130));
  process.once("SIGINT", interrupted);
  process.once("SIGTERM", interrupted);
  try {
    await server.listen();
    const base = `http://localhost:${port}/screens.html`;
    browser = await webkit.launch();
    const newPage: NewPage = async (theme, window = { viewport: VIEWPORT, scale: 2 }, billing = false) => {
      const context = await browser!.newContext({
        viewport: window.viewport,
        deviceScaleFactor: window.scale,
        colorScheme: theme,
        reducedMotion: "reduce",
        timezoneId: "UTC",
        locale: "en-US",
      });
      // A screen against appsim keeps the real clock: the service dates its answers and proofs by it.
      const stopBilling = billing ? await attachBillingLocal(context) : null;
      const page = await context.newPage();
      if (!billing) await page.clock.setFixedTime(SAMPLE_NOW);
      return { context, page, close: async () => void (await context.close(), await stopBilling?.()) };
    };

    // The list of screens, from the page itself (app/screens/screens.ts).
    const list = await newPage("light");
    await list.page.goto(base);
    const all = await list.page.waitForFunction(() => window.koeScreens, undefined, { timeout: 60_000 }).then((h) => h.jsonValue() as Promise<string[]>);
    const windows = await list.page.evaluate(() => window.koeScreenWindows ?? {});
    const billing = await list.page.evaluate(() => window.koeBillingScreens ?? []);
    await list.close();
    selectScreens(all, options.screens);
    const { screens, skipped } = accountSelection(all, billing, options.screens, options.account);
    if (skipped.length > 0) console.warn(`left out, they need --account (appsim): ${skipped.join(", ")}`);
    if (references !== null) {
      const unknown = [...new Set([...references.screens.filter((entry) => entry.pending === undefined), ...references.colors].map((entry) => entry.screen))].filter((name) => !all.includes(name));
      if (unknown.length > 0) console.warn(`the Mac reference names screens the harness does not have: ${unknown.join(", ")}`);
      const missing = missingReferences(references, screens);
      if (missing.length > 0) console.warn(`no Mac capture to compare with for: ${missing.join("; ")}`);
    }

    // Composing and sampling images happens in a blank page of the same browser: no image library.
    const images = await browser.newContext({ viewport: { width: 100, height: 100 }, deviceScaleFactor: 1 });
    const imagePage = await images.newPage();

    const out = outputDir();
    mkdirSync(out, { recursive: true });
    const started = performance.now();
    const measured: { screen: string; theme: Theme; measures: Measure[] }[] = [];
    const sampled: Sample[] = [];
    let files = 0;
    for (const screen of screens) {
      for (const theme of THEMES) {
        const url = `${base}?screen=${encodeURIComponent(screen)}&os=${options.os}&lang=${options.lang}`;
        const own = windows[screen];
        const shot = await capture(screen, theme, url, newPage, options.measure, own === undefined ? undefined : { viewport: { width: own.width, height: own.height }, scale: own.scale ?? 2 }, billing.includes(screen));
        writeFileSync(join(out, fileName(screen, theme, options.os, false, options.lang)), shot.png);
        files++;
        if (shot.measures !== null) measured.push({ screen, theme, measures: shot.measures });
        // The Mac's captures are in English: another language is not compared.
        const reference = options.lang === "en" ? referenceFor(references, screen, theme) : undefined;
        let compared: { png: Buffer; scale: number } = { png: shot.png, scale: own?.scale ?? 2 };
        if (reference !== undefined) {
          if (!existsSync(reference.image)) {
            console.warn(`  the Mac capture of ${screen} (${theme}) is missing: ${reference.image}`);
          } else {
            const desktop = await capture(screen, theme, url, newPage, false, { viewport: reference.viewport, scale: reference.scale }, billing.includes(screen));
            const png = await sideBySide(imagePage, desktop.png, readFileSync(reference.image), reference);
            writeFileSync(join(out, fileName(screen, theme, options.os, true)), png);
            files++;
            compared = { png: desktop.png, scale: reference.scale };
          }
        }
        if (options.colors) {
          const points = references?.colors.filter((entry) => entry.screen === screen && entry.theme === theme) ?? [];
          if (points.length > 0) sampled.push(...(await sampleColors(imagePage, compared.png, compared.scale, points)));
        }
      }
      console.log(`  ${screen}`);
    }
    await images.close();
    const seconds = ((performance.now() - started) / 1000).toFixed(1);
    console.log(`${files} screenshots in ${seconds} s in ${out}`);
    if (options.measure) {
      const measuresFile = join(out, options.os === DEFAULT_HARNESS_OS ? MEASURES_FILE : MEASURES_FILE.replace(".json", `-${options.os}.json`));
      writeFileSync(measuresFile, `${JSON.stringify(measured, null, 2)}\n`);
      const count = measured.reduce((sum, entry) => sum + entry.measures.length, 0);
      const wrong = measured.reduce((sum, entry) => sum + outOfRange(entry.measures).length, 0);
      console.log(`${count} measures in ${measuresFile}, ${wrong} off the tokens`);
      if (wrong > 0) {
        console.error(report(measured));
        process.exitCode = 1;
      }
    }
    if (options.colors) {
      if (references === null) {
        console.warn("--colors: no Mac reference, no colours to check");
      } else {
        console.log(colorReport(sampled));
        if (sampled.length === 0) console.warn("--colors: the reference has no colour on the screens of this run");
        if (sampled.some((entry) => entry.difference > COLOR_TOLERANCE)) process.exitCode = 1;
      }
    }
  } finally {
    await stop();
  }
}

/** The size and scale of the window a page is opened at. */
interface WindowSize {
  readonly viewport: { readonly width: number; readonly height: number };
  readonly scale: number;
}

type NewPage = (
  theme: Theme,
  window?: WindowSize,
  billing?: boolean,
) => Promise<{ context: import("playwright").BrowserContext; page: import("playwright").Page; close(): Promise<void> }>;

/**
 * One screen in one theme, at the harness's window or at `window`: waits for the page's marker, checks it is not
 * blank, returns the image; with `measure`, also the screen's measures as captured.
 */
async function capture(screen: string, theme: Theme, url: string, newPage: NewPage, measure: boolean, window?: WindowSize, billing = false): Promise<{ png: Buffer; measures: Measure[] | null }> {
  const { page, close } = await newPage(theme, window, billing);
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const size = window === undefined ? "" : ` at ${window.viewport.width}×${window.viewport.height}`;
  const fail = (reason: string) => new Error(`screen "${screen}" (${theme}${size}): ${reason}${errors.length > 0 ? `\npage errors:\n  ${errors.join("\n  ")}` : ""}`);
  try {
    await page.goto(url);
    const outcome = await page
      .waitForFunction(
        () => {
          const data = document.documentElement.dataset;
          if (data["screenError"] !== undefined) return { error: data["screenError"] };
          return data["screenReady"] === "true" ? { error: null } : false;
        },
        undefined,
        { timeout: SCREEN_TIMEOUT_MS },
      )
      .then((handle) => handle.jsonValue() as Promise<{ error: string | null }>)
      .catch(() => ({ error: `not ready after ${SCREEN_TIMEOUT_MS / 1000} s` }));
    if (outcome.error !== null) throw fail(outcome.error);
    const blank = await page.evaluate(blankReason);
    if (blank !== null) throw fail(blank);
    // A gallery may be taller than the window and is taken whole; a window screen is taken at the window's size.
    const fullPage = await page.evaluate(() => document.documentElement.dataset["screenFullPage"] === "true");
    // The pointer rests on the screen's `hover` selector, if it names one (app/screens/screens.ts).
    const hover = await page.evaluate(() => document.documentElement.dataset["screenHover"] ?? null);
    if (hover !== null) await page.hover(hover, { timeout: SCREEN_TIMEOUT_MS });
    if (!fullPage) {
      const collisions = chromeCollisions(await page.evaluate(chromeControls), page.viewportSize() ?? VIEWPORT);
      if (collisions.length > 0) throw fail(`the window's controls do not fit:\n  ${collisions.join("\n  ")}`);
    }
    const png = await page.screenshot({ fullPage, animations: "disabled", caret: "hide", timeout: SCREEN_TIMEOUT_MS });
    return { png, measures: measure ? await page.evaluate(collectMeasures) : null };
  } finally {
    await close();
  }
}

/** Where `reference`'s window, and the part of it to compare, lie in the desktop's capture and in the Mac's. */
export function comparedRegions(reference: ScreenReference): { desktop: Box; mac: Box } {
  const { scale } = reference;
  const window = reference.clip ?? { x: 0, y: 0, width: reference.viewport.width, height: reference.viewport.height };
  const desktop = { x: window.x * scale, y: window.y * scale, width: window.width * scale, height: window.height * scale };
  const origin = reference.imageClip ?? { x: 0, y: 0 };
  return { desktop, mac: { ...desktop, x: origin.x + desktop.x, y: origin.y + desktop.y } };
}

/**
 * `desktop | Mac`: the compared part of each image, at its own pixels, on one canvas with a grey gap between them,
 * as a PNG. The Mac capture is drawn in sRGB (an untagged capture is taken as sRGB).
 */
async function sideBySide(page: import("playwright").Page, desktop: Buffer, mac: Buffer, reference: ScreenReference): Promise<Buffer> {
  const regions = comparedRegions(reference);
  const encoded = await page.evaluate(
    async ({ desktop, mac, regions, gap }) => {
      const load = async (data: string) => {
        const image = new Image();
        image.src = `data:image/png;base64,${data}`;
        await image.decode();
        return image;
      };
      const [left, right] = await Promise.all([load(desktop), load(mac)]);
      const canvas = document.createElement("canvas");
      canvas.width = regions.desktop.width + gap + regions.mac.width;
      canvas.height = Math.max(regions.desktop.height, regions.mac.height);
      const context = canvas.getContext("2d", { colorSpace: "srgb" })!;
      context.fillStyle = "#808080";
      context.fillRect(0, 0, canvas.width, canvas.height);
      const d = regions.desktop;
      const m = regions.mac;
      context.drawImage(left, d.x, d.y, d.width, d.height, 0, 0, d.width, d.height);
      context.drawImage(right, m.x, m.y, m.width, m.height, d.width + gap, 0, m.width, m.height);
      return canvas.toDataURL("image/png").slice("data:image/png;base64,".length);
    },
    { desktop: desktop.toString("base64"), mac: mac.toString("base64"), regions, gap: GAP_CSS * reference.scale },
  );
  return Buffer.from(encoded, "base64");
}

/** One point of the colour table, sampled on the desktop's capture. */
interface Sample {
  readonly reference: ColorReference;
  /** What the capture shows there, or null when the point is outside it. */
  readonly actual: [number, number, number] | null;
  readonly difference: number;
}

/** The colours of `png` (taken at `scale`) at the CSS points of `references`. */
async function sampleColors(page: import("playwright").Page, png: Buffer, scale: number, references: readonly ColorReference[]): Promise<Sample[]> {
  const points = references.map((entry) => ({ x: Math.round(checkedPoint(entry).x * scale), y: Math.round(checkedPoint(entry).y * scale) }));
  const values = await samplePixels(page, png, points);
  return references.map((reference, i) => {
    const actual = values[i] ?? null;
    return { reference, actual, difference: actual === null ? Number.POSITIVE_INFINITY : channelDifference(reference.hex, actual) };
  });
}

export async function samplePixels(page: import("playwright").Page, png: Buffer, points: readonly { x: number; y: number }[]) {
  return page.evaluate(
    async ({ png, points }) => {
      const image = new Image();
      image.src = `data:image/png;base64,${png}`;
      await image.decode();
      const canvas = document.createElement("canvas");
      canvas.width = image.naturalWidth;
      canvas.height = image.naturalHeight;
      const context = canvas.getContext("2d", { colorSpace: "srgb", willReadFrequently: true })!;
      context.drawImage(image, 0, 0);
      return points.map((point) => {
        if (point.x < 0 || point.y < 0 || point.x >= canvas.width || point.y >= canvas.height) return null;
        const data = context.getImageData(point.x, point.y, 1, 1).data;
        return [data[0]!, data[1]!, data[2]!] as [number, number, number];
      });
    },
    { png: png.toString("base64"), points },
  );
}

/** The colour table as checked: one line per point, the ones off by more than the tolerance marked. */
function colorReport(samples: readonly Sample[]): string {
  const wrong = samples.filter((entry) => entry.difference > COLOR_TOLERANCE).length;
  const lines = samples.map(({ reference, actual, difference }) => {
    const mark = difference > COLOR_TOLERANCE ? "✗" : "✓";
    const shown = actual === null ? "outside the capture" : `${toHex(actual)} (off by ${difference})`;
    return `  ${mark} ${reference.screen} (${reference.theme}) ${reference.element}${reference.token ? ` ${reference.token}` : ""} at ${checkedPoint(reference).x},${checkedPoint(reference).y}: Mac ${reference.hex}, desktop ${shown}`;
  });
  return [`${samples.length} colours checked, ${wrong} more than ${COLOR_TOLERANCE} off the Mac's in a channel`, ...lines].join("\n");
}

/**
 * The controls of the window's bars, as drawn: the own window buttons, the traffic lights' stand-in, the collapse
 * button, and the buttons of the strip over the centre and of the card's top row. Runs in the page.
 */
function chromeControls(): ChromeControl[] {
  const selector = [".koe-window-button", ".koe-screens-traffic-lights > span", ".koe-window-collapse", ".koe-window-strip button", ".koe-window-card-top button"].join(", ");
  const seen = new Set<Element>();
  return [...document.querySelectorAll<HTMLElement>(selector)].flatMap((element) => {
    if (seen.has(element)) return [];
    seen.add(element);
    const box = element.getBoundingClientRect();
    // A button of the bars that is not shown is not in the way; a window button must show.
    const own = element.classList.contains("koe-window-button") || element.classList.contains("koe-window-collapse");
    if (!own && (box.width === 0 || box.height === 0)) return [];
    const name =
      element.dataset["button"] ??
      (element.closest(".koe-screens-traffic-lights") !== null ? "traffic light" : element.classList.contains("koe-window-collapse") ? "collapse" : (element.getAttribute("aria-label") ?? element.className));
    return [{ name, x: box.x, y: box.y, width: box.width, height: box.height }];
  });
}

/** Why the page shows nothing, or null: runs in the page. */
function blankReason(): string | null {
  const root = document.getElementById("root");
  if (root === null || root.childElementCount === 0) return "nothing was drawn";
  const box = root.getBoundingClientRect();
  if (box.width === 0 || box.height === 0) return "the window has no size";
  if ((document.body.innerText ?? "").trim() === "") return "the window shows no text";
  return null;
}

if (import.meta.main) {
  main().catch((error: unknown) => {
    console.error(error instanceof Error ? error.message : error);
    process.exit(1);
  });
}
