/**
 * The tasks board in Playwright's WebKit with a real mouse, over the screenshot harness (scripts/screenshots.ts):
 * the engine closest to Tauri's WebKitGTK and WKWebView, so it drives the drag the way the app's window gets it, with
 * pointer events from the mouse rather than synthetic ones.
 *
 *     node scripts/tasks-webkit.ts
 *
 * 1. On the `tasks` screen, drags the first pending card to «In progress» with the mouse, captures the window while
 *    the pointer is over that column (the column marked, the card dimmed), releases, and checks the card is there.
 * 2. Drags the last pending card onto the one before it (both without priority: Pendiente shows P1, P2, then the
 *    rest, the list's order within each, apple/Shared/Tasks/Views/TaskBoardView.swift), captures the window while
 *    it is over it (the accent line above that card), releases, and checks it went right above it, still pending.
 * 3. On `tasks-detail` and `tasks-detail-narrow`, light and dark, measures the detail: its width, its height against
 *    the tasks panel's, and that it ends right under its last row.
 * 4. On `tasks-detail`, writes short, 8 and 30 lines of notes and checks the field grows with them from 80 up to 200,
 *    then scrolls inside, with no resize grip.
 *
 * Writes the captures and `tasks-webkit.json` into `$KOECODE_BUILD_DIR/screenshots/` (else `build/screenshots/`) and
 * exits non-zero, naming what failed, when a check does not hold.
 */
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { SAMPLE_NOW } from "../app/screens/clock.ts";
import { DESKTOP_ROOT, SCREEN_TIMEOUT_MS, THEMES, type Theme, VIEWPORT, harnessPort, outputDir } from "./screenshots.ts";

/** The detail's width at 1×, the Mac's popover (apple/Shared/Tasks/Views/TaskCardView.swift), and its tolerance. */
const DETAIL_WIDTH = 380;
const DETAIL_WIDTH_TOLERANCE = 2;

/** Mouse steps between two points: enough moves for dnd-kit's activation distance and its collision updates. */
const STEPS = 12;

type Page = import("playwright").Page;
type Rect = { readonly x: number; readonly y: number; readonly width: number; readonly height: number };

const failures: string[] = [];
function check(holds: boolean, what: string): void {
  if (!holds) failures.push(what);
  console.log(`${holds ? "ok  " : "FAIL"} ${what}`);
}

async function box(page: Page, selector: string): Promise<Rect> {
  const rect = await page.locator(selector).first().boundingBox();
  if (rect === null) throw new Error(`no box for ${selector}`);
  return rect;
}

const centre = (rect: Rect) => ({ x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 });

/** Pending titles, in the column's order. */
async function titles(page: Page, column: string): Promise<string[]> {
  return page.locator(`.koe-task-column[data-column="${column}"] .koe-task-card .koe-task-title`).allTextContents();
}

async function main(): Promise<void> {
  const port = harnessPort();
  const out = outputDir();
  mkdirSync(out, { recursive: true });
  const { createServer } = await import("vite");
  const { webkit } = await import("playwright");
  const appDir = join(DESKTOP_ROOT, "app");
  const server = await createServer({ root: appDir, configFile: join(appDir, "vite.config.ts"), logLevel: "error", server: { open: false, port, strictPort: true } });
  await server.listen();
  const browser = await webkit.launch();
  const report: Record<string, unknown> = {};
  try {
    const open = async (screen: string, theme: Theme, viewport: { width: number; height: number } = VIEWPORT) => {
      const context = await browser.newContext({ viewport, deviceScaleFactor: 2, colorScheme: theme, reducedMotion: "reduce", timezoneId: "UTC", locale: "en-US" });
      const page = await context.newPage();
      await page.clock.setFixedTime(SAMPLE_NOW);
      await page.goto(`http://localhost:${port}/screens.html?screen=${encodeURIComponent(screen)}`);
      await page.waitForFunction(() => document.documentElement.dataset["screenReady"] === "true", undefined, { timeout: SCREEN_TIMEOUT_MS });
      return { context, page };
    };

    // 1. A pending card to «In progress».
    {
      const { context, page } = await open("tasks", "light");
      const before = await titles(page, "pending");
      const moved = before[0]!;
      const from = centre(await box(page, '.koe-task-column[data-column="pending"] .koe-task-card'));
      const to = await box(page, '.koe-task-column[data-column="in_progress"]');
      const target = { x: to.x + to.width / 2, y: to.y + to.height * 0.6 };
      await page.mouse.move(from.x, from.y);
      await page.mouse.down();
      await page.mouse.move(target.x, target.y, { steps: STEPS });
      await page.waitForSelector('.koe-task-column[data-column="in_progress"][data-drop-over]', { timeout: 2000 }).catch(() => null);
      const marks = await page.evaluate(() => ({
        over: Array.from(document.querySelectorAll<HTMLElement>(".koe-task-column[data-drop-over]")).map((c) => c.dataset["column"]),
        dimmed: document.querySelectorAll(".koe-task-card[data-dragging]").length,
        face: document.querySelector("[data-drag-face]") !== null,
      }));
      writeFileSync(join(out, "tasks-drag-over-column-light.png"), await page.screenshot({ animations: "disabled", caret: "hide" }));
      check(marks.over.length === 1 && marks.over[0] === "in_progress", `over «In progress» only that column is marked (${JSON.stringify(marks.over)})`);
      check(marks.dimmed === 1 && marks.face, "the dragged card is dimmed and its face follows the pointer");
      await page.mouse.up();
      await page.waitForFunction((title) => Array.from(document.querySelectorAll('.koe-task-column[data-column="in_progress"] .koe-task-title')).some((e) => e.textContent === title), moved, { timeout: 3000 }).catch(() => null);
      const after = { pending: await titles(page, "pending"), inProgress: await titles(page, "in_progress") };
      check(after.inProgress.includes(moved) && !after.pending.includes(moved), `«${moved}» dropped on «In progress» is there`);
      const leftover = await page.evaluate(() => document.querySelectorAll("[data-drop-over], [data-dragging], [data-drop-before]").length);
      check(leftover === 0, "nothing stays marked after the drop");
      report["dragToColumn"] = { moved, before, after, marks };
      await context.close();
    }

    // 2. The last pending card onto the one before it.
    {
      const { context, page } = await open("tasks", "light");
      const before = await titles(page, "pending");
      const cards = page.locator('.koe-task-column[data-column="pending"] .koe-task-card');
      const last = before[before.length - 1]!;
      const from = centre((await cards.nth(before.length - 1).boundingBox())!);
      const onto = before.length - 2;
      const first = (await cards.nth(onto).boundingBox())!;
      await page.mouse.move(from.x, from.y);
      await page.mouse.down();
      await page.mouse.move(first.x + first.width / 2, first.y + first.height / 2, { steps: STEPS });
      await page.waitForSelector('.koe-task-card[data-drop-before]', { timeout: 2000 }).catch(() => null);
      const line = await page.evaluate(() => {
        const marked = document.querySelector<HTMLElement>(".koe-task-card[data-drop-before]");
        return marked === null ? null : { title: marked.querySelector(".koe-task-title")?.textContent ?? null, after: getComputedStyle(marked, "::after").content };
      });
      writeFileSync(join(out, "tasks-drag-over-pending-card-light.png"), await page.screenshot({ animations: "disabled", caret: "hide" }));
      check(line !== null && line.title === before[onto], `over «${before[onto]}» the line is drawn above it (${JSON.stringify(line)})`);
      await page.mouse.up();
      const expected = [...before.slice(0, onto), last, before[onto]!];
      await page
        .waitForFunction((want) => JSON.stringify(Array.from(document.querySelectorAll('.koe-task-column[data-column="pending"] .koe-task-title')).map((e) => e.textContent)) === want, JSON.stringify(expected), { timeout: 3000 })
        .catch(() => null);
      const after = await titles(page, "pending");
      check(JSON.stringify(after) === JSON.stringify(expected), `«${last}» dropped on «${before[onto]}» goes right above it, still pending (${JSON.stringify(after)})`);
      report["reorder"] = { before, after, line };
      await context.close();
    }

    // 3. The detail's size.
    for (const screen of ["tasks-detail", "tasks-detail-narrow"] as const) {
      for (const theme of THEMES) {
        const viewport = screen === "tasks-detail" ? VIEWPORT : { width: 860, height: 800 };
        const { context, page } = await open(screen, theme, viewport);
        const sizes = await page.evaluate(() => {
          const rect = (element: Element | null) => {
            if (element === null) return null;
            const r = element.getBoundingClientRect();
            return { x: Math.round(r.x * 10) / 10, y: Math.round(r.y * 10) / 10, width: Math.round(r.width * 10) / 10, height: Math.round(r.height * 10) / 10 };
          };
          const content = document.querySelector<HTMLElement>(".koe-task-detail");
          const detail = content?.closest(".koe-ui-popover, .koe-ui-dialog") ?? null;
          const last = content === null ? null : content.lastElementChild;
          const id = content?.dataset["taskId"];
          return {
            presentation: content?.dataset["presentation"] ?? null,
            detail: rect(detail),
            lastRow: rect(last),
            panel: rect(document.querySelector(".koe-tasks")),
            card: rect(id === undefined ? null : document.querySelector(`.koe-task-card[data-task-id="${id}"]`)),
            padding: content === null ? null : getComputedStyle(content).paddingBottom,
          };
        });
        const { detail, lastRow, panel, card } = sizes;
        if (detail === null || lastRow === null || panel === null) {
          check(false, `${screen} ${theme}: the detail is there`);
          await context.close();
          continue;
        }
        check(Math.abs(detail.width - DETAIL_WIDTH) <= DETAIL_WIDTH_TOLERANCE, `${screen} ${theme}: ${detail.width} wide (380 ± 2)`);
        check(detail.height < panel.height / 2, `${screen} ${theme}: ${detail.height} tall, under half the tasks panel's ${panel.height}`);
        const below = detail.y + detail.height - (lastRow.y + lastRow.height);
        check(below <= 20, `${screen} ${theme}: it ends ${below.toFixed(1)} under its last row (its padding, ${sizes.padding})`);
        if (screen === "tasks-detail" && card !== null) {
          const beside = detail.x >= card.x + card.width || detail.x + detail.width <= card.x;
          check(beside, `${screen} ${theme}: beside its card, not over it`);
        }
        report[`${screen}-${theme}`] = sizes;
        await context.close();
      }
    }

    // 4. The notes grow with their text from 80 up to 200, then scroll inside, with no resize grip.
    {
      const { context, page } = await open("tasks-detail", "light");
      const notes = page.locator('.koe-task-detail [data-field="notes"] textarea');
      const measure = () =>
        notes.evaluate((field: HTMLTextAreaElement) => ({
          height: Math.round(field.getBoundingClientRect().height * 10) / 10,
          scrolls: field.scrollHeight > field.clientHeight + 1,
          resize: getComputedStyle(field).resize,
          detail: Math.round((field.closest(".koe-ui-popover")?.getBoundingClientRect().height ?? 0) * 10) / 10,
        }));
      const lines = (n: number) => Array.from({ length: n }, (_, i) => `Line ${i + 1} of the notes`).join("\n");
      await notes.fill("Short");
      const short = await measure();
      await notes.fill(lines(8));
      const middle = await measure();
      await notes.fill(lines(30));
      const long = await measure();
      writeFileSync(join(out, "tasks-detail-long-notes-light.png"), await page.screenshot({ animations: "disabled", caret: "hide" }));
      await notes.fill("Short");
      const again = await measure();
      check(Math.abs(short.height - 80) <= 1 && !short.scrolls, `short notes: ${short.height} tall, the 80 minimum, no scroll`);
      check(middle.height > 80 && middle.height < 200 && !middle.scrolls && middle.detail > short.detail, `8 lines of notes: ${middle.height} tall, no scroll, the detail grows with them (${short.detail} → ${middle.detail})`);
      check(Math.abs(long.height - 200) <= 1 && long.scrolls, `30 lines of notes: ${long.height} tall, the 200 most, scrolling inside`);
      check(Math.abs(again.height - 80) <= 1, `back to short notes: ${again.height} tall`);
      check(short.resize === "none", `no resize grip (resize: ${short.resize})`);
      report["notesGrow"] = { short, middle, long, again };
      await context.close();
    }
  } finally {
    await browser.close().catch(() => {});
    await server.close().catch(() => {});
  }
  writeFileSync(join(out, "tasks-webkit.json"), `${JSON.stringify({ failures, ...report }, null, 2)}\n`);
  if (failures.length > 0) {
    console.error(`\n${failures.length} check${failures.length > 1 ? "s" : ""} failed`);
    process.exit(1);
  }
  console.log(`\nall checks hold; captures and tasks-webkit.json in ${out}`);
}

await main();
