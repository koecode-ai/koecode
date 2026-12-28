/** The connected avatar shares the adjacent title button’s highlight, including the gap inside the ring. */
import assert from "node:assert/strict";
import { join } from "node:path";
import { chromium } from "playwright";
import { createServer } from "vite";
import { SAMPLE_NOW } from "../app/screens/clock.ts";
import { DESKTOP_ROOT, harnessPort, samplePixels, SCREEN_TIMEOUT_MS } from "./screenshots.ts";

const port = harnessPort();
const root = join(DESKTOP_ROOT, "app");
const server = await createServer({ root, configFile: join(root, "vite.config.ts"), logLevel: "error", server: { open: false, port, strictPort: true } });
try {
  await server.listen();
  const browser = await chromium.launch();
  try {
    for (const os of ["windows", "gnome"]) {
      for (const scene of ["koe-live", "live"]) {
        const page = await browser.newPage({ colorScheme: "dark", deviceScaleFactor: 4 });
        page.setDefaultTimeout(SCREEN_TIMEOUT_MS);
        await page.clock.setFixedTime(SAMPLE_NOW);
        await page.goto(`http://localhost:${port}/screens.html?os=${os}&theme=dark&screen=connection-${scene}`);
        await page.waitForSelector("html[data-screen-ready]");
        const avatar = page.locator(".koe-avatar-target");
        const title = page.locator(".koe-session-title-part").first();
        const { x, y } = (await avatar.boundingBox())!;
        const pixels = async () => {
          const png = await page.screenshot({ clip: { x, y, width: 40, height: 28 } });
          // Outside the ring, in its one-pixel gap, and above the title text.
          return samplePixels(page, png, [{ x: 16, y: 16 }, { x: 56, y: 12 }, { x: 128, y: 12 }]);
        };
        const [base] = await pixels();
        for (const state of ["hover", "open"]) {
          if (state === "hover") await title.hover();
          else {
            await title.click();
            await page.mouse.move(0, 0);
          }
          const [outside, gap, label] = await pixels();
          assert.notDeepEqual(label, base);
          assert.deepEqual(outside, label, `${os} ${scene} ${state} outside`);
          assert.deepEqual(gap, label, `${os} ${scene} ${state} gap`);
        }
        await page.close();
      }
    }
  } finally {
    await browser.close();
  }
} finally {
  await server.close();
}
