// Drives the shell's Select, which is Base UI's select: a combobox button whose list opens in a portal.
import { fireEvent } from "@testing-library/react";

/** The open list of the select `trigger` controls, if any; a list that just closed may stay a moment, closed. */
function openList(trigger: Element): HTMLElement | null {
  const id = trigger.getAttribute("aria-controls");
  const list = id === null ? null : document.getElementById(id);
  return list !== null && list.matches('[role="listbox"]:not([data-closed])') ? list : null;
}

/** Opens the select's list when it is closed. */
function open(trigger: Element): HTMLElement {
  if (trigger.getAttribute("aria-expanded") !== "true") fireEvent.click(trigger);
  const list = openList(trigger);
  if (list === null) throw new Error("the select did not open");
  return list;
}

/** Closes the open list with Escape, as the user would. */
function close(list: HTMLElement): void {
  fireEvent.keyDown(list, { key: "Escape" });
}

/** Picks the option with `value` as the user does: opens the list and presses the option. */
export function pickOption(trigger: Element, value: string): void {
  const list = open(trigger);
  const option = Array.from(list.querySelectorAll<HTMLElement>('[role="option"]')).find((item) => item.dataset["value"] === value);
  if (option === undefined) throw new Error(`no option ${JSON.stringify(value)}`);
  fireEvent.pointerDown(option, { pointerType: "mouse", button: 0 });
  fireEvent.mouseDown(option);
  fireEvent.pointerUp(option, { pointerType: "mouse", button: 0 });
  fireEvent.mouseUp(option);
  fireEvent.click(option);
  const still = openList(trigger);
  if (still !== null) close(still);
}

/** The options of the select, in order, as `[value, label]`; the list is opened and closed to read them. */
export function optionsOf(trigger: Element): [string, string][] {
  const list = open(trigger);
  const options = Array.from(list.querySelectorAll<HTMLElement>('[role="option"]')).map((item): [string, string] => [
    item.dataset["value"] ?? "",
    item.textContent ?? "",
  ]);
  close(list);
  return options;
}

/** The labels of the select's options, in order. */
export const optionTexts = (trigger: Element): string[] => optionsOf(trigger).map(([, label]) => label);

/** The select's chosen value, from the hidden input that sends it with a form ("" when nothing is chosen). */
export function selectValue(trigger: Element): string {
  return trigger.closest(".koe-ui-select")?.querySelector<HTMLInputElement>("input")?.value ?? "";
}
