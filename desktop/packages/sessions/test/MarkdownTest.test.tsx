/* The agent's markdown: what each block and inline form becomes, and nothing unsafe as a link. */
import { cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { renderPrompt } from "../src/chat/Markdown";
import { Markdown, openableHref, parseMarkdown, safeHref } from "../src/index";

afterEach(cleanup);

const paint = (text: string): HTMLElement => render(<Markdown text={text} />).container.querySelector(".koe-markdown") as HTMLElement;

describe("MarkdownTest", () => {
  it("a single line break is kept inside its paragraph; a blank line starts another", () => {
    expect(parseMarkdown("uno\ndos\n\ntres")).toEqual([
      { kind: "paragraph", lines: ["uno", "dos"] },
      { kind: "paragraph", lines: ["tres"] },
    ]);
    const html = paint("uno\ndos");
    expect(html.querySelectorAll("p")).toHaveLength(1);
    expect(html.querySelectorAll("br")).toHaveLength(1);
  });

  it("only formats inline code in prompts", () => {
    const { container } = render(<span>{renderPrompt("**Run** `npm test`")}</span>);
    expect(container.textContent).toBe("**Run** npm test");
    expect(container.querySelector("code")?.textContent).toBe("npm test");
  });

  it("aligns header and body, including a short last row", () => {
    const table = paint("| A | B | C |\n| :- | :-: | --: |\n| x | y |");
    for (const tag of ["th", "td"]) {
      expect(Array.from(table.querySelectorAll<HTMLElement>(tag), cell => cell.style.textAlign)).toEqual(["left", "center", "right"]);
    }
  });

  it("nests at the parent text column and returns to siblings at each depth", () => {
    const html = paint("- one\n  - two\n    - three\n  - four\n- five");
    expect(html.querySelectorAll(":scope > ul > li")).toHaveLength(2);
    expect(html.querySelectorAll("ul > li > ul > li > ul > li")).toHaveLength(1);
    expect(html.querySelector("ul ul ul")?.textContent).toBe("three");
    expect(html.querySelector(":scope > ul > li > ul > li:last-child")?.textContent).toBe("four");
  });

  it("counts ordered digits, punctuation, leading indent and marker padding", () => {
    const html = paint("  10)  ten\n       1. inner\n          - child\n  11) next\n      - last");
    expect(html.querySelector("ol")?.start).toBe(10);
    expect(html.querySelector("ol ol ul li")?.textContent).toBe("child");
    expect(html.querySelector(":scope > ol > li:last-child > ul")?.textContent).toBe("last");
    expect(paint("10. ten\n   11. sibling").querySelectorAll(":scope > ol > li")).toHaveLength(2);
    expect(paint("- one\n\n  1. nested\n\n- two").querySelector("ul ol li")?.textContent).toBe("nested");
  });

  it("names read-only task checkboxes from the item, excluding nested lists", () => {
    const html = paint("- [x] **Build**\n  - [ ] Deploy\n- [X] Done\n- [x]literal\n- ordinary");
    const tasks = within(html);
    const build = tasks.getByRole("checkbox", { name: "Build", checked: true });
    const deploy = tasks.getByRole("checkbox", { name: "Deploy", checked: false });
    expect(tasks.getAllByRole("checkbox")).toHaveLength(3);
    expect(build.getAttribute("aria-readonly")).toBe("true");
    fireEvent.click(deploy);
    expect(deploy.getAttribute("aria-checked")).toBe("false");
    expect(html.querySelectorAll("li.koe-md-task")).toHaveLength(3);
    expect(html.textContent).toContain("[x]literal");
    expect(paint("1. [x] ordered").querySelector("ol [role=checkbox]")).not.toBeNull();
  });

  it("headings, lists, quotes, code blocks, tables and rules", () => {
    const blocks = parseMarkdown("# Título\n- a\n- b\n1. uno\n2. dos\n> cita\n```go\nfmt.Println()\n```\n| A | B |\n|---|---|\n| 1 | 2 |\n---");
    expect(blocks.map((block) => block.kind)).toEqual(["heading", "list", "list", "quote", "code", "table", "rule"]);
    expect(blocks[4]).toEqual({ kind: "code", language: "go", text: "fmt.Println()" });
    expect(blocks[5]).toEqual({ kind: "table", alignments: ["left", "left"], header: ["A", "B"], rows: [["1", "2"]] });
    const html = paint("1. uno\n2. dos\n\n| A | B |\n|---|---|\n| 1 | 2 |");
    expect([...html.querySelectorAll("ol li")].map((li) => li.textContent)).toEqual(["uno", "dos"]);
    expect([...html.querySelectorAll("td")].map((td) => td.textContent)).toEqual(["1", "2"]);
  });

  it("a code block keeps its text as it is, markdown included", () => {
    const html = paint("```\n**no** <b>x</b>\n```");
    expect(html.querySelector("pre code")?.textContent).toBe("**no** <b>x</b>");
    expect(html.querySelector("strong")).toBeNull();
    expect(html.querySelector("b")).toBeNull();
  });

  it("inline code, bold, italics and strikethrough; snake_case words stay as they are", () => {
    const html = paint("`a*b*` **negrita** *cursiva* _otra_ ~~tachado~~ snake_case_name");
    expect(html.querySelector("code")?.textContent).toBe("a*b*");
    expect(html.querySelector("strong")?.textContent).toBe("negrita");
    expect([...html.querySelectorAll("em")].map((em) => em.textContent)).toEqual(["cursiva", "otra"]);
    expect(html.querySelector("del")?.textContent).toBe("tachado");
    expect(html.textContent).toContain("snake_case_name");
  });

  it("only http, https and mailto become links; HTML in the text stays text", () => {
    expect(safeHref("https://koecode.ai")).toBe("https://koecode.ai");
    expect(safeHref("javascript:alert(1)")).toBeNull();
    expect(safeHref("file:///etc/passwd")).toBeNull();
    const html = paint("[bien](https://a.dev) [mal](javascript:alert(1)) <img src=x onerror=alert(1)> https://b.dev/x.");
    expect([...html.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual(["https://a.dev", "https://b.dev/x"]);
    expect(html.querySelector("img")).toBeNull();
    expect(html.textContent).toContain("<img src=x onerror=alert(1)>");
  });

  it("a click on a link never moves the window: an http or https one goes to the system's browser", () => {
    const opened: string[] = [];
    const html = render(<Markdown text="[docs](https://koecode.ai/docs) <mailto:a@b.c> http://localhost:3000" openLink={(url) => opened.push(url)} />).container;
    const links = [...html.querySelectorAll("a")];
    expect(links.map((a) => a.getAttribute("href"))).toEqual(["https://koecode.ai/docs", "mailto:a@b.c", "http://localhost:3000"]);
    // fireEvent returns false when the default was prevented.
    expect(links.map((a) => fireEvent.click(a))).toEqual([false, false, false]);
    expect(opened).toEqual(["https://koecode.ai/docs", "http://localhost:3000"]);
    expect(openableHref("mailto:a@b.c")).toBeNull();
    expect(openableHref(null)).toBeNull();
  });
});

it("parses a 5000-line file as a single document", () => {
  const source = "# Title\n\n- [x] Done\n- Item\n\n".repeat(1000);
  const started = performance.now();
  const blocks = parseMarkdown(source);
  console.info("Markdown 5000 lines (ms)", performance.now() - started);
  expect(blocks).toHaveLength(2000);
});
