/*
 * Kotlin's `spoken/SpokenTextTest.kt`: what the voice says, read from the spoken.json the build generated, against the
 * catalog's sources (assets/texts, area `spoken`): the same phrases as Swift's `VoiceLocalization`, in every language of
 * the voice and in one it does not have.
 */
import { describe, expect, it } from "vitest";
import { SpokenTable, SpokenText, fillSpoken, spokenText } from "../../src/texts";
import { SpokenCatalog } from "./spokenCatalog";

/** The languages the tests ask by name, and a code the voice does not have. */
const ASKED = ["es", "fr", "ja", "en", "xx"];

const TOOLS: readonly (readonly [string, string])[] = [
  ["read", "spoken_permission_read"],
  ["write", "spoken_permission_write"],
  ["edit", "spoken_permission_edit"],
  ["bash", "spoken_permission_bash"],
  ["glob", "spoken_permission_glob"],
  ["grep", "spoken_permission_grep"],
  ["webfetch", "spoken_permission_webfetch"],
  ["websearch", "spoken_permission_websearch"],
];

function expected(key: string, language: string, args: Readonly<Record<string, string>> = {}): string {
  return Object.entries(args).reduce((text, [name, value]) => text.replace(`{${name}}`, value), SpokenCatalog.expected(key, language));
}

describe("SpokenTextTest", () => {
  it("each tool's request, with and without what it names, in each language asked", () => {
    for (const language of ASKED) {
      for (const [tool, key] of TOOLS) {
        expect(SpokenText.toolAction(tool, null, language), `${language} ${tool}`).toBe(expected(key, language));
        expect(SpokenText.toolAction(tool, "", language), `${language} ${tool}, empty detail`).toBe(expected(key, language));
        expect(SpokenText.toolAction(tool.toUpperCase(), "src/main.ts", language), `${language} ${tool} with its detail`).toBe(
          expected(`${key}_detail`, language, { detail: "src/main.ts" }),
        );
      }
      // A task has no detail; any other tool is said by its name.
      expect(SpokenText.toolAction("Task", "x", language)).toBe(expected("spoken_permission_task", language));
      expect(SpokenText.toolAction("mcp__x", null, language)).toBe(expected("spoken_permission_other", language, { tool: "mcp__x" }));
      expect(SpokenText.toolAction("mcp__x", "list", language)).toBe(
        expected("spoken_permission_other_detail", language, { tool: "mcp__x", detail: "list" }),
      );
    }
  });

  it("the request with its options, and the other phrases, in each language asked", () => {
    for (const language of ASKED) {
      const always = expected("spoken_permission_options_always", language);
      const once = expected("spoken_permission_options", language);
      expect(SpokenText.permissionOptions(language, true)).toBe(always);
      expect(SpokenText.permissionOptions(language, false)).toBe(once);
      expect(SpokenText.permissionMessage("Edit", null, language, true)).toBe(`${expected("spoken_permission_edit", language)} ${always}`);
      expect(SpokenText.permissionMessage("Read", "a.txt", language, false)).toBe(
        `${expected("spoken_permission_read_detail", language, { detail: "a.txt" })} ${once}`,
      );
      expect(SpokenText.permissionNotUnderstood(language, false)).toBe(expected("spoken_permission_not_understood", language, { options: once }));
      expect(SpokenText.permissionNotUnderstood(language, true)).toBe(expected("spoken_permission_not_understood", language, { options: always }));
      expect(SpokenText.compactingSession(language)).toBe(expected("spoken_compacting_session", language));
      expect(SpokenText.speakNow(language)).toBe(expected("spoken_speak_now", language));
      expect(SpokenText.testResponse("hola", language)).toBe(expected("spoken_test_response", language, { text: "hola" }));
      expect(SpokenText.testPhrase(language)).toBe(expected("spoken_test_phrase", language));
    }
  });

  it("what the catalog says, word for word", () => {
    expect(SpokenText.permissionMessage("Edit", null, "es", true)).toBe("Necesito permiso para editar. Di: permitir, cancelar, o siempre.");
    expect(SpokenText.permissionMessage("mcp__x", null, "es", false)).toBe("Necesito permiso para mcp__x. Di: permitir o cancelar.");
    expect(SpokenText.compactingSession("es")).toBe("Compactando sesión.");
    expect(SpokenText.toolAction("edit", null, "fr")).toBe("J'ai besoin de permission pour modifier.");
    expect(SpokenText.testPhrase("fr")).toBe("Bonjour, ceci est un test de voix en français.");
    expect(SpokenText.testPhrase("en")).toBe("Hello, this is a voice test in English.");
    // A code the voice does not have: the English, but the test phrase, which says «in English», reads numbers.
    expect(SpokenText.compactingSession("xx")).toBe("Compacting session.");
    expect(SpokenText.testPhrase("xx")).toBe("1, 2, 3, 4, 5, 6, 7, 8, 9, 10.");
  });

  it("every phrase of every language of the voice is the catalog's, by the rule for a missing phrase", () => {
    expect(SpokenTable.languages).toEqual(SpokenCatalog.languages);
    expect([...SpokenTable.keys].sort()).toEqual([...SpokenCatalog.keys].sort());
    for (const language of [...SpokenCatalog.languages, "xx", "constructor", "__proto__"]) {
      for (const key of SpokenCatalog.keys) {
        expect(SpokenTable.template(language, key), `${language} ${key}`).toBe(SpokenCatalog.expected(key, language));
      }
    }
  });

  it("fills its arguments by name, once, and leaves a name without its argument as written", () => {
    expect(spokenText("es", "spoken_test_response", { text: "{text} y {options}" })).toBe("Has dicho: {text} y {options}");
    expect(fillSpoken("{tool}: {detail}", { tool: "x" })).toBe("x: {detail}");
    expect(fillSpoken("{n} {constructor}", { n: 2 })).toBe("2 {constructor}");
  });
});
