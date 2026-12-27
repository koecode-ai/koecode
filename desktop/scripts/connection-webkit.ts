/** Browser checks of the shared VM scenarios. The native reader tree is checked separately. */
import assert from "node:assert/strict";
import { join } from "node:path";
import { webkit } from "playwright";
import { createServer } from "vite";
import { SAMPLE_NOW } from "../app/screens/clock.ts";
import type { Step } from "../app/screens/connection.ts";
import { DESKTOP_ROOT, harnessPort, SCREEN_TIMEOUT_MS } from "./screenshots.ts";

const port = harnessPort();
const root = join(DESKTOP_ROOT, "app");
const server = await createServer({ root, configFile: join(root, "vite.config.ts"), logLevel: "error", server: { open: false, port, strictPort: true } });
try {
  await server.listen();
  const browser = await webkit.launch();
  try {
    for (const scene of ["live", "koe-live", "panels-live"]) {
      const narrow = scene === "live";
      const page = await browser.newPage({
        viewport: narrow ? { width: 800, height: 500 } : { width: 1280, height: 800 },
        reducedMotion: narrow ? "reduce" : "no-preference",
        colorScheme: narrow ? "light" : "dark",
      });
      page.setDefaultTimeout(SCREEN_TIMEOUT_MS);
      await page.clock.setFixedTime(SAMPLE_NOW);
      await page.goto(`http://localhost:${port}/screens.html?screen=connection-${scene}&lang=es`);
      await page.waitForSelector("html[data-screen-ready], html[data-screen-error]");
      assert.equal(await page.locator("html").getAttribute("data-screen-error"), null);
      const step = (action: Step) => page.evaluate(action => window.koeConnection!.step(action), action);
      const geometry = () => page.evaluate(() => Array.from(document.querySelectorAll(
        '.koe-avatar-target, .koe-session-title-part, .koe-session-title-name, .koe-band-engine-name, .koe-session-folder, .koe-chat-list, .koe-panel, .xterm-screen',
      ), element => {
        const { x, y, width, height } = element.getBoundingClientRect();
        // The waiting bell belongs to connected engines only. Releasing its space can widen a folder.
        if (element.classList.contains("koe-session-folder")) return [element.textContent, x, y, height];
        return [element.className, x, y, width, height];
      }));
      const target = page.locator(".koe-avatar-target");
      const avatar = page.locator(".koe-session-avatar");
      const flyout = page.locator(".koe-connection-flyout");
      const phase = () => avatar.getAttribute("data-phase");
      const color = await avatar.getAttribute("data-color");
      const before = await geometry();
      assert.equal(await phase(), "connected");
      await step("cutOther");
      await step("retryOther");
      assert.equal(await phase(), "connected");
      await step("cut");
      assert.equal(await phase(), "reconnecting");
      assert.match(await target.ariaSnapshot(), /button .*Reconectando/);
      assert.deepEqual(await geometry(), before);
      const box = (await target.boundingBox())!;
      const title = page.locator('[data-action="session-title"]');
      const menu = (await title.boundingBox())!;
      assert.ok(box.width >= 28 && box.height >= 28 && menu.width >= 28 && menu.height >= 28 && menu.x >= box.x + box.width);
      assert.equal(await avatar.locator("[stroke-dasharray]").count(), 1);
      const motion = () => avatar.locator(":scope > svg").evaluate(el => getComputedStyle(el).animationName);
      assert.equal(await motion(), narrow ? "none" : "koe-avatar-spin");
      assert.equal(await flyout.count(), 0);
      await target.click();
      await flyout.waitFor();
      assert.equal(await flyout.getByRole("button").count(), 1);
      await title.click();
      await flyout.waitFor({ state: "hidden" });
      await page.locator(".koe-session-actions[role=menu]").waitFor();
      assert.equal(await title.getAttribute("aria-expanded"), "true");
      await page.keyboard.press("Escape");
      await target.click();
      await flyout.waitFor();
      for (let i = 0; i < 3; i++) {
        const events = await step("retry");
        assert.equal(events.filter(e => e.engine === "own").length, 2);
        assert.equal(await phase(), "failed");
        assert.equal(await avatar.getAttribute("data-color"), "red");
        assert.equal(await avatar.locator("[stroke-dasharray]").count(), 0);
        assert.equal(await motion(), "none");
        assert.deepEqual(await geometry(), before);
      }
      assert.equal(await flyout.getByRole("button").count(), 2);
      assert.match(await target.ariaSnapshot(), /button .*No se puede conectar/);
      assert.ok((await flyout.boundingBox())!.y >= box.y + box.height);
      assert.equal(await page.locator(".koe-session-header [data-action=toggle-view]:enabled").count(), 0);
      await page.evaluate(() => window.koeScreen!.engine.start());
      await flyout.locator('[data-action="retry"]').click();
      await flyout.waitFor({ state: "hidden" });
      await page.evaluate(() => window.koeScreen!.settle());
      assert.equal(await phase(), "connected");
      assert.equal(await avatar.getAttribute("data-color"), color);
      assert.equal(await page.locator("button.koe-avatar-target").count(), 0);
      const events = await page.evaluate(() => window.koeConnection!.emissions.filter(e => e.engine === "own"));
      assert.equal(events.length, 3);
      await step("cut");
      await step("retry");
      await target.click();
      const changed = await step("change");
      assert.equal(changed.filter(e => e.engine === "own").length, 6);
      await flyout.locator('[data-action="update_app"]').click();
      await flyout.waitFor({ state: "hidden" });
      assert.deepEqual(await page.evaluate(() => window.koeScreen!.platform.browsed), ["https://koecode.ai/#download"]);
      console.log(scene, "OK", box, menu, changed);
      await page.close();
    }
  } finally {
    await browser.close();
  }
} finally {
  await server.close();
}
