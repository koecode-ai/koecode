// TextArea: a multi-line field with the TextField's look.
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TextArea } from "../../src/index";

afterEach(cleanup);

describe("TextArea", () => {
  it("is a native textarea with its rows", () => {
    render(<TextArea aria-label="Notes" rows={4} placeholder="Write" />);
    const area = screen.getByRole("textbox", { name: "Notes" }) as HTMLTextAreaElement;
    expect(area.tagName).toBe("TEXTAREA");
    expect(area.rows).toBe(4);
    expect(area.placeholder).toBe("Write");
    expect(area.classList.contains("koe-ui-text-area")).toBe(true);
    expect(area.hasAttribute("aria-invalid")).toBe(false);
  });

  it("hands the new text to onChange", () => {
    const onChange = vi.fn();
    render(<TextArea aria-label="Notes" value="one" onChange={onChange} />);
    fireEvent.change(screen.getByRole("textbox", { name: "Notes" }), { target: { value: "one\ntwo" } });
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("one\ntwo");
  });

  it("is a native disabled textarea when disabled", () => {
    render(<TextArea aria-label="Notes" disabled />);
    expect((screen.getByRole("textbox", { name: "Notes" }) as HTMLTextAreaElement).disabled).toBe(true);
  });

  it("reports aria-invalid when invalid", () => {
    render(<TextArea aria-label="Notes" invalid />);
    expect(screen.getByRole("textbox", { name: "Notes" }).getAttribute("aria-invalid")).toBe("true");
  });
});
