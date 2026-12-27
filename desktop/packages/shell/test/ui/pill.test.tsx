import { cleanup, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { Pill, TONE_COLORS, type Tone } from "../../src/index";

afterEach(cleanup);

const pill = (container: HTMLElement) => container.firstElementChild as HTMLElement;

describe("Pill", () => {
  it("is a neutral capsule with its label by default", () => {
    const { container } = render(<Pill>Ready</Pill>);
    expect(pill(container).tagName).toBe("SPAN");
    expect(pill(container).className).toBe("koe-ui-pill");
    expect(pill(container).dataset.tone).toBe("neutral");
    expect(pill(container).style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-gray)");
    expect(pill(container).querySelector(".koe-ui-pill-label")!.textContent).toBe("Ready");
    expect(pill(container).querySelector("svg")).toBeNull();
  });

  it("draws each tone in its system colour", () => {
    const tones: Tone[] = ["neutral", "info", "warning", "error", "success"];
    for (const tone of tones) {
      const { container, unmount } = render(<Pill tone={tone}>Label</Pill>);
      expect(pill(container).dataset.tone).toBe(tone);
      expect(pill(container).style.getPropertyValue("--koe-ui-tint")).toBe(`var(--koe-system-${TONE_COLORS[tone]})`);
      unmount();
    }
  });

  it("takes a tint that wins over the tone", () => {
    const { container, rerender } = render(
      <Pill tone="error" tint="purple">
        Area
      </Pill>,
    );
    expect(pill(container).style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-purple)");
    expect(pill(container).hasAttribute("data-tone")).toBe(false);
    rerender(<Pill tint="var(--koe-plan-tint)">Area</Pill>);
    expect(pill(container).style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-plan-tint)");
  });

  it("shows a leading symbol before the label", () => {
    const { container } = render(
      <Pill tone="success" icon="checkmark">
        Done
      </Pill>,
    );
    const children = [...pill(container).children];
    expect(children.map((child) => child.getAttribute("class"))).toEqual([expect.stringContaining("koe-ui-pill-icon"), "koe-ui-pill-label"]);
    expect(children[0]!.tagName.toLowerCase()).toBe("svg");
  });

  it("puts className, the other attributes and ref on the span, keeping the caller's style", () => {
    const ref = createRef<HTMLSpanElement>();
    render(
      <Pill ref={ref} tone="info" className="koe-feature-place" title="A long status" data-testid="status" style={{ marginLeft: 4 }}>
        Status
      </Pill>,
    );
    const element = screen.getByTestId("status");
    expect(ref.current).toBe(element);
    expect(element.className).toBe("koe-ui-pill koe-feature-place");
    expect(element.title).toBe("A long status");
    expect(element.style.marginLeft).toBe("4px");
    expect(element.style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-blue)");
  });
});
