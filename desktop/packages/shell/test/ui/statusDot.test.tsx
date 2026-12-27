import { cleanup, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { STATUS_DOT_COLORS, StatusDot, type StatusDotState } from "../../src/index";

afterEach(cleanup);

const dot = (container: HTMLElement) => container.firstElementChild as HTMLElement;

describe("StatusDot", () => {
  it("is a decorative grey dot, stopped, by default", () => {
    const { container } = render(<StatusDot />);
    expect(dot(container).tagName).toBe("SPAN");
    expect(dot(container).className).toBe("koe-ui-status-dot");
    expect(dot(container).dataset.state).toBe("stopped");
    expect(dot(container).getAttribute("aria-hidden")).toBe("true");
    expect(dot(container).hasAttribute("role")).toBe(false);
    expect(dot(container).hasAttribute("aria-label")).toBe(false);
    expect(dot(container).style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-gray)");
    // The diameter is the stylesheet's token unless the caller gives one.
    expect(dot(container).style.getPropertyValue("--koe-ui-dot-size")).toBe("");
    expect(dot(container).childNodes).toHaveLength(0);
  });

  it("draws running in green, stopped in grey and attention in orange", () => {
    const expected: Record<StatusDotState, string> = { running: "green", stopped: "gray", attention: "orange" };
    expect(STATUS_DOT_COLORS).toEqual(expected);
    for (const state of Object.keys(expected) as StatusDotState[]) {
      const { container, unmount } = render(<StatusDot state={state} />);
      expect(dot(container).dataset.state).toBe(state);
      expect(dot(container).style.getPropertyValue("--koe-ui-tint")).toBe(`var(--koe-system-${expected[state]})`);
      unmount();
    }
  });

  it("takes a tint that wins over the state", () => {
    const { container, rerender } = render(<StatusDot state="attention" tint="purple" />);
    expect(dot(container).style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-purple)");
    expect(dot(container).hasAttribute("data-state")).toBe(false);
    rerender(<StatusDot tint="var(--koe-session-status)" />);
    expect(dot(container).style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-session-status)");
  });

  it("takes a diameter in px", () => {
    const { container } = render(<StatusDot size={6} />);
    expect(dot(container).style.getPropertyValue("--koe-ui-dot-size")).toBe("6px");
  });

  it("is an image named by its label when it has one", () => {
    render(<StatusDot state="running" label="Running" />);
    const image = screen.getByRole("img", { name: "Running" });
    expect(image.hasAttribute("aria-hidden")).toBe(false);
    expect(image.dataset.state).toBe("running");
  });

  it("puts className, the other attributes and ref on the span, keeping the caller's style", () => {
    const ref = createRef<HTMLSpanElement>();
    render(<StatusDot ref={ref} state="running" size={7} className="koe-feature-place" title="Running" data-testid="dot" style={{ marginLeft: 4 }} />);
    const element = screen.getByTestId("dot");
    expect(ref.current).toBe(element);
    expect(element.className).toBe("koe-ui-status-dot koe-feature-place");
    expect(element.title).toBe("Running");
    expect(element.style.marginLeft).toBe("4px");
    expect(element.style.getPropertyValue("--koe-ui-dot-size")).toBe("7px");
    expect(element.style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-green)");
  });
});
