// Switch: Base UI's switch on a native button with role="switch". jsdom does not turn Space into a click, so the
// keyboard is proven by the native semantics (a real button, no key handler of its own) and activation by click.
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Switch } from "../../src/index";

afterEach(cleanup);

describe("Switch", () => {
  it("is a native button with the switch role, its state in aria-checked, and a hidden checkbox for forms", () => {
    const { container } = render(<Switch label="Enabled" name="enabled" checked onChange={() => {}} />);
    const control = screen.getByRole("switch", { name: "Enabled" }) as HTMLButtonElement;
    expect(control.tagName).toBe("BUTTON");
    expect(control.type).toBe("button");
    expect(control.hasAttribute("data-checked")).toBe(true);
    const input = container.querySelector<HTMLInputElement>('input[type="checkbox"][name="enabled"]');
    expect(input?.checked).toBe(true);
    expect(control.getAttribute("aria-checked")).toBe("true");
    expect(control.classList.contains("koe-ui-switch-control")).toBe(true);
  });

  it("hands the new state to onChange when clicked, controlled", () => {
    const onChange = vi.fn();
    render(<Switch label="Enabled" checked={false} onChange={onChange} />);
    const control = screen.getByRole("switch", { name: "Enabled" });
    expect(control.getAttribute("aria-checked")).toBe("false");
    fireEvent.click(control);
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith(true);
    // No key handler of its own: the browser's Space activation is the only one.
    fireEvent.keyDown(control, { key: " " });
    fireEvent.keyUp(control, { key: " " });
    expect(onChange).toHaveBeenCalledTimes(1);
  });

  it("toggles itself and its aria-checked when uncontrolled, also from its label", () => {
    const onChange = vi.fn();
    render(<Switch label="Enabled" onChange={onChange} />);
    const control = screen.getByRole("switch", { name: "Enabled" }) as HTMLButtonElement;
    fireEvent.click(control);
    expect(control.getAttribute("aria-checked")).toBe("true");
    fireEvent.click(screen.getByText("Enabled"));
    expect(control.getAttribute("aria-checked")).toBe("false");
    expect(onChange.mock.calls).toEqual([[true], [false]]);
  });

  it("does not toggle when disabled", () => {
    const onChange = vi.fn();
    const { container } = render(<Switch label="Enabled" checked={false} disabled onChange={onChange} />);
    const control = screen.getByRole("switch", { name: "Enabled" }) as HTMLButtonElement;
    expect(control.disabled).toBe(true);
    fireEvent.click(control);
    expect(onChange).not.toHaveBeenCalled();
    expect(control.getAttribute("aria-checked")).toBe("false");
    expect((container.firstElementChild as HTMLElement).dataset.disabled).toBe("true");
  });

  it("takes its name from aria-label when it has no visible label", () => {
    render(<Switch aria-label="Server on" />);
    expect(screen.getByRole("switch", { name: "Server on" })).toBeTruthy();
  });

  it("puts className on the label, and the attributes and ref on the switch", () => {
    const ref = createRef<HTMLButtonElement>();
    const { container } = render(<Switch ref={ref} label="Enabled" className="koe-feature-place" id="enabled" data-testid="enabled" />);
    const control = screen.getByTestId("enabled");
    expect(ref.current).toBe(control);
    expect(control.id).toBe("enabled");
    const root = container.firstElementChild as HTMLElement;
    expect(root.tagName).toBe("LABEL");
    expect(root.className).toBe("koe-ui-switch koe-feature-place");
  });
});
