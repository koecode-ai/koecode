/*
 * The engine's texts as the desktop's build carries them: the table the Vite plugin generates from the common
 * catalog (vite/engineTexts.ts, module `virtual:koe-engine-texts`). The catalog's own rules (a text for every code,
 * the arguments of each one) are `texts check`'s, in assets/texts; what is left here is what only the desktop can
 * test: that its build has the template of every code it knows in each language, that the renderer reads that
 * table, and that each argument lands in its place.
 */
import { type CatalogTextArgument, KoeValue, Text, catalogTextArguments, catalogTextCodes, textListValue } from "@koecode/koewire";
import { en, es } from "virtual:koe-engine-texts";
import { describe, expect, it } from "vitest";
import { ENGINE_TEXT_KEY_PREFIX, EngineTextRenderer, GENERATED_ENGINE_TEXTS, engineTemplates } from "../src/engineText";

const TABLES = { en, es } as const;
type TableLanguage = keyof typeof TABLES;
const LANGUAGES = Object.keys(TABLES) as TableLanguage[];

/** The codes of `codes` whose template `table` lacks, each named with its language. */
function missingTemplates(codes: readonly string[], tables: Readonly<Record<string, Readonly<Record<string, string>>>>): string[] {
  return Object.entries(tables).flatMap(([language, table]) =>
    codes.filter((code) => !(`${ENGINE_TEXT_KEY_PREFIX}${code}` in table)).map((code) => `${language}: ${code}`),
  );
}

/** A value of the argument's kind, and what of it the rendered text must show (undefined: only that it renders). */
function sample(argument: CatalogTextArgument): { value: KoeValue; shows?: string } {
  const marker = `‹${argument.name}›`;
  switch (argument.kind) {
    case "string":
      return { value: KoeValue.str(marker), shows: marker };
    case "int":
      return { value: KoeValue.int(4242), shows: "4242" };
    case "text":
      return { value: Text.toValue({ code: "test_unknown_code", text: marker }), shows: marker };
    case "text_list":
      return { value: textListValue([{ code: "test_unknown_code", text: marker }]), shows: marker };
    case "duration_ms":
      return { value: KoeValue.int(90_000) };
    case "time_ms":
      return { value: KoeValue.int(1_763_030_400_000) };
    default:
      return { value: KoeValue.str(marker) };
  }
}

describe("EngineTextCatalogTests", () => {
  it("the build's table has the template of every code the client knows, in en and es", () => {
    expect(Object.keys(en).length).toBeGreaterThan(0);
    expect(missingTemplates(catalogTextCodes, TABLES)).toEqual([]);
  });

  it("names the language and the code of a template the table lacks", () => {
    const { engine_text_permission_write_file: _dropped, ...spanish } = es;
    expect(missingTemplates(["permission_write_file", "permission_edit_file"], { en, es: spanish })).toEqual(["es: permission_write_file"]);
  });

  it("the renderer reads the build's table, code by code", () => {
    expect(GENERATED_ENGINE_TEXTS.englishTemplates).toEqual(engineTemplates(en));
    expect(GENERATED_ENGINE_TEXTS.spanishTemplates).toEqual(engineTemplates(es));
    expect(GENERATED_ENGINE_TEXTS.arguments).toBe(catalogTextArguments);
    expect(GENERATED_ENGINE_TEXTS.spanishTemplates.get("permission_write_file")).toBe(es["engine_text_permission_write_file"]);
  });

  it("every code, in en and es, puts each argument in its place and leaves no placeholder", () => {
    const renderer = new EngineTextRenderer();
    const problems: string[] = [];
    for (const code of catalogTextCodes) {
      const declared = catalogTextArguments.get(code) ?? [];
      const samples = declared.map((argument) => ({ argument, ...sample(argument) }));
      const text: Text = { code, text: "FALLBACK", args: new Map(samples.map(({ argument, value }) => [argument.name, value])) };
      for (const language of LANGUAGES) {
        const out = renderer.render(text, language);
        if (out === "FALLBACK") {
          problems.push(`${language}: ${code}: falls back to the engine's text`);
          continue;
        }
        if (/\{[a-z0-9_]*\}/.test(out)) problems.push(`${language}: ${code}: a placeholder is left: «${out}»`);
        for (const { argument, shows } of samples) {
          if (shows !== undefined && !out.includes(shows)) problems.push(`${language}: ${code}: {${argument.name}} is not shown: «${out}»`);
        }
      }
    }
    expect(problems).toEqual([]);
  });
});
