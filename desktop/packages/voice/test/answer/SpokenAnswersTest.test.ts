/*
 * Android's `answer/SpokenAnswersTest.kt`: the spoken answers to permissions and questions, as the iPhone reads them,
 * with the words of the common catalog (assets/texts, area `spoken`).
 */
import { describe, expect, it } from "vitest";
import { PermissionReply, PermissionWord, QuestionReply, SpokenAnswers } from "../../src/index";
import { SpokenTable } from "../../src/texts";
import { SpokenCatalog } from "../spoken/spokenCatalog";

describe("SpokenAnswersTest", () => {
  it("yes, no and always in the voice's language", () => {
    expect(SpokenAnswers.detectPermissionResponse("Sí.", "es")).toBe(PermissionWord.Affirmative);
    expect(SpokenAnswers.detectPermissionResponse("¡Vale, adelante!", "es")).toBe(PermissionWord.Affirmative);
    expect(SpokenAnswers.detectPermissionResponse("No", "es")).toBe(PermissionWord.Negative);
    expect(SpokenAnswers.detectPermissionResponse("siempre", "es")).toBe(PermissionWord.Always);
    expect(SpokenAnswers.detectPermissionResponse("por supuesto que sí", "es")).toBe(PermissionWord.Affirmative);
    expect(SpokenAnswers.detectPermissionResponse("Yes", "en")).toBe(PermissionWord.Affirmative);
    expect(SpokenAnswers.detectPermissionResponse("every time", "en")).toBe(PermissionWord.Always);
  });

  it("always wins over yes, and a single word must be a whole word", () => {
    // «siempre» contains «si»: only whole words count, and «always» is checked first.
    expect(SpokenAnswers.detectPermissionResponse("sí, siempre", "es")).toBe(PermissionWord.Always);
    expect(SpokenAnswers.isAffirmative("siempre", "es")).toBe(false);
    // «uno» contains «no»: not a negative.
    expect(SpokenAnswers.detectPermissionResponse("uno", "es")).toBe(PermissionWord.None);
  });

  it("another language is the fallback, and a region or case in the language is ignored", () => {
    expect(SpokenAnswers.detectPermissionResponse("oui", "es")).toBe(PermissionWord.Affirmative);
    expect(SpokenAnswers.detectPermissionResponse("cancel", "es-ES")).toBe(PermissionWord.Negative);
    expect(SpokenAnswers.detectPermissionResponse("siempre", "en_US")).toBe(PermissionWord.Always);
    expect(SpokenAnswers.detectPermissionResponse("ja")).toBe(PermissionWord.Affirmative);
    expect(SpokenAnswers.detectPermissionResponse("el tiempo está nublado", "es")).toBe(PermissionWord.None);
  });

  it("a permission answer, with and without always on offer", () => {
    expect(SpokenAnswers.interpretPermission("siempre", "es", true)).toEqual(PermissionReply.Granted(true));
    // «Always» where it is not offered allows once, as on the iPhone.
    expect(SpokenAnswers.interpretPermission("siempre", "es", false)).toEqual(PermissionReply.Granted(false));
    expect(SpokenAnswers.interpretPermission("permitir", "es", true)).toEqual(PermissionReply.Granted(false));
    expect(SpokenAnswers.interpretPermission("cancela", "es", true)).toEqual(PermissionReply.Denied);
    expect(SpokenAnswers.interpretPermission("¿qué?", "es", true)).toEqual(PermissionReply.NotUnderstood);
  });

  it("an option by digit, by number word, inside a sentence, or by its label", () => {
    const labels = ["Rojo", "Verde", "Azul"];
    expect(SpokenAnswers.matchOptionLabel("1", labels)).toBe(0);
    expect(SpokenAnswers.matchOptionLabel("Dos.", labels)).toBe(1);
    expect(SpokenAnswers.matchOptionLabel("la tres", labels)).toBe(2);
    expect(SpokenAnswers.matchOptionLabel("number two", labels)).toBe(1);
    expect(SpokenAnswers.matchOptionLabel("azul", labels)).toBe(2);
    expect(SpokenAnswers.matchOptionLabel("el rojo, por favor", labels)).toBe(0);
    // The text inside a label also matches it.
    expect(SpokenAnswers.matchOptionLabel("verd", labels)).toBe(1);
  });

  it("a number out of range or nothing known is no option", () => {
    const labels = ["Rojo", "Verde"];
    expect(SpokenAnswers.matchOptionLabel("cinco", labels)).toBeNull();
    expect(SpokenAnswers.matchOptionLabel("0", labels)).toBeNull();
    expect(SpokenAnswers.matchOptionLabel("  ¿?  ", labels)).toBeNull();
    expect(SpokenAnswers.matchOptionLabel("ninguno", labels)).toBeNull();
  });

  it("spoken numbers in several languages", () => {
    expect(SpokenAnswers.parseSpokenNumber("tres")).toBe(3);
    expect(SpokenAnswers.parseSpokenNumber("vier")).toBe(4);
    expect(SpokenAnswers.parseSpokenNumber("два")).toBe(2);
    expect(SpokenAnswers.parseSpokenNumber("五")).toBe(5);
    expect(SpokenAnswers.parseSpokenNumber(" 12 ")).toBe(12);
    expect(SpokenAnswers.parseSpokenNumber("seis")).toBeNull();
  });

  it("a question answer tries the option first, then no and yes", () => {
    const labels = ["Sí, continúa", "No, para"];
    // «uno» is option 1, never the «no» inside it.
    expect(SpokenAnswers.interpretQuestion("uno", labels, "es", false)).toEqual(QuestionReply.Option(0));
    // A label that contains «no» is still that option.
    expect(SpokenAnswers.interpretQuestion("no, para", labels, "es", false)).toEqual(QuestionReply.Option(1));
    expect(SpokenAnswers.interpretQuestion("cancela", labels, "es", false)).toEqual(QuestionReply.Cancel);
    // After a part was answered «no» no longer cancels the question.
    expect(SpokenAnswers.interpretQuestion("cancela", labels, "es", true)).toEqual(QuestionReply.NotUnderstood);
    // «Yes» with no option picks the first.
    expect(SpokenAnswers.interpretQuestion("vale", ["Primero", "Segundo"], "es", true)).toEqual(QuestionReply.Option(0));
    expect(SpokenAnswers.interpretQuestion("hmm", ["Primero", "Segundo"], "es", false)).toEqual(QuestionReply.NotUnderstood);
  });

  it("the question is read with its options numbered", () => {
    expect(SpokenAnswers.questionPrompt("¿Qué color?", ["Rojo", "Verde"])).toBe("¿Qué color?\n\n1. Rojo.\n\n2. Verde.");
    // The agent's markdown goes, our numbers stay.
    expect(SpokenAnswers.questionPrompt("¿Qué **base** usamos?", ["*Postgres*", "`sqlite3`"])).toBe(
      "¿Qué base usamos?\n\n1. Postgres.\n\n2. sqlite3.",
    );
  });

  // Not in Android's test: an option is recognized as it was read, without its markdown.
  it("an option with markdown is recognized as it was read", () => {
    const labels = ["Usar **Postgres** 16", "`sqlite` local"];
    expect(SpokenAnswers.matchOptionLabel("usar postgres 16", labels)).toBe(0);
    expect(SpokenAnswers.matchOptionLabel("sqlite local", labels)).toBe(1);
    expect(SpokenAnswers.interpretQuestion("Usar Postgres 16.", labels, "es", false)).toEqual(QuestionReply.Option(0));
  });

  it("the vocabulary of a language holds its three kinds of answer", () => {
    const words = SpokenAnswers.vocabulary("es-ES");
    expect(words.includes("siempre") && words.includes("no") && words.includes("sí")).toBe(true);
    expect(SpokenAnswers.vocabulary("xx")).toContain("always");
  });

  it("the words of each language asked are the catalog's, and a language without words hears the English", () => {
    const english = SpokenCatalog.words("en")!;
    for (const language of ["es", "fr", "ja", "en", "xx"]) {
      const words = (SpokenCatalog.languages.includes(language) ? SpokenCatalog.words(language) : null) ?? english;
      expect(SpokenTable.words(language), language).toEqual(words);
      expect(SpokenAnswers.vocabulary(language), language).toEqual([...new Set([...words.always, ...words.negative, ...words.affirmative])]);
      for (const word of words.always) expect(SpokenAnswers.detectPermissionResponse(word, language), `${language} «${word}»`).toBe(PermissionWord.Always);
    }
    expect(SpokenAnswers.detectPermissionResponse("oui", "fr")).toBe(PermissionWord.Affirmative);
    expect(SpokenAnswers.detectPermissionResponse("いいえ", "ja")).toBe(PermissionWord.Negative);
    expect(SpokenAnswers.detectPermissionResponse("cancel", "xx")).toBe(PermissionWord.Negative);
    // A voice language without words of its own (Arabic) hears the English ones, then every other language's.
    expect(SpokenAnswers.detectPermissionResponse("yes", "ar")).toBe(PermissionWord.Affirmative);
    expect(SpokenAnswers.detectPermissionResponse("nein", "ar")).toBe(PermissionWord.Negative);
  });

  it("every language of the voice has the catalog's words, in the catalog's order, and so do the numbers", () => {
    expect(SpokenTable.languages).toEqual(SpokenCatalog.languages);
    for (const language of SpokenCatalog.languages) {
      const words = SpokenCatalog.words(language);
      expect(SpokenTable.hasWords(language), language).toBe(words !== null);
      if (words !== null) expect(SpokenTable.words(language), language).toEqual(words);
    }
    for (const [word, number] of SpokenCatalog.numbers()) expect(SpokenAnswers.parseSpokenNumber(word), word).toBe(number);
    // A word of Object's prototype is no number, and no language.
    expect(SpokenAnswers.parseSpokenNumber("constructor")).toBeNull();
    expect(SpokenTable.hasWords("constructor")).toBe(false);
  });
});
