// Button: the Mac's push buttons. jsdom neither turns Enter or Space into a click nor lays out, so the keyboard is
// proven by the native semantics (a real <button>, no key handler of its own) and the look by the captures.
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Button, type ButtonVariant } from "../../src/index";

afterEach(cleanup);

const VARIANTS: readonly ButtonVariant[] = ["default", "primary", "destructive", "link", "plain"];

describe("Button", () => {
  it("is a native button of type button, md and default unless said", () => {
    render(<Button>Save</Button>);
    const button = screen.getByRole("button", { name: "Save" });
    expect(button.tagName).toBe("BUTTON");
    expect(button.getAttribute("type")).toBe("button");
    expect(button.dataset.variant).toBe("default");
    expect(button.dataset.size).toBe("md");
    expect(button.classList.contains("koe-ui-button")).toBe(true);
  });

  it("carries each variant and size", () => {
    for (const variant of VARIANTS) {
      for (const size of ["sm", "md", "lg"] as const) {
        const { unmount } = render(
          <Button variant={variant} size={size}>
            Go
          </Button>,
        );
        const button = screen.getByRole("button", { name: "Go" });
        expect(button.dataset.variant).toBe(variant);
        expect(button.dataset.size).toBe(size);
        unmount();
      }
    }
  });

  it("runs its handler once per click, and the keyboard reaches it only through the native button", () => {
    const onClick = vi.fn();
    render(<Button onClick={onClick}>Run</Button>);
    const button = screen.getByRole("button", { name: "Run" });
    fireEvent.click(button);
    expect(onClick).toHaveBeenCalledTimes(1);
    // No key handler of its own: the browser's Enter/Space activation is the only one, so it can never fire twice.
    fireEvent.keyDown(button, { key: "Enter" });
    fireEvent.keyUp(button, { key: " " });
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it("does not run when disabled, and says so to assistive technology", () => {
    const onClick = vi.fn();
    render(
      <Button disabled onClick={onClick}>
        Run
      </Button>,
    );
    const button = screen.getByRole("button", { name: "Run" }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    fireEvent.click(button);
    expect(onClick).not.toHaveBeenCalled();
  });

  it("never submits the form around it unless it is asked to", () => {
    const onSubmit = vi.fn((event: React.FormEvent) => event.preventDefault());
    render(
      <form onSubmit={onSubmit}>
        <Button>Plain</Button>
        <Button type="submit">Send</Button>
      </form>,
    );
    fireEvent.click(screen.getByRole("button", { name: "Plain" }));
    expect(onSubmit).not.toHaveBeenCalled();
    const send = screen.getByRole("button", { name: "Send" });
    expect(send.getAttribute("type")).toBe("submit");
    fireEvent.click(send);
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  it("draws a leading symbol with the shared Icon and the label in its own span", () => {
    render(
      <Button icon="play.fill" size="sm">
        Start
      </Button>,
    );
    const button = screen.getByRole("button", { name: "Start" });
    const icon = button.querySelector("svg");
    expect(icon?.getAttribute("data-icon")).toBe("play.fill");
    expect(icon?.getAttribute("aria-hidden")).toBe("true");
    expect(button.querySelector(".koe-ui-button-label")?.textContent).toBe("Start");
  });
});
