// @vitest-environment node
import { generateGuide, GUIDE_MODULE, guidePages } from "@koe/distribution/vite";
import { engineTexts, ENGINE_TEXTS_MODULE, generateEngineTexts } from "@koe/shell/vite/engine-texts";
import { generateSpoken, generateTexts, SPOKEN_MODULE, spokenTexts, TEXTS_MODULE, texts } from "@koe/texts/vite";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, it } from "vitest";

const catalogError = /assets\/texts: .*need Go.*KOE_GO/;

it.each([
  [GUIDE_MODULE, guidePages, generateGuide, /needs Go.*KOE_GO/],
  [ENGINE_TEXTS_MODULE, engineTexts, generateEngineTexts, catalogError],
  [TEXTS_MODULE, texts, generateTexts, catalogError],
  [SPOKEN_MODULE, spokenTexts, generateSpoken, /assets\/texts: the voice's phrases need Go.*KOE_GO/],
] as const)("%s resolves its own module and explains a missing Go installation", (id, plugin, generate, error) => {
  const resolveId = plugin().resolveId as (name: string) => string | undefined;
  expect(resolveId(id)).toBe(`\0${id}`);
  expect(resolveId(id === SPOKEN_MODULE ? TEXTS_MODULE : "other")).toBeUndefined();
  expect(() => generate({ go: join(tmpdir(), "no-go-here", "go") })).toThrow(error);
});
