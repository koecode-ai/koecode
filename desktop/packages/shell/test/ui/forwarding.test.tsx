import { cleanup, render, screen } from "@testing-library/react";
import { cloneElement, createRef } from "react";
import { afterEach, expect, it } from "vitest";
import { Badge, Button, EmptyState, IconButton, Progress, Segmented, TextArea, TextField } from "../../src/index";

afterEach(cleanup);

const attributes = {
  className: "feature",
  id: "control",
  "data-testid": "control",
  title: "Title",
  "aria-describedby": "hint",
  style: { marginLeft: 4 },
};

it.each([
  ["button", () => <Button {...attributes}>Go</Button>],
  ["text-field", () => <TextField {...attributes} />],
  ["text-area", () => <TextArea {...attributes} />],
  ["icon-button", () => <IconButton {...attributes} icon="ellipsis" label="More" />],
  ["progress", () => <Progress {...attributes} value={1} />],
  ["segmented", () => <Segmented {...attributes} aria-label="Columns" items={[{ value: "todo", label: "To do" }]} onChange={() => {}} />],
  ["empty-state", () => <EmptyState {...attributes} symbol="doc.text" headline="Empty" aria-label="Inbox" />],
  ["badge", () => <Badge {...attributes} count={7} />],
] as const)("%s forwards attributes and ref to its root", (name, control) => {
  const ref = createRef<HTMLElement>();
  render(cloneElement(control(), { ref }));
  const root = screen.getByTestId("control");
  expect(ref.current).toBe(root);
  expect(root.classList).toContain("koe-ui-" + name);
  expect(root.classList).toContain("feature");
  expect(root.id).toBe(attributes.id);
  expect(root.title).toBe(attributes.title);
  expect(root.style.marginLeft).toBe("4px");
  expect(root.getAttribute("aria-describedby")).toBe("hint");
  if (name === "empty-state") expect(root.getAttribute("aria-label")).toBe("Inbox");
});
