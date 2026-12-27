/*
 * vite/guide.ts, the plugin that generates the desktop's guide from assets/guide: what it hands the window, and that
 * a source the generator refuses, or a machine without Go, fails the build with a message that says why.
 */
import { cpSync, existsSync, mkdtempSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { GUIDE_CACHE, GUIDE_GENERATOR, generateGuide, guideModuleCode } from "../vite/guide";

const scratch: string[] = [];

afterEach(() => {
  for (const dir of scratch.splice(0)) rmSync(dir, { recursive: true, force: true });
});

/** A copy of the guide's Go module and source, to break. */
function guideCopy(): string {
  const dir = mkdtempSync(join(tmpdir(), "koe-guide-"));
  scratch.push(dir);
  cpSync(GUIDE_GENERATOR, dir, { recursive: true });
  return dir;
}

describe("the guide's Vite plugin", () => {
  it("generates the desktop target and leaves nothing behind in its cache", () => {
    const cache = mkdtempSync(join(tmpdir(), "koe-guide-cache-"));
    scratch.push(cache);
    const guide = generateGuide({ cache });
    expect((guide.index as { target: string }).target).toBe("desktop");
    expect(Object.keys(guide.pages)).toContain("quickstart.es");
    expect(readdirSync(cache)).toEqual([]);
    expect(guideModuleCode(guide)).toMatch(/^export const index = \{/);
  });

  it("keeps its cache in the git-ignored node_modules of desktop/", () => {
    expect(GUIDE_CACHE).toMatch(/[/\\]desktop[/\\]node_modules[/\\]\.cache[/\\]koe-guide$/);
    expect(existsSync(join(GUIDE_GENERATOR, "source", "index.json"))).toBe(true);
  });

  it("fails with the generator's message when the source has a page it does not list", () => {
    const copy = guideCopy();
    writeFileSync(join(copy, "source", "foo.en.md"), "# Foo\n");
    expect(() => generateGuide({ generator: copy })).toThrow(/foo/);
  });
});
