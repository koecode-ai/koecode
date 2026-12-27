import { createTexts } from "@koe/texts";
import { describe, expect, it } from "vitest";

/* That every key has its text in both languages is the catalog's check (assets/texts, `texts check`). */
describe("shell texts", () => {
  it("come from the catalog in both languages", () => {
    const es = createTexts("es");
    expect(es.t("session_tab_files")).toBe("Archivos");
    expect(es.t("engines_this_computer")).toBe("Este equipo");
    expect(createTexts("en").t("quit_and_stop_sessions")).toBe("Quit and Stop the Sessions");
  });
});
