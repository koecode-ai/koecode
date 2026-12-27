import { readFileSync, readdirSync } from "node:fs";
import { join, relative, resolve } from "node:path";
import { describe, expect, it } from "vitest";

// The design tokens and the base layer are contracts for every stylesheet of the app: these tests hold their shape.
const desktop = resolve(import.meta.dirname, "..", "..", "..");
const theme = join(desktop, "packages/shell/src/theme");
const tokens = readFileSync(join(theme, "tokens.css"), "utf8");
const base = readFileSync(join(theme, "base.css"), "utf8");

const withoutComments = (css: string): string => css.replace(/\/\*[\s\S]*?\*\//g, "");

/** The tokens' base values: the first declaration of each (the `:root` block, before the rules that switch some). */
function tokenValues(css: string): Map<string, string> {
  const values = new Map<string, string>();
  for (const match of withoutComments(css).matchAll(/(--koe-[a-z0-9-]+)\s*:\s*([^;]+);/g)) {
    if (!values.has(match[1]!)) values.set(match[1]!, match[2]!.trim());
  }
  return values;
}

/** The declarations of the rule whose selector list is exactly `selector`. */
function ruleValues(css: string, selector: string): Map<string, string> {
  const values = new Map<string, string>();
  for (const rule of withoutComments(css).matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    if (rule[1]!.replace(/\s+/g, " ").trim() !== selector) continue;
    for (const match of rule[2]!.matchAll(/(--koe-[a-z0-9-]+)\s*:\s*([^;]+);/g)) values.set(match[1]!, match[2]!.trim());
  }
  return values;
}

function sourceFiles(dir: string, extensions: readonly string[]): string[] {
  return readdirSync(dir, { withFileTypes: true, recursive: true })
    .filter((entry) => entry.isFile() && extensions.some((extension) => entry.name.endsWith(extension)))
    .map((entry) => join(entry.parentPath, entry.name));
}

const packageSources = readdirSync(join(desktop, "packages"), { withFileTypes: true })
  .filter((entry) => entry.isDirectory())
  .flatMap((entry) => {
    const src = join(desktop, "packages", entry.name, "src");
    try {
      return sourceFiles(src, [".css", ".tsx", ".ts"]);
    } catch {
      return [];
    }
  });

describe("design tokens", () => {
  const values = tokenValues(tokens);

  it("preview a tab dropped on the panels as the accent at 18 % with 2 px of it at 70 % inside, drawn in one place", () => {
    expect(values.get("--koe-drop-preview-fill")).toBe("color-mix(in srgb, var(--koe-accent) 18%, transparent)");
    expect(values.get("--koe-shadow-drop-preview")).toBe("inset 0 0 0 2px color-mix(in srgb, var(--koe-accent) 70%, transparent)");
    const styles = withoutComments(readFileSync(join(theme, "..", "styles.css"), "utf8"));
    expect(styles.match(/var\(--koe-drop-preview-fill\)/g)).toHaveLength(1);
    expect(styles).toContain(".koe-panel-drop { position: absolute; inset: 0; pointer-events: none; }");
  });

  it("keep a divider's grab zone clear of the panels' content, the native page included: the panels leave around it what the zone reaches, and the whole zone has the resize cursor", () => {
    expect(values.get("--koe-divider-reach")).toBe("5px");
    const styles = withoutComments(readFileSync(join(theme, "..", "styles.css"), "utf8")).replace(/\s+/g, " ");
    expect(styles).toContain('.koe-separator[aria-orientation="vertical"] { width: 1px; cursor: col-resize; padding: 0 var(--koe-divider-reach); margin: 0 calc(var(--koe-divider-reach) * -1);');
    expect(styles).toContain('.koe-separator[aria-orientation="horizontal"] { height: 1px; cursor: row-resize; padding: var(--koe-divider-reach) 0; margin: calc(var(--koe-divider-reach) * -1) 0;');
    expect(styles).toContain(".koe-panel[data-framed] { padding: var(--koe-divider-reach); }");
  });

  it("give every menu the system's icons and highlight: the Mac's and Windows' with icons, GNOME's without; a soft highlight but on the Mac", () => {
    expect(values.get("--koe-menu-icon-display")).toBe("inline-flex");
    expect(values.get("--koe-menu-highlight")).toBe("var(--koe-accent-fill)");
    const linux = ruleValues(tokens, ':root[data-window-os="linux"]');
    expect(linux.get("--koe-menu-icon-display")).toBe("none");
    expect(linux.get("--koe-menu-highlight")).toBe("color-mix(in srgb, currentColor 7%, transparent)");
    const windows = ruleValues(tokens, ':root[data-window-os="windows"]');
    expect(windows.get("--koe-menu-icon-display")).toBeUndefined();
    expect(windows.get("--koe-menu-highlight")).toBe("light-dark(rgb(0 0 0 / 0.0373), rgb(255 255 255 / 0.0605))");
    // The menu piece reads them: its icons' column and its highlight, the accent's white text only on the Mac.
    const menu = withoutComments(readFileSync(join(theme, "..", "ui", "Menu.css"), "utf8")).replace(/\s+/g, " ");
    expect(menu).toContain(".koe-ui-menu[data-icons] .koe-ui-menu-icon { display: var(--koe-menu-icon-display); }");
    expect(menu).toContain(".koe-ui-menu-item:focus { background: var(--koe-menu-highlight); }");
    expect(menu).toContain(':root:not([data-window-os="windows"], [data-window-os="linux"]) .koe-ui-menu-item:focus { color: var(--koe-text-on-accent); }');
  });

  it("let the window's effect show through the sidebar card only where there is one", () => {
    const effect = ruleValues(tokens, ':root[data-window-effect="vibrancy"], :root[data-window-effect="mica"]');
    const tint = effect.get("--koe-sidebar-bg");
    expect(tint).toMatch(/^light-dark\(rgb\(.+ \/ 0\.\d+\), rgb\(.+ \/ 0\.\d+\)\)$/);
    expect(ruleValues(tokens, ':root[data-window-effect="none"]').size).toBe(0);
  });

  it("follow color-scheme: every colour that differs between themes uses light-dark()", () => {
    expect(withoutComments(tokens)).toMatch(/color-scheme:\s*light dark;/);
    expect(withoutComments(tokens)).not.toMatch(/prefers-color-scheme/);
  });

  it("follow the app's Appearance setting in a stylesheet too, for the build's light-dark() polyfill", () => {
    const css = withoutComments(tokens);
    expect(css).toMatch(/:root\[data-theme="light"\]\s*\{\s*color-scheme:\s*light;\s*\}/);
    expect(css).toMatch(/:root\[data-theme="dark"\]\s*\{\s*color-scheme:\s*dark;\s*\}/);
  });

  it("resolve every token name the packages use", () => {
    // Feature-local custom properties (a tint set on an element) are defined where they are used: in CSS
    // (`--koe-x: …`) or in an inline style object, whose key is quoted (`{ "--koe-x": … }`).
    const local = new Set<string>();
    for (const file of packageSources) {
      if (file.startsWith(theme)) continue;
      for (const match of readFileSync(file, "utf8").matchAll(/(--koe-[a-z0-9-]+)["'`]?\s*:/g)) local.add(match[1]!);
    }
    const missing: string[] = [];
    for (const file of packageSources) {
      for (const match of readFileSync(file, "utf8").matchAll(/var\((--koe-[a-z0-9-]+)(\$?)/g)) {
        // A name built in a template string (`var(--koe-system-${colour})`) is checked where it is built.
        if (match[2] === "$") continue;
        const name = match[1]!;
        if (!values.has(name) && !local.has(name)) missing.push(`${relative(desktop, file)}: ${name}`);
      }
    }
    expect(missing).toEqual([]);
  });

  it("are defined only in tokens.css", () => {
    const defined = Object.keys(Object.fromEntries(values));
    const twice: string[] = [];
    for (const file of packageSources) {
      if (file.startsWith(theme) || !file.endsWith(".css")) continue;
      const css = withoutComments(readFileSync(file, "utf8"));
      for (const name of defined) {
        if (new RegExp(`${name}\\s*:`).test(css)) twice.push(`${relative(desktop, file)}: ${name}`);
      }
    }
    expect(twice).toEqual([]);
  });
});

describe("base layer", () => {
  it("declares the layer order before any rule", () => {
    expect(withoutComments(base).trim().startsWith("@layer koe-base, koe-ui;")).toBe(true);
  });

  it("puts every rule inside the koe-base layer", () => {
    const body = withoutComments(base).trim().replace("@layer koe-base, koe-ui;", "").trim();
    expect(body.startsWith("@layer koe-base {")).toBe(true);
    expect(body.endsWith("}")).toBe(true);
    // One top-level block: the braces close only at the very end.
    let depth = 0;
    for (let index = 0; index < body.length; index += 1) {
      if (body[index] === "{") depth += 1;
      if (body[index] === "}") {
        depth -= 1;
        if (depth === 0) expect(index).toBe(body.length - 1);
      }
    }
  });

  it("styles the bare controls and the keyboard focus", () => {
    const css = withoutComments(base);
    for (const selector of [
      /\n\s*button \{/,
      /\n\s*textarea \{/,
      /select:where\(/,
      /\n\s*progress \{/,
      /input\[type="checkbox"\]\[role="switch"\] \{/,
      /:focus-visible \{/,
    ]) {
      expect(css).toMatch(selector);
    }
    expect(css).toMatch(/outline:\s*var\(--koe-focus-ring-width\) solid var\(--koe-focus-ring-color\)/);
  });

  it("never fixes the height of a button", () => {
    const button = withoutComments(base).match(/\n\s*button \{([^}]*)\}/)?.[1] ?? "";
    expect(button).not.toMatch(/(^|[\s;])(min-)?height\s*:/);
  });
});

describe("app entry", () => {
  it("loads the tokens, then the base layer, before any other import", () => {
    const entry = readFileSync(join(desktop, "app/src/main.tsx"), "utf8");
    const imports = [...entry.matchAll(/^import .*$/gm)].map((match) => match[0]);
    expect(imports.slice(0, 2)).toEqual([
      'import "@koe/shell/theme/tokens.css";',
      'import "@koe/shell/theme/base.css";',
    ]);
  });
});
