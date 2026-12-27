import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { createTexts, formatText, languageOf, pluralForm, TEXT_TABLES, type TextKey, TextsProvider, useText } from "../src/index";

describe("language", () => {
  it("is Spanish for any Spanish system locale and English for every other", () => {
    for (const locale of ["es", "es-ES", "es_ES.UTF-8", "ES-mx", "es@euro"]) expect(languageOf(locale)).toBe("es");
    for (const locale of ["en-US", "fr-FR", "eu-ES", "esperanto", "", null, undefined, "C"]) {
      expect(languageOf(locale)).toBe("en");
    }
  });
});

describe("texts", () => {
  it("reads the one table the build generates from the catalog, in both languages", () => {
    expect(Object.keys(TEXT_TABLES.es)).toEqual(Object.keys(TEXT_TABLES.en));
    expect(TEXT_TABLES.en["cancel"]).toBe("Cancel");
    expect(TEXT_TABLES.es["cancel"]).toBe("Cancelar");
  });

  it("resolves keys in the app's language with their arguments, numbers in the language's format", () => {
    const es = createTexts("es");
    expect(es.t("cancel")).toBe("Cancelar");
    expect(es.t("agent_choice_with_state", "Codex", "listo")).toBe("Codex (listo)");
    const en = createTexts("en");
    expect(en.t("cancel")).toBe("Cancel");
    expect(en.t("agent_choice_with_state", "Codex", 1200)).toBe("Codex (1,200)");
  });

  it("picks a plural's form by the language's rules, with 1 and with 5, in English and Spanish", () => {
    const en = createTexts("en");
    const es = createTexts("es");
    expect(en.t("session_count", 1)).toBe("1 session");
    expect(en.t("session_count", 5)).toBe("5 sessions");
    expect(es.t("session_count", 1)).toBe("1 sesión");
    expect(es.t("session_count", 5)).toBe("5 sesiones");
    expect(en.t("lines_more", 1)).toBe("... 1 more line");
    expect(es.t("lines_more", 5)).toBe("... 5 líneas más");
  });

  it("falls back to the form other when the text has no form of the category", () => {
    // Spanish's «many» (1,000,000) has no form of its own in the catalog's texts: they read as «other».
    expect(new Intl.PluralRules("es").select(1_000_000)).toBe("many");
    expect(createTexts("es").t("session_count", 1_000_000)).toBe("1.000.000 sesiones");
    expect(pluralForm({ one: "one", other: "other" }, 1_000_000, "es")).toBe("other");
    expect(pluralForm({ one: "one", many: "many", other: "other" }, 1_000_000, "es")).toBe("many");
    expect(() => pluralForm({ one: "one" }, 5, "en")).toThrow(/other/);
  });

  it("falls back to English for a key without Spanish, and shows the key of an unknown one", () => {
    const onMissing = vi.fn();
    const tables = { en: { settings: "Settings", only_en: "Only" }, es: { settings: "Ajustes" } };
    const es = createTexts("es", { onMissing, tables });
    expect(es.t("only_en" as TextKey)).toBe("Only");
    expect(es.t("nope" as TextKey)).toBe("nope");
    expect(es.t("nope" as TextKey)).toBe("nope");
    expect(onMissing).toHaveBeenCalledTimes(1);
    expect(es.has("settings")).toBe(true);
    expect(es.has("nope")).toBe(false);
  });

  it("leaves a placeholder without its argument as it is", () => {
    expect(formatText("{0} and {1}", ["a"])).toBe("a and {1}");
    expect(formatText("no args {0}", [])).toBe("no args {0}");
  });
});

describe("useText", () => {
  function Title() {
    const t = useText();
    return <h1>{t("cancel")}</h1>;
  }

  it("gives the texts of the provider", () => {
    render(
      <TextsProvider texts={createTexts("es")}>
        <Title />
      </TextsProvider>,
    );
    expect(screen.getByRole("heading").textContent).toBe("Cancelar");
  });

  it("fails without a provider", () => {
    const error = vi.spyOn(console, "error").mockImplementation(() => {});
    expect(() => render(<Title />)).toThrow(/TextsProvider/);
    error.mockRestore();
  });
});
