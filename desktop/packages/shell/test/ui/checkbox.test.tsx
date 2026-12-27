// Checkbox: a native checkbox drawn with tokens and the shared Icon's checkmark.
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Checkbox } from "../../src/index";

afterEach(cleanup);

describe("Checkbox", () => {
  it("is a native button with the checkbox role, the checkmark of the shared Icon and a hidden checkbox for forms", () => {
    const { container } = render(<Checkbox label="Remember" name="remember" defaultChecked />);
    const box = screen.getByRole("checkbox", { name: "Remember" }) as HTMLButtonElement;
    expect(box.tagName).toBe("BUTTON");
    expect(box.type).toBe("button");
    expect(box.getAttribute("aria-checked")).toBe("true");
    expect(container.querySelector<HTMLInputElement>('input[type="checkbox"][name="remember"]')?.checked).toBe(true);
    expect(box.classList.contains("koe-ui-checkbox-control")).toBe(true);
    const mark = box.parentElement?.querySelector("svg");
    expect(mark?.getAttribute("data-icon")).toBe("checkmark");
    expect(mark?.getAttribute("aria-hidden")).toBe("true");
  });

  it("toggles from the box and from its label", () => {
    const onChange = vi.fn();
    render(<Checkbox label="Remember" onChange={onChange} />);
    const box = screen.getByRole("checkbox", { name: "Remember" }) as HTMLButtonElement;
    fireEvent.click(box);
    expect(box.getAttribute("aria-checked")).toBe("true");
    fireEvent.click(screen.getByText("Remember"));
    expect(box.getAttribute("aria-checked")).toBe("false");
    expect(onChange.mock.calls).toEqual([[true], [false]]);
  });

  it("hands the new state to onChange, controlled", () => {
    const onChange = vi.fn();
    render(<Checkbox label="Remember" checked onChange={onChange} />);
    fireEvent.click(screen.getByRole("checkbox", { name: "Remember" }));
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith(false);
  });

  it("does not toggle when disabled", () => {
    const onChange = vi.fn();
    const { container } = render(<Checkbox label="Remember" checked={false} disabled onChange={onChange} />);
    const box = screen.getByRole("checkbox", { name: "Remember" }) as HTMLButtonElement;
    expect(box.disabled).toBe(true);
    fireEvent.click(box);
    expect(onChange).not.toHaveBeenCalled();
    expect(box.getAttribute("aria-checked")).toBe("false");
    expect((container.firstElementChild as HTMLElement).dataset.disabled).toBe("true");
  });

  it("puts className on the label, and the attributes and ref on the box", () => {
    const ref = createRef<HTMLButtonElement>();
    const { container } = render(<Checkbox ref={ref} aria-label="Pick" className="koe-feature-place" id="pick" data-testid="pick" />);
    const box = screen.getByTestId("pick");
    expect(ref.current).toBe(box);
    expect(box.id).toBe("pick");
    expect(screen.getByRole("checkbox", { name: "Pick" })).toBe(box);
    const root = container.firstElementChild as HTMLElement;
    expect(root.tagName).toBe("LABEL");
    expect(root.className).toBe("koe-ui-checkbox koe-feature-place");
  });
});
