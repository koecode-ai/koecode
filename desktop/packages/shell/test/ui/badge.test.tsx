import { createTexts } from "@koe/texts";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { Badge, badgeLabel, badgeText } from "../../src/index";

afterEach(cleanup);

const shown = (count: number, placement?: "tab" | "corner") => {
  const { container, unmount } = render(<Badge count={count} placement={placement} />);
  const text = container.textContent;
  unmount();
  return text;
};

describe("Badge", () => {
  it("renders nothing at zero or less, in either placement", () => {
    for (const placement of ["tab", "corner"] as const) {
      for (const count of [0, -4, 0.5, Number.NaN]) {
        expect(render(<Badge count={count} placement={placement} />).container.childElementCount).toBe(0);
        cleanup();
      }
    }
    expect(badgeText(0)).toBeUndefined();
    expect(badgeText(0, "corner")).toBeUndefined();
  });

  it("on a tab shows the count up to 99, and 99 above it (the Mac's tab rail)", () => {
    expect([1, 4, 99, 100, 120].map((count) => shown(count))).toEqual(["1", "4", "99", "99", "99"]);
  });

  it("on a corner shows the count up to 99, and «99+» above it (the Mac's WaitingCountBadge)", () => {
    expect([1, 4, 99, 100, 120].map((count) => shown(count, "corner"))).toEqual(["1", "4", "99", "99+", "99+"]);
  });

  it("is orange on a tab and red on a corner by default, and takes the blue, or any tint", () => {
    const { container, rerender } = render(<Badge count={3} />);
    const badge = () => container.firstElementChild as HTMLElement;
    expect(badge().tagName).toBe("SPAN");
    expect(badge().className).toBe("koe-ui-badge");
    expect(badge().dataset["placement"]).toBe("tab");
    expect(badge().style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-orange)");
    rerender(<Badge count={3} placement="corner" />);
    expect(badge().dataset["placement"]).toBe("corner");
    expect(badge().style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-red)");
    rerender(<Badge count={3} tint="blue" />);
    expect(badge().style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-blue)");
    rerender(<Badge count={3} tint="var(--koe-accent)" />);
    expect(badge().style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-accent)");
  });

  it("is hidden from assistive technologies: what it sits on says the count, the whole one, in English and Spanish", () => {
    render(<Badge count={120} placement="corner" data-testid="badge" />);
    expect(screen.getByTestId("badge").getAttribute("aria-hidden")).toBe("true");
    const en = createTexts("en").t;
    const es = createTexts("es").t;
    expect(badgeLabel(en, "What's waiting for you", 4)).toBe("What's waiting for you, 4");
    expect(badgeLabel(es, "Lo que te espera", 4)).toBe("Lo que te espera, 4");
    expect(badgeLabel(es, "Lo que te espera", 120)).toBe("Lo que te espera, 120");
    expect(badgeLabel(en, "What's waiting for you", 0)).toBe("What's waiting for you");
    expect(badgeLabel(es, "Lo que te espera", 0)).toBe("Lo que te espera");
  });
});
