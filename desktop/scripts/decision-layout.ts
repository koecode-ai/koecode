import assert from "node:assert/strict";
import { join } from "node:path";
import { chromium } from "playwright";
import { createServer } from "vite";
import { SAMPLE_NOW } from "../app/screens/clock.ts";
import { DESKTOP_ROOT, harnessPort, VIEWPORT } from "./screenshots.ts";

const port = harnessPort();
const root = join(DESKTOP_ROOT, "app");
const server = await createServer({ root, configFile: join(root, "vite.config.ts"), logLevel: "error", server: { open: false, port, strictPort: true } });
try {
  await server.listen();
  const browser = await chromium.launch();
  try {
    for (const os of ["windows", "gnome"]) {
      for (const index of [0, 1]) {
        const page = await browser.newPage({ viewport: VIEWPORT, reducedMotion: "reduce", colorScheme: "light" });
        await page.clock.setFixedTime(SAMPLE_NOW);
        await page.goto(`http://localhost:${port}/screens.html?screen=waiting-escalation&os=${os}&lang=es`);
        await page.waitForSelector('html[data-screen-ready="true"]');
        const option = page.locator(`.koe-decision-option[data-option="${index}"]`);
        await page.evaluate(async () => {
          await document.fonts.ready;
          window.koeScreen!.engine.onRpc("decision.answer", async () => {
            await new Promise<void>((resolve) => window.addEventListener("fail-answer", () => resolve(), { once: true }));
            throw new Error("Offline");
          });
        });
        if (index === 1) {
          await option.evaluate((el) => {
            el.style.fontSize = "24px";
            el.querySelector(".koe-decision-option-label")!.textContent = "A much longer alternative payment provider for this project";
          });
        }
        const capture = async (state: string) => {
          const out = process.env["KOECODE_OUTPUT"];
          if (index === 0 && out) await page.screenshot({ path: join(out, `${os}-${state}.jpg`), quality: 76 });
        };
        const heights = () => page.locator(".koe-decision-option").evaluateAll((rows) => rows.map((row) => row.getBoundingClientRect().height));
        const before = await heights();
        await capture("before");
        await option.click();
        await option.getByRole("status").waitFor();
        assert.deepEqual(await heights(), before);
        await capture("sending");
        await page.evaluate(() => { window.dispatchEvent(new Event("fail-answer")); });
        await option.getByRole("alert").waitFor();
        assert.ok((await heights())[index]! > before[index]!);
        await capture("failed");
        await page.close();
      }
    }
  } finally {
    await browser.close();
  }
} finally {
  await server.close();
}
