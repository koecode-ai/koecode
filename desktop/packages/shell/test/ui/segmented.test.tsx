// Segmented: a radio group of buttons. jsdom does not turn Enter or Space on a button into a click, so activation
// is driven by click and the arrows by keyDown.
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Segmented, type SegmentedItem } from "../../src/index";

afterEach(cleanup);

type Column = "todo" | "doing" | "done";

const ITEMS: SegmentedItem<Column>[] = [
  { value: "todo", label: "To do" },
  { value: "doing", label: "Doing" },
  { value: "done", label: "Done" },
];

function Controlled({ items = ITEMS, initial, onChange }: { items?: SegmentedItem<Column>[]; initial?: Column; onChange?: (value: Column) => void }) {
  const [value, setValue] = useState<Column | undefined>(initial);
  return (
    <Segmented
      aria-label="Columns"
      items={items}
      value={value}
      onChange={(next) => {
        setValue(next);
        onChange?.(next);
      }}
    />
  );
}

/**
 * Base UI's radio group moves the focus a frame after the key and checks the radio it lands on: focus the segment,
 * press the key on it and let that frame run.
 */
async function press(name: string, key: string) {
  const radio = screen.getByRole("radio", { name });
  act(() => radio.focus());
  fireEvent.keyDown(radio, { key });
  await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
}

const radios = () => screen.getAllByRole("radio") as HTMLButtonElement[];
const checked = () => radios().filter((radio) => radio.getAttribute("aria-checked") === "true").map((radio) => radio.textContent);

describe("Segmented", () => {
  it("is a named radio group of buttons with only the selected one checked", () => {
    render(<Segmented aria-label="Columns" items={ITEMS} value="doing" onChange={() => {}} />);
    const group = screen.getByRole("radiogroup", { name: "Columns" });
    expect(group.classList.contains("koe-ui-segmented")).toBe(true);
    expect(group.dataset.size).toBe("md");
    expect(radios().map((radio) => radio.tagName)).toEqual(["BUTTON", "BUTTON", "BUTTON"]);
    expect(radios().every((radio) => radio.type === "button")).toBe(true);
    expect(checked()).toEqual(["Doing"]);
    expect(radios().map((radio) => radio.getAttribute("aria-checked"))).toEqual(["false", "true", "false"]);
  });

  it("hands the clicked segment to onChange, once, and not for the selected one", () => {
    const onChange = vi.fn();
    render(<Segmented aria-label="Columns" items={ITEMS} value="todo" onChange={onChange} />);
    fireEvent.click(screen.getByRole("radio", { name: "Done" }));
    expect(onChange.mock.calls).toEqual([["done"]]);
    fireEvent.click(screen.getByRole("radio", { name: "To do" }));
    expect(onChange).toHaveBeenCalledTimes(1);
  });

  it("keeps a single tab stop on the selected segment", () => {
    render(<Segmented aria-label="Columns" items={ITEMS} value="done" onChange={() => {}} />);
    expect(radios().map((radio) => radio.tabIndex)).toEqual([-1, -1, 0]);
  });

  it("moves and selects with the arrows, wrapping, and moves the focus along", async () => {
    const onChange = vi.fn();
    render(<Controlled initial="doing" onChange={onChange} />);
    await press("Doing", "ArrowRight");
    expect(checked()).toEqual(["Done"]);
    expect(document.activeElement).toBe(screen.getByRole("radio", { name: "Done" }));
    expect(radios().map((radio) => radio.tabIndex)).toEqual([-1, -1, 0]);
    await press("Done", "ArrowRight");
    expect(checked()).toEqual(["To do"]);
    await press("To do", "ArrowLeft");
    expect(checked()).toEqual(["Done"]);
    await press("Done", "Home");
    expect(checked()).toEqual(["To do"]);
    await press("To do", "End");
    expect(checked()).toEqual(["Done"]);
    expect(onChange.mock.calls).toEqual([["done"], ["todo"], ["done"], ["todo"], ["done"]]);
  });

  it("ignores keys that are not its own", () => {
    const onChange = vi.fn();
    render(<Segmented aria-label="Columns" items={ITEMS} value="todo" onChange={onChange} />);
    fireEvent.keyDown(screen.getByRole("radio", { name: "To do" }), { key: "Enter" });
    fireEvent.keyDown(screen.getByRole("radio", { name: "To do" }), { key: " " });
    fireEvent.keyDown(screen.getByRole("radio", { name: "To do" }), { key: "a" });
    expect(onChange).not.toHaveBeenCalled();
  });

  it("skips disabled segments with the arrows and keeps them out of the tab order", async () => {
    const items: SegmentedItem<Column>[] = [ITEMS[0]!, { ...ITEMS[1]!, disabled: true }, ITEMS[2]!];
    render(<Controlled items={items} initial="todo" />);
    const doing = screen.getByRole("radio", { name: "Doing" }) as HTMLButtonElement;
    expect(doing.disabled).toBe(true);
    expect(doing.tabIndex).toBe(-1);
    await press("To do", "ArrowRight");
    expect(checked()).toEqual(["Done"]);
    await press("Done", "ArrowLeft");
    expect(checked()).toEqual(["To do"]);
  });

  it("with no selection, checks none, enters on the first segment and starts the arrows from it", async () => {
    const onChange = vi.fn();
    render(<Controlled onChange={onChange} />);
    expect(checked()).toEqual([]);
    expect(radios().map((radio) => radio.tabIndex)).toEqual([0, -1, -1]);
    await press("To do", "ArrowRight");
    expect(onChange.mock.calls).toEqual([["doing"]]);
  });

  it("enters on the first enabled segment when the selected one is disabled or unknown", () => {
    const items: SegmentedItem<Column>[] = [{ ...ITEMS[0]!, disabled: true }, ITEMS[1]!, ITEMS[2]!];
    const { rerender } = render(<Segmented aria-label="Columns" items={items} value={"other" as Column} onChange={() => {}} />);
    expect(checked()).toEqual([]);
    expect(radios().map((radio) => radio.tabIndex)).toEqual([-1, 0, -1]);
    rerender(<Segmented aria-label="Columns" items={items} value="todo" onChange={() => {}} />);
    expect(radios().map((radio) => radio.tabIndex)).toEqual([-1, 0, -1]);
  });

  it("disables every segment when the group is disabled", () => {
    const onChange = vi.fn();
    render(<Segmented aria-label="Columns" items={ITEMS} value="todo" disabled onChange={onChange} />);
    expect(radios().every((radio) => radio.disabled)).toBe(true);
    expect(screen.getByRole("radiogroup").getAttribute("aria-disabled")).toBe("true");
    fireEvent.click(screen.getByRole("radio", { name: "Done" }));
    expect(onChange).not.toHaveBeenCalled();
  });

  it("shows a leading symbol and a trailing count in its tint", () => {
    const items: SegmentedItem<Column>[] = [
      { value: "todo", label: "To do", icon: "plus", count: 3 },
      { value: "doing", label: "Doing", count: 0, countTint: "orange" },
      { value: "done", label: "Done", count: 12, countTint: "var(--koe-plan-tint)" },
    ];
    render(<Segmented aria-label="Columns" items={items} value="todo" size="sm" onChange={() => {}} />);
    expect(screen.getByRole("radiogroup").dataset.size).toBe("sm");
    const [todo, doing, done] = radios();
    expect(todo!.querySelector("svg.koe-ui-segmented-icon")).not.toBeNull();
    expect(doing!.querySelector("svg")).toBeNull();
    const count = (radio: HTMLElement) => radio.querySelector<HTMLElement>(".koe-ui-segmented-count")!;
    expect(count(todo!).textContent).toBe("3");
    expect(count(todo!).style.getPropertyValue("--koe-ui-tint")).toBe("");
    expect(count(doing!).textContent).toBe("0");
    expect(count(doing!).style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-orange)");
    expect(count(done!).style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-plan-tint)");
    expect(screen.getByRole("radio", { name: "Done 12" })).toBe(done);
  });

  it("puts a pending count on a segment's corner, hidden from its name, and nothing at zero", () => {
    const items: SegmentedItem<Column>[] = [
      { value: "todo", label: "To do", icon: "tray", badge: 4, attributes: { "aria-label": "To do, 4" } },
      { value: "doing", label: "Doing", icon: "tray", badge: 0 },
      { value: "done", label: "Done", icon: "tray", badge: 120 },
    ];
    render(<Segmented aria-label="Columns" items={items} value="todo" size="sm" onChange={() => {}} />);
    const [todo, doing, done] = radios();
    const badge = (radio: HTMLElement) => radio.querySelector<HTMLElement>(".koe-ui-badge");
    expect(badge(todo!)?.textContent).toBe("4");
    expect(badge(todo!)?.dataset.placement).toBe("corner");
    expect(badge(todo!)?.getAttribute("aria-hidden")).toBe("true");
    expect(badge(doing!)).toBeNull();
    expect(doing!.textContent).toBe("Doing");
    expect(badge(done!)?.textContent).toBe("99+");
    expect(screen.getByRole("radio", { name: "To do, 4" })).toBe(todo);
    expect(screen.getByRole("radio", { name: "Done" })).toBe(done);
  });

  it("puts each segment's attributes on its button, chaining its handlers, without losing the control's own", () => {
    const onDrop = vi.fn();
    const onClick = vi.fn();
    const onChange = vi.fn();
    const items: SegmentedItem<Column>[] = [
      { value: "todo", label: "To do", attributes: { "data-column": "todo", onDrop, onClick, className: "koe-feature-seg", role: "tab", tabIndex: 5 } },
      ITEMS[1]!,
      ITEMS[2]!,
    ];
    render(<Segmented aria-label="Columns" items={items} value="doing" onChange={onChange} />);
    const todo = screen.getByRole("radio", { name: "To do" });
    expect(todo.dataset.column).toBe("todo");
    expect(todo.className).toBe("koe-ui-segmented-segment koe-feature-seg");
    expect(todo.tabIndex).toBe(-1);
    fireEvent.drop(todo);
    expect(onDrop).toHaveBeenCalledTimes(1);
    fireEvent.click(todo);
    expect(onClick).toHaveBeenCalledTimes(1);
    expect(onChange.mock.calls).toEqual([["todo"]]);
  });

  it("with iconOnly, shows only the symbols and names each segment with its label, as its tooltip too", () => {
    const onChange = vi.fn();
    render(
      <Segmented
        aria-label="View"
        iconOnly
        items={[
          { value: "chat", label: "Chat", icon: "bubble.left" },
          { value: "terminal", label: "Terminal", icon: "koe.prompt", attributes: { title: "No terminal here" } },
        ]}
        value="chat"
        onChange={onChange}
      />,
    );
    expect(screen.getByRole("radiogroup", { name: "View" }).hasAttribute("data-icon-only")).toBe(true);
    const chat = screen.getByRole("radio", { name: "Chat" });
    expect(chat.textContent).toBe("");
    expect(chat.title).toBe("Chat");
    expect(chat.querySelector(".koe-ui-segmented-label")).toBeNull();
    expect(chat.querySelector('[data-icon="bubble.left"]')).not.toBeNull();
    // The caller's own tooltip wins over the label's.
    expect(screen.getByRole("radio", { name: "Terminal" }).title).toBe("No terminal here");
    fireEvent.click(screen.getByRole("radio", { name: "Terminal" }));
    expect(onChange).toHaveBeenCalledWith("terminal");
  });
});
