// Select: Base UI's select drawn as the Mac's pop-up button, with the shared Icon's chevrons and a Menu-like list.
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Select, type SelectOption, overlaysCover } from "../../src/index";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

type Model = "opus" | "sonnet" | "haiku";

const OPTIONS: readonly SelectOption<Model>[] = [
  { value: "opus", label: "Opus" },
  { value: "sonnet", label: "Sonnet" },
  { value: "haiku", label: "Haiku", disabled: true },
];

function control(): HTMLButtonElement {
  return screen.getByRole("combobox", { name: "Model" }) as HTMLButtonElement;
}

const list = () => document.querySelector<HTMLElement>('[role="listbox"]');
const option = (label: string) => screen.getAllByRole("option").find((item) => item.textContent === label) as HTMLElement;

/** A full mouse press on an option: Base UI's select picks on the release. */
function pressOption(label: string) {
  const item = option(label);
  fireEvent.pointerDown(item, { pointerType: "mouse", button: 0 });
  fireEvent.mouseDown(item);
  fireEvent.pointerUp(item, { pointerType: "mouse", button: 0 });
  fireEvent.mouseUp(item);
  fireEvent.click(item);
}

/** Lets Base UI's frame-delayed focus and highlight run. */
const frame = () => act(() => new Promise((resolve) => setTimeout(resolve, 20)));

describe("Select", () => {
  it("is a combobox button with the chosen option's label and the chevrons of the shared Icon", () => {
    const { container } = render(<Select aria-label="Model" name="model" options={OPTIONS} value="sonnet" onChange={() => {}} />);
    const select = control();
    expect(select.tagName).toBe("BUTTON");
    expect(select.textContent).toBe("Sonnet");
    expect(select.getAttribute("aria-expanded")).toBe("false");
    expect(container.querySelector<HTMLInputElement>('input[name="model"]')?.value).toBe("sonnet");
    const root = container.firstElementChild as HTMLElement;
    expect(root.classList.contains("koe-ui-select")).toBe(true);
    expect(root.dataset.size).toBe("md");
    const chevron = root.querySelector("svg.koe-ui-select-chevron");
    expect(chevron?.getAttribute("data-icon")).toBe("chevron.up.chevron.down");
    expect(chevron?.getAttribute("aria-hidden")).toBe("true");
  });

  it("opens a list drawn like a Menu, with the options in order, the chosen one ticked and the disabled one marked", () => {
    render(<Select aria-label="Model" options={OPTIONS} value="sonnet" onChange={() => {}} />);
    expect(list()).toBeNull();
    fireEvent.click(control());
    const panel = list();
    expect(panel?.classList.contains("koe-ui-menu")).toBe(true);
    expect(panel?.closest(".koe-ui-menu-positioner")).not.toBeNull();
    expect(screen.getAllByRole("option").map((item) => item.textContent)).toEqual(["Opus", "Sonnet", "Haiku"]);
    expect(screen.getAllByRole("option").every((item) => item.classList.contains("koe-ui-menu-item"))).toBe(true);
    expect(option("Sonnet").getAttribute("aria-selected")).toBe("true");
    expect(option("Sonnet").querySelector('svg[data-icon="checkmark"]')).not.toBeNull();
    expect(option("Opus").querySelector('svg[data-icon="checkmark"]')).toBeNull();
    expect(option("Haiku").getAttribute("aria-disabled")).toBe("true");
  });

  it("shows each option's icon in its list only when an option has one (the Menu's icon column)", () => {
    const withIcons: readonly SelectOption<Model>[] = [{ value: "opus", label: "Opus", icon: "sparkles" }, ...OPTIONS.slice(1)];
    render(<Select aria-label="Model" options={withIcons} value="opus" onChange={() => {}} />);
    fireEvent.click(control());
    expect(list()?.hasAttribute("data-icons")).toBe(true);
    expect(option("Opus").querySelector('.koe-ui-menu-icon svg[data-icon="sparkles"]')).not.toBeNull();
    expect(option("Sonnet").querySelector(".koe-ui-menu-icon")).toBeNull();
    cleanup();

    render(<Select aria-label="Model" options={OPTIONS} value="opus" onChange={() => {}} />);
    fireEvent.click(control());
    expect(list()?.hasAttribute("data-icons")).toBe(false);
  });

  it("hands the picked value to onChange, closes, and never picks a disabled option", () => {
    const onChange = vi.fn<(value: Model) => void>();
    render(<Select aria-label="Model" options={OPTIONS} value="opus" onChange={onChange} />);
    fireEvent.click(control());
    pressOption("Haiku");
    expect(onChange).not.toHaveBeenCalled();
    pressOption("Sonnet");
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("sonnet");
    expect(control().getAttribute("aria-expanded")).toBe("false");
  });

  it("keeps its own choice when uncontrolled", () => {
    render(<Select aria-label="Model" options={OPTIONS} defaultValue="opus" />);
    expect(control().textContent).toBe("Opus");
    fireEvent.click(control());
    pressOption("Sonnet");
    expect(control().textContent).toBe("Sonnet");
  });

  it("is used with the keyboard: opens, moves with the arrows, picks with Enter but not a disabled option, and closes with Escape", async () => {
    const onChange = vi.fn<(value: Model) => void>();
    render(<Select aria-label="Model" options={OPTIONS} value="opus" onChange={onChange} />);
    act(() => control().focus());
    fireEvent.keyDown(control(), { key: "ArrowDown" });
    await frame();
    expect(control().getAttribute("aria-expanded")).toBe("true");
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Escape" });
    await frame();
    expect(control().getAttribute("aria-expanded")).toBe("false");
    expect(onChange).not.toHaveBeenCalled();

    fireEvent.keyDown(control(), { key: "ArrowDown" });
    await frame();
    const highlighted = () => document.querySelector<HTMLElement>('[role="option"][data-highlighted]')?.textContent;
    expect(highlighted()).toBe("Opus");
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "ArrowDown" });
    await frame();
    expect(highlighted()).toBe("Sonnet");
    // The highlight may rest on a disabled option, as a listbox's may, but Enter there picks nothing.
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "ArrowDown" });
    await frame();
    expect(highlighted()).toBe("Haiku");
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Enter" });
    await frame();
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "ArrowUp" });
    await frame();
    expect(highlighted()).toBe("Sonnet");
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Enter" });
    await frame();
    expect(onChange.mock.calls).toEqual([["sonnet"]]);
    expect(control().getAttribute("aria-expanded")).toBe("false");
  });

  it("covers the window's webviews while its list is open", async () => {
    // jsdom has no layout: the list's panel is given a place.
    const original = HTMLElement.prototype.getBoundingClientRect;
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (!this.classList.contains("koe-ui-menu")) return original.call(this);
      return { x: 10, y: 40, left: 10, top: 40, width: 200, height: 120, right: 210, bottom: 160, toJSON: () => ({}) } as DOMRect;
    });
    render(<Select aria-label="Model" options={OPTIONS} value="opus" onChange={() => {}} />);
    const everywhere = { x: -10000, y: -10000, width: 20000, height: 20000 };
    expect(overlaysCover(everywhere)).toBe(false);
    fireEvent.click(control());
    await frame();
    expect(overlaysCover(everywhere)).toBe(true);
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Escape" });
    await frame();
    expect(overlaysCover(everywhere)).toBe(false);
  });

  it("shows no label for a value that is not among its options", () => {
    render(<Select aria-label="Model" options={OPTIONS} value={"gpt" as Model} />);
    expect(control().textContent).toBe("");
    fireEvent.click(control());
    expect(screen.getAllByRole("option").some((item) => item.getAttribute("aria-selected") === "true")).toBe(false);
  });

  it("shows the placeholder while nothing is chosen", () => {
    render(<Select aria-label="Model" options={OPTIONS} placeholder="Choose" />);
    expect(control().textContent).toBe("Choose");
  });

  it("renders and opens an empty list without throwing", () => {
    render(<Select aria-label="Model" options={[]} value={"opus" as Model} placeholder="Choose" />);
    expect(control().textContent).toBe("Choose");
    fireEvent.click(control());
    expect(screen.queryAllByRole("option")).toHaveLength(0);
  });

  it("carries the small size and the disabled state, and does not open while disabled", () => {
    const { container } = render(<Select aria-label="Model" options={OPTIONS} value="opus" size="sm" disabled />);
    expect((container.firstElementChild as HTMLElement).dataset.size).toBe("sm");
    expect(control().disabled).toBe(true);
    fireEvent.click(control());
    expect(list()).toBeNull();
  });

  it("puts className on the wrapper, and the attributes and ref on the trigger button", () => {
    const ref = createRef<HTMLButtonElement>();
    const { container } = render(
      <Select ref={ref} aria-label="Model" options={OPTIONS} value="opus" className="koe-feature-place" id="model" data-testid="model" />,
    );
    const select = screen.getByTestId("model");
    expect(ref.current).toBe(select);
    expect(select.id).toBe("model");
    expect(select.className).toBe("koe-ui-select-control");
    expect((container.firstElementChild as HTMLElement).className).toBe("koe-ui-select koe-feature-place");
  });

  it("sizes itself to the widest option, as the native select did, without repeating any label as text", () => {
    render(<Select aria-label="Model" options={OPTIONS} value="opus" />);
    const sizer = document.querySelector<HTMLElement>(".koe-ui-select-sizer") as HTMLElement;
    expect(sizer.getAttribute("aria-hidden")).toBe("true");
    expect([...sizer.children].map((label) => label.getAttribute("data-label"))).toEqual(["Opus", "Sonnet", "Haiku"]);
    expect(sizer.textContent).toBe("");
    expect(screen.getAllByText("Opus")).toHaveLength(1);
  });

  it("also counts the placeholder while nothing is chosen", () => {
    render(<Select aria-label="Model" options={OPTIONS} placeholder="Choose a model" />);
    const sizer = document.querySelector<HTMLElement>(".koe-ui-select-sizer") as HTMLElement;
    expect([...sizer.children].map((label) => label.getAttribute("data-label"))).toEqual([
      "Opus",
      "Sonnet",
      "Haiku",
      "Choose a model",
    ]);
  });
});
