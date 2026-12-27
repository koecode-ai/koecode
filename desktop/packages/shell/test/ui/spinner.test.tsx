import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { Spinner } from "../../src/index";

afterEach(cleanup);

const css = readFileSync(resolve(import.meta.dirname, "../../src/ui/Spinner.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");

/** The declarations of the first rule whose selector is exactly `selector`, outside any media query. */
function declarations(selector: string): string {
  const match = new RegExp(`(?:^|[}{;\\s])${selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}\\s*\\{([^}]*)\\}`).exec(css);
  return match?.[1] ?? "";
}

describe("Spinner", () => {
  it("is decorative without a label", () => {
    const { container } = render(<Spinner className="extra" />);
    const spinner = container.querySelector<HTMLElement>(".koe-ui-spinner")!;
    expect(spinner.tagName).toBe("SPAN");
    expect(spinner.getAttribute("aria-hidden")).toBe("true");
    expect(spinner.getAttribute("role")).toBeNull();
    expect(spinner.classList.contains("extra")).toBe(true);
  });

  it("is a named status with a label", () => {
    render(<Spinner label="Running" />);
    expect(screen.getByRole("status", { name: "Running" }).classList.contains("koe-ui-spinner")).toBe(true);
  });

  it("turns: its rule applies an infinite rotation, which stops with reduced motion", () => {
    const rule = declarations(".koe-ui-spinner");
    expect(rule).toMatch(/animation:\s*koe-ui-spin\s[^;]*infinite/);
    expect(css).toMatch(/@keyframes koe-ui-spin\s*\{\s*to\s*\{\s*transform:\s*rotate\(360deg\)/);
    expect(css).toMatch(/prefers-reduced-motion: reduce\)\s*\{\s*\.koe-ui-spinner\s*\{\s*animation:\s*none/);
    expect(rule).toContain("var(--koe-spinner-size)");
  });
});
