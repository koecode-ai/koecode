import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { Progress } from "../../src/index";

afterEach(cleanup);

const fill = () => screen.getByRole("progressbar").querySelector<HTMLElement>(".koe-ui-progress-fill")!;

describe("Progress", () => {
  it("is a progressbar with its value and total, filled in proportion", () => {
    render(<Progress aria-label="Verified" value={3} total={4} />);
    const bar = screen.getByRole("progressbar", { name: "Verified" });
    expect(bar.tagName).toBe("DIV");
    expect(bar.dataset.state).toBe("determinate");
    expect(bar.getAttribute("aria-valuenow")).toBe("3");
    expect(bar.getAttribute("aria-valuemin")).toBe("0");
    expect(bar.getAttribute("aria-valuemax")).toBe("4");
    expect(fill().style.width).toBe("75%");
  });

  it("is out of 1 by default", () => {
    render(<Progress value={0.5} />);
    expect(screen.getByRole("progressbar").getAttribute("aria-valuemax")).toBe("1");
    expect(fill().style.width).toBe("50%");
  });

  it("clamps the value to the track", () => {
    const { rerender } = render(<Progress value={9} total={4} />);
    expect(screen.getByRole("progressbar").getAttribute("aria-valuenow")).toBe("4");
    expect(fill().style.width).toBe("100%");
    rerender(<Progress value={-2} total={4} />);
    expect(screen.getByRole("progressbar").getAttribute("aria-valuenow")).toBe("0");
    expect(fill().style.width).toBe("0%");
  });

  it("draws an empty track, without failing, when the total is zero or less", () => {
    const { rerender } = render(<Progress value={2} total={0} />);
    expect(screen.getByRole("progressbar").getAttribute("aria-valuenow")).toBe("0");
    expect(screen.getByRole("progressbar").getAttribute("aria-valuemax")).toBe("0");
    expect(fill().style.width).toBe("0%");
    rerender(<Progress value={2} total={-3} />);
    expect(fill().style.width).toBe("0%");
  });

  it("is indeterminate without a value: no aria-valuenow and no width of its own", () => {
    render(<Progress aria-label="Loading" />);
    const bar = screen.getByRole("progressbar", { name: "Loading" });
    expect(bar.dataset.state).toBe("indeterminate");
    expect(bar.hasAttribute("aria-valuenow")).toBe(false);
    expect(fill().style.width).toBe("");
  });

  it("takes a system colour or a token as its tint, keeping the caller's style", () => {
    const { rerender } = render(<Progress value={1} tint="green" style={{ width: 140 }} />);
    const bar = screen.getByRole("progressbar");
    expect(bar.style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-green)");
    expect(bar.style.width).toBe("140px");
    rerender(<Progress value={1} tint="var(--koe-text-secondary)" />);
    expect(screen.getByRole("progressbar").style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-text-secondary)");
    rerender(<Progress value={1} />);
    expect(screen.getByRole("progressbar").style.getPropertyValue("--koe-ui-tint")).toBe("");
  });
});
