// IconButton: a symbol-only button whose label is its accessible name and tooltip.
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { IconButton } from "../../src/index";

afterEach(cleanup);

describe("IconButton", () => {
  it("shows the shared Icon by its SF Symbol name, named and titled by its label", () => {
    render(<IconButton icon="plus" label="New session" />);
    const button = screen.getByRole("button", { name: "New session" });
    expect(button.getAttribute("aria-label")).toBe("New session");
    expect(button.title).toBe("New session");
    expect(button.getAttribute("type")).toBe("button");
    expect(button.querySelector("svg")?.getAttribute("data-icon")).toBe("plus");
    expect(button.textContent).toBe("");
    expect(button.dataset.variant).toBe("plain");
    expect(button.dataset.size).toBe("md");
  });

  it("cannot be written without a label", () => {
    // @ts-expect-error: the label is required, the button shows no text of its own.
    const element = <IconButton icon="plus" />;
    expect(element).toBeTruthy();
  });

  it("keeps a longer tooltip the caller gives, with the label as its name", () => {
    render(<IconButton icon="trash" label="Delete" title="Delete the session (⌫)" />);
    const button = screen.getByRole("button", { name: "Delete" });
    expect(button.title).toBe("Delete the session (⌫)");
  });

  it("is a toolbar toggle with pressed", () => {
    const { rerender } = render(<IconButton icon="mic" label="Microphone" pressed />);
    expect(screen.getByRole("button", { name: "Microphone" }).getAttribute("aria-pressed")).toBe("true");
    rerender(<IconButton icon="mic" label="Microphone" pressed={false} />);
    expect(screen.getByRole("button", { name: "Microphone" }).getAttribute("aria-pressed")).toBe("false");
    rerender(<IconButton icon="mic" label="Microphone" />);
    expect(screen.getByRole("button", { name: "Microphone" }).hasAttribute("aria-pressed")).toBe(false);
  });

  it("clicks once, and not when disabled", () => {
    const onClick = vi.fn();
    const { rerender } = render(<IconButton icon="xmark" label="Close" onClick={onClick} size="sm" variant="default" />);
    const button = screen.getByRole("button", { name: "Close" }) as HTMLButtonElement;
    expect(button.dataset.size).toBe("sm");
    expect(button.dataset.variant).toBe("default");
    fireEvent.click(button);
    fireEvent.keyDown(button, { key: "Enter" });
    expect(onClick).toHaveBeenCalledTimes(1);
    rerender(<IconButton icon="xmark" label="Close" onClick={onClick} disabled />);
    expect(button.disabled).toBe(true);
    fireEvent.click(button);
    expect(onClick).toHaveBeenCalledTimes(1);
  });
});
