import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { Button, ONBOARDING_SYMBOL_SIZE, OnboardingBar, OnboardingFrame, OnboardingPage } from "../../src/index";

afterEach(cleanup);

describe("OnboardingPage", () => {
  it("stacks the symbol, the title as an h1 and the subtitle, then the content", () => {
    const { container } = render(
      <OnboardingPage symbol="checkmark.circle.fill" symbolTint="green" title="All set" subtitle="Ready to start">
        <p>Body</p>
      </OnboardingPage>,
    );
    const page = container.firstElementChild as HTMLElement;
    expect(page.className).toBe("koe-ui-onboarding-page");
    expect(page.dataset.place).toBe("page");
    expect(page.style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-green)");
    const [symbol, title, subtitle, body] = [...page.children];
    expect(symbol!.getAttribute("data-icon")).toBe("checkmark.circle.fill");
    expect(symbol!.getAttribute("width")).toBe(String(ONBOARDING_SYMBOL_SIZE));
    expect(ONBOARDING_SYMBOL_SIZE).toBe(70);
    expect(title!.tagName).toBe("H1");
    expect(title!.className).toBe("koe-ui-onboarding-title");
    expect(title!.textContent).toBe("All set");
    expect(subtitle!.className).toBe("koe-ui-onboarding-subtitle");
    expect(subtitle!.textContent).toBe("Ready to start");
    expect(body!.textContent).toBe("Body");
  });

  it("inset, in a dialog: no title of its own, no symbol unless given", () => {
    const { container } = render(<OnboardingPage place="inset" subtitle="Preparing" />);
    const page = container.firstElementChild as HTMLElement;
    expect(page.dataset.place).toBe("inset");
    expect(page.querySelector("h1")).toBeNull();
    expect(page.querySelector("svg")).toBeNull();
    expect(page.textContent).toBe("Preparing");
  });
});

describe("OnboardingBar", () => {
  it("puts [Previous] at the leading edge, one dot per page with the current one marked, and the forward action at the trailing edge", () => {
    render(<OnboardingBar pages={4} current={1} pageLabel="Page 2 of 4" previous={<Button>Previous</Button>} forward={<Button variant="primary">Next</Button>} />);
    const dots = screen.getByRole("img", { name: "Page 2 of 4" });
    const marks = [...dots.querySelectorAll(".koe-ui-onboarding-dot")].map((dot) => dot.getAttribute("data-current"));
    expect(marks).toEqual([null, "true", null, null]);
    const bar = dots.parentElement!;
    expect(bar.className).toBe("koe-ui-onboarding-bar");
    expect(bar.firstElementChild!.textContent).toBe("Previous");
    expect(bar.lastElementChild!.textContent).toBe("Next");
  });

  it("keeps the leading slot empty without [Previous], so the dots stay centred", () => {
    render(<OnboardingBar pages={2} current={0} pageLabel="Page 1 of 2" forward={<Button variant="primary">Start</Button>} />);
    const bar = screen.getByRole("img", { name: "Page 1 of 2" }).parentElement!;
    expect(bar.children).toHaveLength(3);
    expect(bar.firstElementChild!.childElementCount).toBe(0);
  });
});

describe("OnboardingFrame", () => {
  it("draws the page over the bar, marking which way the pages moved", () => {
    const { container, rerender } = render(
      <OnboardingFrame bar={<div data-bar="" />}>
        <p>Page</p>
      </OnboardingFrame>,
    );
    const frame = container.firstElementChild as HTMLElement;
    expect(frame.className).toBe("koe-ui-onboarding");
    const content = frame.firstElementChild as HTMLElement;
    expect(content.className).toBe("koe-ui-onboarding-content");
    expect(content.dataset.direction).toBeUndefined();
    expect(frame.lastElementChild!.hasAttribute("data-bar")).toBe(true);
    rerender(
      <OnboardingFrame bar={<div data-bar="" />} direction="back">
        <p>Page</p>
      </OnboardingFrame>,
    );
    expect(content.dataset.direction).toBe("back");
  });
});
