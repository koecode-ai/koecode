import { describe, expect, it } from "vitest";
import { parseMarkdown } from "../src/common/Markdown";
describe("Markdown", () => {
  it("reads headings, paragraphs, lists with checkboxes, code, quotes, tables and rules", () => {
    const blocks = parseMarkdown(
      [
        "# Título",
        "Un párrafo",
        "que sigue.",
        "",
        "- [x] hecho",
        "- [ ] por hacer",
        "  - anidado",
        "",
        "1. uno",
        "2. dos",
        "",
        "```ts",
        "const a = 1;",
        "```",
        "> cita",
        "",
        "| A | B |",
        "|---|--:|",
        "| 1 | 2 |",
        "",
        "---",
      ].join("\n"),
    );
    expect(blocks.map((block) => block.kind)).toEqual(["heading", "paragraph", "list", "list", "code", "quote", "table", "rule"]);
    const tasks = blocks[2];
    expect(tasks?.kind === "list" && tasks.items.map((item) => item.checked)).toEqual([true, false]);
    expect(tasks?.kind === "list" && tasks.items[1]?.blocks.map((block) => block.kind)).toEqual(["paragraph", "list"]);
    const table = blocks[6];
    expect(table?.kind === "table" && [table.header, table.align, table.rows]).toEqual([["A", "B"], [undefined, "right"], [["1", "2"]]]);
    expect(blocks[1]).toEqual({ kind: "paragraph", text: "Un párrafo\nque sigue." });
  });
});
