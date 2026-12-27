/* Android's `text/MarkdownTextTest.kt`: the agent's markdown read as plain text, with answers as Koe writes them — the
 * marks go, every word stays. */
import { describe, expect, it } from "vitest";
import { MarkdownText } from "../../src/index";

const plain = (text: string) => MarkdownText.plain(text);

describe("MarkdownTextTest", () => {
  it("emphasis loses its marks", () => {
    expect(plain("He revisado la rama y **está lista para integrar**. Solo falta que _la pruebes_ en el *Pixel*.")).toBe(
      "He revisado la rama y está lista para integrar. Solo falta que la pruebes en el Pixel.",
    );
    expect(plain("Es **muy _importante_** y ~~ya no~~ vale.")).toBe("Es muy importante y ya no vale.");
    expect(plain("__Hecho.__")).toBe("Hecho.");
  });

  it("headings, bullets, numbers and quotes lose their marks and keep their lines", () => {
    const koe = [
      "## Resumen del día",
      "Tienes tres sesiones abiertas:",
      "- **KoeCode**: trabajando en la voz.",
      "* Orbit Docs, esperando tu respuesta.",
      "1. Primero, prueba el APK.",
      "2) Después, dime si lo integro.",
      "- [x] El chat",
      "- [ ] La voz",
      "> Ojo: el emulador sigue encendido.",
    ].join("\n");
    expect(plain(koe).split("\n")).toEqual([
      "Resumen del día",
      "Tienes tres sesiones abiertas:",
      "KoeCode: trabajando en la voz.",
      "Orbit Docs, esperando tu respuesta.",
      "Primero, prueba el APK.",
      "Después, dime si lo integro.",
      "El chat",
      "La voz",
      "Ojo: el emulador sigue encendido.",
    ]);
  });

  it("code keeps its text without backticks or fences, and nothing in it reads as markdown", () => {
    expect(plain("Cambié `parse_args` en `main.kt` y el test **pasa**.")).toBe("Cambié parse_args en main.kt y el test pasa.");
    expect(plain("Usa ``a`b`` aquí.")).toBe("Usa a`b aquí.");
    expect(plain("Mira `**esto**`: `x = 2 * 3`")).toBe("Mira **esto**: x = 2 * 3");
    expect(plain("Lánzalo así:\n```bash\n./gradlew test --tests '*Voice*'\n# no es un título\n```\nY ya está.")).toBe(
      "Lánzalo así:\n./gradlew test --tests '*Voice*'\n# no es un título\nY ya está.",
    );
  });

  it("code between triple backticks on one line is inline code, not a fence", () => {
    expect(plain("```npm test```\nY luego **esto** y *aquello*.")).toBe("npm test\nY luego esto y aquello.");
  });

  it("a compact table separator and a link with parentheses read well", () => {
    expect(plain("|a|b|\n|:-|:-:|\n|1|2|")).toBe("a, b\n1, 2");
    expect(plain("Mira [Foo](https://es.wikipedia.org/wiki/Foo_(bar)).")).toBe("Mira Foo.");
  });

  it("a link or an image keeps its text, not its address", () => {
    expect(
      plain("Abrí [la tarea 19a5de80](https://koecode.app/tasks/19a5de80) y ![la captura del chat](shot.png)."),
    ).toBe("Abrí la tarea 19a5de80 y la captura del chat.");
  });

  it("a table reads as its cells, without separators or rules", () => {
    expect(plain("| Rama | Estado |\n|---|:---:|\n| android/chat | **aprobada** |\n\n---\nPor encima.")).toBe(
      "Rama, Estado\nandroid/chat, aprobada\n\nPor encima.",
    );
  });

  it("what is not markdown is left as it is", () => {
    const text =
      "snake_case_name, 2 * 3 * 4, a*b*c, el 50% de *, ~/KoeCode y si a < b > c, __init__.py, 2**10, src/**/*.kt y test/*.kt";
    expect(plain(text)).toBe(text);
    expect(plain("*")).toBe("*");
  });

  // Not in Android's test: a fence of tildes, and a text with no markdown at all comes back as it was.
  it("a tilde fence keeps its code, and plain text is unchanged", () => {
    expect(plain("Antes:\n~~~\n**no** es énfasis\n~~~\nDespués.")).toBe("Antes:\n**no** es énfasis\nDespués.");
    expect(plain("Hola. ¿Qué tal?\n\nAdiós.")).toBe("Hola. ¿Qué tal?\n\nAdiós.");
  });
});
