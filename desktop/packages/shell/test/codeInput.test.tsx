import { cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { CodeInput } from "../src/ui/CodeInput";

afterEach(cleanup);

it.each([4, 6, 8])("edits and pastes a %i digit code through one accessible field", length => {
  const complete = vi.fn();
  const view = render(<CodeInput label="PIN" length={length} onComplete={complete} />);
  const field = view.getByRole("textbox", { name: "PIN" }) as HTMLInputElement;
  expect(view.container.querySelectorAll('[aria-hidden="true"]')).toHaveLength(length);
  fireEvent.change(field, { target: { value: "12a3" } });
  expect(field.value).toBe("123");
  fireEvent.change(field, { target: { value: "13" } });
  expect(field.value).toBe("13");
  expect(complete).not.toHaveBeenCalled();
  fireEvent.paste(field, { clipboardData: { getData: () => "00 45-6789" } });
  expect(complete).toHaveBeenCalledTimes(1);
  expect(complete).toHaveBeenCalledWith("00456789".slice(0, length));
  view.rerender(<CodeInput label="PIN" length={length} disabled onComplete={complete} />);
  fireEvent.paste(field, { clipboardData: { getData: () => "12345678" } });
  expect(complete).toHaveBeenCalledTimes(1);
});
