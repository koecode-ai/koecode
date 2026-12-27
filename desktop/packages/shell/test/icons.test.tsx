// The window's icons: `Icon` by SF Symbol name (drawn with Lucide) and `FileIcon` with the Mac's file tables.
import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { FileIcon, type IconName, Icon, SourceIcon, type SymbolName, fileIconName, fileIconUrl, iconKey } from "../src/index";
import { FALLBACK_GLYPH, ICON_KNOCKOUT_CLASS, SYMBOLS } from "../src/icons/symbols";

afterEach(cleanup);

function svgOf(node: React.ReactElement): SVGSVGElement {
  const { container } = render(node);
  const svg = container.querySelector("svg");
  if (!svg) throw new Error("no svg drawn");
  return svg;
}


/** `*.fill` symbols drawn outlined, since filling them would hide the mark inside their outline. */
const OUTLINED_FILLS = new Set([
  "exclamationmark.triangle.fill",
  "checkmark.seal.fill",
  "arrow.clockwise.circle.fill",
  "exclamationmark.circle.fill",
]);

describe("Icon", () => {
  it("maps every key to a Lucide component", () => {
    for (const [name, glyph] of Object.entries(SYMBOLS)) {
      expect(glyph, name).toBeTruthy();
      expect((glyph as { $$typeof?: symbol }).$$typeof, name).toBe(Symbol.for("react.forward_ref"));
      expect(glyph, name).not.toBe(FALLBACK_GLYPH);
    }
  });

  it("draws each symbol as a decorative Lucide svg in currentColor, 16 px unless said", () => {
    for (const name of Object.keys(SYMBOLS) as SymbolName[]) {
      const svg = svgOf(<Icon name={name} />);
      expect(svg.getAttribute("data-icon"), name).toBe(name);
      expect(svg.getAttribute("aria-hidden"), name).toBe("true");
      expect(svg.getAttribute("stroke"), name).toBe("currentColor");
      expect(svg.getAttribute("width"), name).toBe("16");
      expect(svg.getAttribute("height"), name).toBe("16");
      expect(svg.classList.contains("koe-icon"), name).toBe(true);
      expect(svg.hasAttribute("data-missing"), name).toBe(false);
      expect(svg.children.length, name).toBeGreaterThan(0);
      cleanup();
    }
  });

  it("keeps the same visual stroke at every size, one width per weight", () => {
    // The box shows the middle 20 units of Lucide's 24 (ICON_OPTICAL_SCALE 1.2): 1.5 px at 16 px is 1.875 units, at
    // 32 px 0.9375.
    expect(Number(svgOf(<Icon name="gearshape" />).getAttribute("stroke-width"))).toBeCloseTo(1.875);
    cleanup();
    expect(Number(svgOf(<Icon name="gearshape" size={32} />).getAttribute("stroke-width"))).toBeCloseTo(0.9375);
    cleanup();
    const big = svgOf(<Icon name="gearshape" size={26} />);
    expect(big.getAttribute("width")).toBe("26");
    cleanup();
    expect(Number(svgOf(<Icon name="gearshape" weight="semibold" />).getAttribute("stroke-width"))).toBeCloseTo(2.5);
  });

  it("draws the glyph 20 % bigger than Lucide in the same box, as an SF Symbol overflows its point size", () => {
    const svg = svgOf(<Icon name="xmark.circle" size={13} />);
    expect([svg.getAttribute("width"), svg.getAttribute("height")]).toEqual(["13", "13"]);
    expect(svg.getAttribute("viewBox")).toBe("2 2 20 20");
    expect(svg.style.overflow).toBe("visible");
  });

  it("fills the *.fill symbols and only them, but those with a mark inside their outline", () => {
    for (const name of Object.keys(SYMBOLS) as SymbolName[]) {
      const fill = svgOf(<Icon name={name} />).getAttribute("fill");
      expect(fill, name).toBe(name.endsWith(".fill") && !OUTLINED_FILLS.has(name) ? "currentColor" : "none");
      cleanup();
    }
  });

  it("cuts the mark out of a filled circle symbol and keeps the line weight of a glyph drawn inside a circle", () => {
    for (const name of ["checkmark.circle.fill", "xmark.circle.fill", "questionmark.circle.fill"] as const) {
      const svg = svgOf(<Icon name={name} />);
      expect(svg.querySelector("circle"), name).not.toBeNull();
      expect(svg.querySelectorAll(`.${ICON_KNOCKOUT_CLASS}`).length, name).toBeGreaterThan(0);
      cleanup();
    }
    const svg = svgOf(<Icon name="mic.circle" size={70} />);
    expect(Number(svg.style.getPropertyValue("--koe-icon-stroke"))).toBeCloseTo((1.5 * 20) / 70);
    const inner = svg.querySelector("rect");
    expect(inner?.getAttribute("transform")).toContain("scale(0.5)");
    expect(inner?.getAttribute("style")).toContain("var(--koe-icon-stroke) * 2");
  });

  it("adds the caller's class", () => {
    expect(svgOf(<Icon name="plus" className="extra" />).getAttribute("class")).toContain("koe-icon extra");
  });

  it("draws every waveform as the SF's vertical bars, never a zigzag line", () => {
    const pathsOf = (name: "waveform" | "waveform.circle") => {
      const paths = [...svgOf(<Icon name={name} />).querySelectorAll("path")].map((path) => path.getAttribute("d"));
      cleanup();
      return paths;
    };
    const bars = pathsOf("waveform");
    // Straight vertical strokes only, the same in the circle.
    expect(bars.every((d) => d !== null && /^M[\d.]+ [\d.]+v[\d.]+$/.test(d))).toBe(true);
    const circled = pathsOf("waveform.circle");
    expect(circled).toEqual(expect.arrayContaining(bars));
    expect(circled.filter((d) => d !== null && /[aAcCqQsS]/.test(d))).toEqual([]);
  });

  it("draws the waveform as the Mac's chat bar does at 16 pt medium: six bars 2.7 apart, centred, of its lengths", () => {
    // Measured on the Mac's chat bar (apple/Shared/Views/ChatBar.swift, `Metrics.voiceGlyph`): each bar end to end, round
    // ends included, in points. At 16 px the box shows 20 of the grid's units (`ICON_OPTICAL_SCALE`), 1.25 a pixel.
    const MAC_LENGTHS = [4, 10.5, 16.5, 8.5, 13, 5.5];
    const UNITS_PER_PX = 20 / 16;
    const svg = svgOf(<Icon name="waveform" />);
    const stroke = Number(svg.getAttribute("stroke-width"));
    expect(svg.getAttribute("stroke-linecap")).toBe("round");
    const bars = [...svg.querySelectorAll("path")].map((path) => {
      const [, x, y, length] = /^M([\d.]+) ([\d.]+)v([\d.]+)$/.exec(path.getAttribute("d") ?? "") ?? [];
      return { x: Number(x), top: Number(y), length: Number(length) };
    });
    expect(bars).toHaveLength(6);
    for (const [i, bar] of bars.entries()) {
      // Centred on the grid's middle line, and as long as the Mac's once the round ends add the stroke back.
      expect(bar.top + bar.length / 2, `bar ${i}`).toBeCloseTo(12, 5);
      expect((bar.length + stroke) / UNITS_PER_PX, `bar ${i}`).toBeCloseTo(MAC_LENGTHS[i]!, 0);
      if (i > 0) expect((bar.x - bars[i - 1]!.x) / UNITS_PER_PX, `gap before bar ${i}`).toBeCloseTo(2.7, 1);
    }
    // Centred across: the outer bars as far from the middle on each side.
    expect((bars[0]!.x + bars[5]!.x) / 2).toBeCloseTo(12, 5);
  });

  it("the settings gear is the SF gearshape, not a sun", () => {
    const gear = svgOf(<Icon name="gearshape" />);
    expect(gear.getAttribute("data-icon")).toBe("gearshape");
    expect(gear.getAttribute("class")).toContain("lucide-settings");
  });

  it("draws a neutral dashed square for an unknown name at runtime, and does not throw", () => {
    for (const name of ["no.such.symbol", "constructor", "toString", ""]) {
      const svg = svgOf(<Icon name={name as IconName} size={20} />);
      expect(svg.getAttribute("data-icon"), name).toBe(name);
      expect(svg.getAttribute("data-missing"), name).toBe("true");
      expect(svg.getAttribute("class"), name).toContain("lucide-square-dashed");
      expect(svg.getAttribute("width"), name).toBe("20");
      cleanup();
    }
  });

  it("rejects an unknown name at compile time", () => {
    // @ts-expect-error: not an SF Symbol of the map nor an old name.
    const element = <Icon name="gear.fill" />;
    expect(element).toBeTruthy();
  });
});

describe("FileIcon", () => {
  function imgOf(node: React.ReactElement): HTMLImageElement {
    const { container } = render(node);
    const img = container.querySelector("img");
    if (!img) throw new Error("no img drawn");
    return img;
  }

  it("picks the Mac's icon: the whole name first, then the extension, else default_file", () => {
    const cases: Readonly<Record<string, string>> = {
      "Dockerfile": "file_type_docker",
      "docker-compose.yml": "file_type_docker",
      "Makefile": "file_type_config",
      ".gitignore": "file_type_git",
      ".env": "file_type_dotenv",
      ".env.local": "file_type_dotenv",
      "package.json": "file_type_npm",
      "LICENSE": "file_type_license",
      "babel.config.js": "file_type_babel",
      "App.swift": "file_type_swift",
      "main.TSX": "file_type_reactts",
      "index.ts": "file_type_typescript",
      "tsconfig.json": "file_type_json",
      "README.md": "file_type_markdown",
      "archive.tar.gz": "file_type_binary",
      "notes": "default_file",
      ".hidden": "default_file",
      "trailing.": "default_file",
      "unknown.xyz": "default_file",
      "constructor": "default_file",
      "a.constructor": "default_file",
      "src/app/Main.kt": "file_type_kotlin",
      "C:\\work\\x.py": "file_type_python",
    };
    for (const [name, icon] of Object.entries(cases)) expect(fileIconName(name), name).toBe(icon);
  });

  it("draws a file as its vscode-icons SVG, with an empty alt, 16 px unless said", () => {
    const img = imgOf(<FileIcon name="main.rs" />);
    expect(img.getAttribute("src")).toBe("/file-icons/file_type_rust.svg");
    expect(img.getAttribute("alt")).toBe("");
    expect(img.getAttribute("width")).toBe("16");
    expect(img.getAttribute("data-icon")).toBe("file_type_rust");
    cleanup();
    expect(imgOf(<FileIcon name="x" size={20} />).getAttribute("height")).toBe("20");
    expect(fileIconUrl("default_file")).toBe("/file-icons/default_file.svg");
  });

  it("draws the SF doc in the secondary colour when the Mac has no SVG of that name", () => {
    expect(fileIconName("server.pem")).toBe("file_type_certificate");
    const svg = svgOf(<FileIcon name="server.pem" />);
    expect(svg.getAttribute("data-icon")).toBe("doc");
    expect(svg.getAttribute("class")).toContain("koe-file-icon-fallback");
  });

  it("draws a folder as folder.fill, or folder when expanded, in the accent colour", () => {
    const closed = svgOf(<FileIcon name="src" directory />);
    expect(closed.getAttribute("data-icon")).toBe("folder.fill");
    expect(closed.getAttribute("fill")).toBe("currentColor");
    expect(closed.getAttribute("class")).toContain("koe-folder-icon");
    expect(closed.getAttribute("width")).toBe("16");
    cleanup();
    const open = svgOf(<FileIcon name="src" directory expanded />);
    expect(open.getAttribute("data-icon")).toBe("folder");
    expect(open.getAttribute("fill")).toBe("none");
  });
});

describe("SourceIcon", () => {
  it("a picture with a dark variant is both pictures, the style sheet showing the theme's, decorative", () => {
    const { container } = render(<SourceIcon source={{ image: "light.svg", dark: "dark.svg" }} size={20} className="row" />);
    const icon = container.firstElementChild as HTMLElement;
    expect(icon.className).toBe("koe-icon koe-icon-themed row");
    expect(icon.getAttribute("data-icon")).toBe("image");
    expect(icon.getAttribute("aria-hidden")).toBe("true");
    expect(icon.style.width).toBe("20px");
    const pictures = [...icon.querySelectorAll("img")];
    expect(pictures.map((img) => [img.className, img.getAttribute("src"), img.getAttribute("alt"), img.getAttribute("width")])).toEqual([
      ["koe-icon-image koe-icon-light", "light.svg", "", "20"],
      ["koe-icon-image koe-icon-dark", "dark.svg", "", "20"],
    ]);
    expect(iconKey({ image: "light.svg", dark: "dark.svg" })).toBe("image");
  });

  it("a picture without one is a single image", () => {
    const { container } = render(<SourceIcon source={{ image: "logo.svg" }} />);
    expect(container.querySelectorAll("img")).toHaveLength(1);
    expect(container.querySelector("img")?.className).toBe("koe-icon koe-icon-image");
  });
});
