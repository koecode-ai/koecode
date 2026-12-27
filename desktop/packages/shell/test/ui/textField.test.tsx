// TextField: the Mac's rounded-border field. The look is checked in the captures; these prove the value, the
// invalid state and the passthrough.
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TextField } from "../../src/index";

afterEach(cleanup);

describe("TextField", () => {
  it("is a native text input, md unless said", () => {
    render(<TextField aria-label="Name" placeholder="Session name" />);
    const field = screen.getByRole("textbox", { name: "Name" }) as HTMLInputElement;
    expect(field.tagName).toBe("INPUT");
    expect(field.type).toBe("text");
    expect(field.placeholder).toBe("Session name");
    expect(field.dataset.size).toBe("md");
    expect(field.classList.contains("koe-ui-text-field")).toBe(true);
    expect(field.hasAttribute("aria-invalid")).toBe(false);
  });

  it("carries its size and a text-like type", () => {
    render(<TextField aria-label="Mail" size="sm" type="email" />);
    const field = screen.getByRole("textbox", { name: "Mail" }) as HTMLInputElement;
    expect(field.dataset.size).toBe("sm");
    expect(field.type).toBe("email");
  });

  it("hands the new text to onChange, controlled", () => {
    const onChange = vi.fn();
    render(<TextField aria-label="Name" value="Koe" onChange={onChange} />);
    const field = screen.getByRole("textbox", { name: "Name" }) as HTMLInputElement;
    expect(field.value).toBe("Koe");
    fireEvent.change(field, { target: { value: "KoeCode" } });
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("KoeCode");
  });

  it("keeps its own text when uncontrolled", () => {
    const onChange = vi.fn();
    render(<TextField aria-label="Name" defaultValue="a" onChange={onChange} />);
    const field = screen.getByRole("textbox", { name: "Name" }) as HTMLInputElement;
    fireEvent.change(field, { target: { value: "ab" } });
    expect(field.value).toBe("ab");
    expect(onChange).toHaveBeenCalledWith("ab");
  });

  it("is a native disabled input when disabled", () => {
    render(<TextField aria-label="Name" disabled />);
    expect((screen.getByRole("textbox", { name: "Name" }) as HTMLInputElement).disabled).toBe(true);
  });

  it("reports aria-invalid when invalid", () => {
    render(<TextField aria-label="Port" invalid />);
    expect(screen.getByRole("textbox", { name: "Port" }).getAttribute("aria-invalid")).toBe("true");
  });
});
