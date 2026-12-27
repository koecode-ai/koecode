import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import {
  checkLiterals,
  knownTokens,
  literalsOf,
  styleSheets,
  treeLiterals,
} from "../css-literals.ts";

const literals = (css: string) => literalsOf("x.css", css).map((l) => l.literal);

describe("the stylesheets have no literal colours, font sizes, radii or shadows, nor undefined tokens", () => {
  it("passes on the tree as it is", () => {
    expect(checkLiterals(treeLiterals())).toEqual([]);
  });

  it("reads every package's sheets, the shell's frame rules among them, and not the theme", () => {
    const sheets = styleSheets();
    expect(sheets).toContain("packages/shell/src/styles.css");
    expect(sheets).toContain("packages/sessions/src/chat/chat.css");
    expect(sheets.filter((file) => file.startsWith("packages/shell/src/theme/"))).toEqual([]);
  });

  it("knows the theme's tokens and the names the code sets inline", () => {
    const known = knownTokens();
    expect(known.has("--koe-accent")).toBe(true);
    expect(known.has("--koe-radius-md")).toBe(true);
    // Set inline by the shared controls (ui/types.ts tintStyle) and by the icon (icons/Icon.tsx).
    expect(known.has("--koe-ui-tint")).toBe(true);
    expect(known.has("--koe-icon-stroke")).toBe(true);
    expect(known.has("--koe-undefined-name")).toBe(false);
  });
});

describe("what counts as a literal", () => {
  it("hex colours of 3, 4, 6 and 8 digits, in lower case", () => {
    expect(literals(".a { color: #FFF; background: #12345678; border-color: #abcd; fill: #A1B2C3; }")).toEqual([
      "#fff",
      "#12345678",
      "#abcd",
      "#a1b2c3",
    ]);
  });

  it("rgb, rgba, hsl and hsla, with their spaces collapsed, also as var() fallbacks", () => {
    expect(
      literals(
        ".a { background: rgb( 0  0 0 /0.2 ); color: RGBA(1,2,3,.5); border-color: hsl(10 20% 30%); outline-color: hsla(1, 2%, 3%, 0.4); }",
      ),
    ).toEqual(["rgb(0 0 0 / 0.2)", "rgba(1, 2, 3, .5)", "hsl(10 20% 30%)", "hsla(1, 2%, 3%, 0.4)"]);
    expect(literals(".a { color: var(--koe-text, #fff); box-shadow: 0 1px 2px var(--x, rgb(0 0 0 / 0.3)); }")).toEqual([
      "#fff",
      "box-shadow:1px",
      "box-shadow:2px",
      "rgb(0 0 0 / 0.3)",
    ]);
  });

  it("px font sizes, in font-size and in the font shorthand (not its line height)", () => {
    expect(literals(".a { font-size: 12px; } .b { font: 600 13.5px/16px var(--koe-font-ui); } .c { font: 12px x; }")).toEqual([
      "font-size:12px",
      "font-size:13.5px",
      "font-size:12px",
    ]);
  });

  it("not tokens, color-mix with transparent, currentColor, named colours, other px, selectors, urls or comments", () => {
    expect(
      literals(
        [
          "#main, .a:hover { color: var(--koe-text); background: color-mix(in srgb, var(--koe-accent) 15%, transparent); }",
          ".b { fill: currentColor; color: white; outline: none; width: 12px; padding: 4px 8px; font-size: var(--koe-text-body); }",
          ".c { font: inherit; background: url(#gradient); mask: url('data:image/svg+xml;utf8,<svg fill=\"%23fff\"/>'); }",
          "/* color: #123456; font-size: 12px; */",
          "@media (max-width: 600px) { .d { gap: 2px; } }",
        ].join("\n"),
      ),
    ).toEqual([]);
  });

  it("lengths in a radius, but not a pill, a percentage, 0 or a token", () => {
    expect(
      literals(
        [
          ".a { border-radius: 7px; } .b { border-top-left-radius: 0.5em; border-radius: 0 0 4px 4px; }",
          ".c { border-radius: 999px; } .d { border-radius: 50%; } .e { border-radius: 0; }",
          ".f { border-radius: var(--koe-radius-md); } .g { border-radius: calc(var(--koe-radius-sm) - var(--koe-space-1) / 2); }",
          ".h { border-radius: var(--koe-radius-x, 6px); }",
        ].join("\n"),
      ),
    ).toEqual(["border-radius:7px", "border-top-left-radius:0.5em", "border-radius:4px", "border-radius:4px", "border-radius:6px"]);
  });

  it("lengths other than 0 in a box-shadow, negative ones too, but not none or tokens", () => {
    expect(
      literals(
        [
          ".a { box-shadow: 0 2px 4px var(--koe-text); }",
          ".b { box-shadow: inset 0 -1px 0 var(--koe-separator); }",
          ".c { box-shadow: none; } .d { box-shadow: var(--koe-shadow-card), var(--koe-shadow-outline); }",
          ".e { box-shadow: 0 0 0 var(--koe-focus-ring-width) var(--koe-accent); }",
        ].join("\n"),
      ),
    ).toEqual(["box-shadow:2px", "box-shadow:4px", "box-shadow:-1px"]);
  });

  it("a var(--koe-…) not known nor declared in the same sheet, when the known names are given", () => {
    const known = new Set(["--koe-text"]);
    const css = ".a { --koe-local: 1px; color: var(--koe-text); width: var(--koe-local); background: var( --koe-nope, var(--koe-text)); }";
    expect(literalsOf("x.css", css, known).map((l) => l.literal)).toEqual(["var(--koe-nope)"]);
    expect(literalsOf("x.css", css).map((l) => l.literal)).toEqual([]);
    // Not a token of the window: other custom properties are the sheet's business.
    expect(literalsOf("x.css", ".a { color: var(--xterm-x); }", known)).toEqual([]);
  });

  it("names the line of each literal", () => {
    expect(literalsOf("x.css", "/* a\n comment */\n.a {\n  color: #123456;\n}\n.b { font: 12px x; }").map((l) => l.line)).toEqual([4, 6]);
  });
});

describe("the check on a small tree", () => {
  let root: string | undefined;
  afterEach(() => {
    if (root) rmSync(root, { recursive: true, force: true });
    root = undefined;
  });

  function smallTree(): string {
    root = mkdtempSync(join(tmpdir(), "koe-css-literals-"));
    mkdirSync(join(root, "packages/shell/src/theme"), { recursive: true });
    writeFileSync(join(root, "packages/shell/src/theme/tokens.css"), ":root { --koe-text: #111; }");
    mkdirSync(join(root, "packages/sessions/src/chat"), { recursive: true });
    writeFileSync(join(root, "packages/sessions/src/chat/chat.css"), ".chat { color: var(--koe-text); }");
    return root;
  }

  function edit(tree: string, file: string, change: (css: string) => string) {
    writeFileSync(join(tree, file), change(readFileSync(join(tree, file), "utf8")));
  }

  it("fails on a new colour or font size in any sheet, naming the file, the line and the literal", () => {
    const tree = smallTree();
    const file = "packages/sessions/src/chat/chat.css";
    const lines = readFileSync(join(tree, file), "utf8").split("\n").length;
    edit(tree, file, (css) => `${css}\n.koe-new { color: #123456; }\n.koe-new2 { background: rgb(0 0 0 / 0.2); font: 12px x; }\n`);
    const problems = checkLiterals(treeLiterals(tree));
    expect(problems).toContainEqual(expect.stringMatching(new RegExp(`^${file}:${lines + 1}: literal #123456`)));
    expect(problems).toContainEqual(expect.stringMatching(new RegExp(`^${file}:${lines + 2}: literal rgb\\(0 0 0 / 0\\.2\\)`)));
    expect(problems.some((p) => p.startsWith(`${file}:`) && p.includes("font-size:12px"))).toBe(true);
  });

  it("fails on a new literal in a new sheet, and allows any in the theme", () => {
    const tree = smallTree();
    writeFileSync(join(tree, "packages/shell/src/theme/extra.css"), ":root { --x: #fff; font-size: 12px; border-radius: 7px; box-shadow: 0 2px 4px #000; }");
    mkdirSync(join(tree, "packages/voice/src/extra"), { recursive: true });
    writeFileSync(join(tree, "packages/voice/src/extra/extra.css"), ".a {\n  font-size: 11px;\n}");
    expect(checkLiterals(treeLiterals(tree))).toEqual([
      "packages/voice/src/extra/extra.css:2: literal font-size:11px: use a token of packages/shell/src/theme/tokens.css",
    ]);
  });

  it("fails on a new radius, shadow or undefined token in a feature sheet, naming the file, the line and the value", () => {
    const tree = smallTree();
    const file = "packages/sessions/src/chat/chat.css";
    const lines = readFileSync(join(tree, file), "utf8").split("\n").length;
    edit(tree, file, (css) => `${css}\n.koe-new { border-radius: 7px; }\n.koe-new2 { box-shadow: 0 2px 4px var(--koe-text); }\n.koe-new3 { color: var(--koe-undefined-name); }\n`);
    expect(checkLiterals(treeLiterals(tree))).toEqual([
      `${file}:${lines + 1}: literal border-radius:7px: use a token of packages/shell/src/theme/tokens.css`,
      `${file}:${lines + 2}: literal box-shadow:2px: use a token of packages/shell/src/theme/tokens.css`,
      `${file}:${lines + 2}: literal box-shadow:4px: use a token of packages/shell/src/theme/tokens.css`,
      `${file}:${lines + 3}: undefined token var(--koe-undefined-name): not in packages/shell/src/theme/, this sheet or the code`,
    ]);
  });

  it("passes a pill, 0 and tokens, a token of a new theme file, one declared in the sheet and one set inline by the code", () => {
    const tree = smallTree();
    const file = "packages/sessions/src/chat/chat.css";
    writeFileSync(join(tree, "packages/shell/src/theme/extra.css"), ":root { --koe-extra: 3px; }");
    mkdirSync(join(tree, "packages/sessions/src/extra"), { recursive: true });
    writeFileSync(join(tree, "packages/sessions/src/extra/inline.tsx"), 'export const style = { "--koe-inline-width": "12px" };');
    edit(
      tree,
      file,
      (css) =>
        `${css}\n.koe-ok { --koe-ok-local: 1px; border-radius: 999px; box-shadow: 0 0 0 0 transparent; width: var(--koe-ok-local); }\n` +
        `.koe-ok2 { border-radius: 50%; padding: var(--koe-extra); max-width: var(--koe-inline-width); }\n`,
    );
    expect(checkLiterals(treeLiterals(tree))).toEqual([]);
  });
});
