import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Button, NOTICE_ICONS, Notice, type NoticeTone, TONE_COLORS } from "../../src/index";

afterEach(cleanup);

const notice = (container: HTMLElement) => container.firstElementChild as HTMLElement;
const TONES: NoticeTone[] = ["info", "warning", "error", "success"];

describe("Notice", () => {
  it("leads with the tone's symbol and holds the title and the body", () => {
    const { container } = render(
      <Notice tone="info" title="Heads up">
        The engine restarts after the update.
      </Notice>,
    );
    const root = notice(container);
    expect(root.tagName).toBe("DIV");
    expect(root.className).toBe("koe-ui-notice");
    expect(root.dataset.tone).toBe("info");
    const [icon, content] = [...root.children];
    expect(icon!.tagName.toLowerCase()).toBe("svg");
    expect(icon!.getAttribute("class")).toContain("koe-ui-notice-icon");
    expect(icon!.getAttribute("data-icon")).toBe("info.circle");
    expect(content!.className).toBe("koe-ui-notice-content");
    expect([...content!.children].map((child) => child.className)).toEqual(["koe-ui-notice-title", "koe-ui-notice-body"]);
    expect(content!.querySelector(".koe-ui-notice-title")!.textContent).toBe("Heads up");
    expect(content!.querySelector(".koe-ui-notice-body")!.textContent).toBe("The engine restarts after the update.");
  });

  it("draws each tone in its system colour with its own symbol", () => {
    expect(NOTICE_ICONS).toEqual({
      info: "info.circle",
      warning: "exclamationmark.triangle",
      error: "xmark.octagon",
      success: "checkmark.circle",
    });
    for (const tone of TONES) {
      const { container, unmount } = render(<Notice tone={tone}>Body</Notice>);
      expect(notice(container).dataset.tone).toBe(tone);
      expect(notice(container).style.getPropertyValue("--koe-ui-tint")).toBe(`var(--koe-system-${TONE_COLORS[tone]})`);
      const icon = notice(container).querySelector(".koe-ui-notice-icon")!;
      expect(icon.getAttribute("data-icon")).toBe(NOTICE_ICONS[tone]);
      expect(icon.hasAttribute("data-missing")).toBe(false);
      unmount();
    }
  });

  it("announces only an error", () => {
    for (const tone of TONES) {
      const { container, unmount } = render(<Notice tone={tone}>Body</Notice>);
      if (tone === "error") expect(notice(container).getAttribute("role")).toBe("alert");
      else expect(notice(container).hasAttribute("role")).toBe(false);
      unmount();
    }
    // An error stays an alert whatever role the caller passes; the other tones keep the caller's.
    expect(render(<Notice tone="error" role="status">Body</Notice>).getByRole("alert")).toBeTruthy();
    cleanup();
    expect(render(<Notice tone="success" role="status">Body</Notice>).getByRole("status")).toBeTruthy();
  });

  it("takes another symbol, or none", () => {
    const { container, rerender } = render(
      <Notice tone="warning" icon="arrow.clockwise">
        Restart
      </Notice>,
    );
    expect(notice(container).querySelector(".koe-ui-notice-icon")!.getAttribute("data-icon")).toBe("arrow.clockwise");
    rerender(
      <Notice tone="warning" icon={false}>
        Restart
      </Notice>,
    );
    expect(notice(container).querySelector("svg")).toBeNull();
    expect(notice(container).firstElementChild!.className).toBe("koe-ui-notice-content");
  });

  it("shows its actions under the body, and leaves out the parts it is not given", () => {
    const onRestart = vi.fn();
    const { container } = render(
      <Notice
        tone="warning"
        actions={
          <Button size="sm" onClick={onRestart}>
            Restart sessions
          </Button>
        }
      >
        Two sessions are running.
      </Notice>,
    );
    const content = notice(container).querySelector(".koe-ui-notice-content")!;
    expect([...content.children].map((child) => child.className)).toEqual(["koe-ui-notice-body", "koe-ui-notice-actions"]);
    fireEvent.click(screen.getByRole("button", { name: "Restart sessions" }));
    expect(onRestart).toHaveBeenCalledTimes(1);
  });

  it("puts className, the other attributes and ref on the div, keeping the caller's style", () => {
    const ref = createRef<HTMLDivElement>();
    render(
      <Notice ref={ref} tone="success" className="koe-feature-place" id="saved" data-testid="notice" aria-live="polite" style={{ marginTop: 8 }}>
        Saved.
      </Notice>,
    );
    const element = screen.getByTestId("notice");
    expect(ref.current).toBe(element);
    expect(element.className).toBe("koe-ui-notice koe-feature-place");
    expect(element.id).toBe("saved");
    expect(element.getAttribute("aria-live")).toBe("polite");
    expect(element.style.marginTop).toBe("8px");
    expect(element.style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-green)");
  });
});
