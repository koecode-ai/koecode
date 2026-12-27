// The grouped form: a settings page, groups with a header, and rows whose label names
// and focuses the real controls.
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { FormFooter, FormGroup, FormHeader, FormRow, FormSection, Select, SettingsPage, Switch, TextField } from "../../src/index";

afterEach(cleanup);

describe("FormRow", () => {
  it("associates its label with a real TextField, so a click on it goes to the field", () => {
    render(
      <FormRow label="Session name">
        <TextField placeholder="Name" />
      </FormRow>,
    );
    const field = screen.getByLabelText("Session name");
    expect(field).toBe(screen.getByPlaceholderText("Name"));
    expect(field.id).not.toBe("");
    expect(screen.getByRole("textbox", { name: "Session name" })).toBe(field);
    const label = screen.getByText("Session name");
    expect(Array.from((field as HTMLInputElement).labels ?? [])).toEqual([label]);
    // A browser focuses a text field whose label is clicked; jsdom only runs the label's activation, a click on
    // the control it is for, so that click is what this checks.
    let clicks = 0;
    field.addEventListener("click", () => clicks++);
    fireEvent.click(label);
    expect(clicks).toBe(1);
  });

  it("names a Select and a Switch by their labels", () => {
    render(
      <FormGroup title="General">
        <FormRow label="Theme">
          <Select
            options={[
              { value: "light", label: "Light" },
              { value: "dark", label: "Dark" },
            ]}
            defaultValue="light"
          />
        </FormRow>
        <FormRow label="Start at login">
          <Switch />
        </FormRow>
      </FormGroup>,
    );
    expect(screen.getByLabelText("Theme").tagName).toBe("BUTTON");
    expect(screen.getByRole("combobox", { name: "Theme" })).toBe(screen.getByLabelText("Theme"));
    const toggle = screen.getByRole("switch", { name: "Start at login" });
    expect(screen.getByLabelText("Start at login")).toBe(toggle);
    fireEvent.click(screen.getByText("Start at login"));
    expect(toggle.getAttribute("aria-checked")).toBe("true");
  });

  it("keeps the control's own id and describes it with the detail", () => {
    render(
      <FormRow label="Port" detail="Between 1024 and 65535.">
        <TextField id="port" aria-describedby="port-hint" />
      </FormRow>,
    );
    const field = screen.getByLabelText("Port");
    expect(field.id).toBe("port");
    const ids = field.getAttribute("aria-describedby")?.split(" ") ?? [];
    expect(ids[0]).toBe("port-hint");
    expect(ids).toHaveLength(2);
    expect(document.getElementById(ids[1] ?? "")?.textContent).toBe("Between 1024 and 65535.");
    expect(screen.getByRole("textbox", { name: "Port" })).toBe(field);
  });

  it("points at a nested control through controlId and leaves its children alone", () => {
    render(
      <FormRow label="Path" controlId="path-field">
        <div data-testid="wrapper">
          <TextField id="path-field" />
        </div>
      </FormRow>,
    );
    expect(screen.getByLabelText("Path").id).toBe("path-field");
    expect(screen.getByTestId("wrapper").id).toBe("");
  });

  it("puts the label and the detail before the control, and draws a plain label without a control to name", () => {
    const { container } = render(
      <>
        <FormRow label="Shortcut" detail="Press to record." data-testid="row">
          <TextField />
        </FormRow>
        <FormRow label="Version">
          <span>1.0</span>
          <span>(build 3)</span>
        </FormRow>
      </>,
    );
    const row = screen.getByTestId("row");
    expect(row.className).toBe("koe-ui-form-row");
    const [text, control] = Array.from(row.children);
    expect(text?.className).toBe("koe-ui-form-row-text");
    expect(text?.querySelector(".koe-ui-form-row-detail")?.textContent).toBe("Press to record.");
    expect(control?.className).toBe("koe-ui-form-row-control");
    expect(container.querySelectorAll("label")).toHaveLength(1);
    expect(screen.getByText("Version").tagName).toBe("SPAN");
  });
});

describe("FormGroup", () => {
  it("draws a header with its symbol and title that names the group, the rows in one container and a footer", () => {
    render(
      <FormGroup title="System" icon="gearshape" footer="Applies to every window." data-testid="group">
        <FormRow label="One">
          <Switch />
        </FormRow>
      </FormGroup>,
    );
    const group = screen.getByRole("group", { name: "System" });
    expect(group).toBe(screen.getByTestId("group"));
    const [header, rows, footer] = Array.from(group.children);
    expect(header?.className).toBe("koe-ui-form-group-header");
    expect(header?.querySelector("svg")).not.toBeNull();
    expect(rows?.className).toBe("koe-ui-form-group-rows");
    expect(footer?.className).toBe("koe-ui-form-footer");
    expect(footer?.textContent).toBe("Applies to every window.");
  });
});

describe("SettingsPage and FormFooter", () => {
  it("holds its groups in one centred column and passes attributes through", () => {
    render(
      <SettingsPage data-testid="page" className="mine">
        <FormGroup title="A" />
        <FormGroup title="B" />
      </SettingsPage>,
    );
    const page = screen.getByTestId("page");
    expect(page.className).toBe("koe-ui-settings-page mine");
    const column = page.firstElementChild;
    expect(column?.className).toBe("koe-ui-settings-page-column");
    expect(column?.children).toHaveLength(2);
  });

  it("draws a footer on its own", () => {
    render(<FormFooter data-testid="footer">Note</FormFooter>);
    expect(screen.getByTestId("footer").className).toBe("koe-ui-form-footer");
  });
});

describe("FormRow with a value", () => {
  it("shows a fact at the trailing edge in secondary text, with no control and a label for nothing", () => {
    const { container } = render(<FormRow label="Version" value={<span data-version="">{"0.4.0"}</span>} />);
    const value = container.querySelector(".koe-ui-form-row-control > .koe-ui-form-row-value");
    expect(value?.textContent).toBe("0.4.0");
    expect(value?.querySelector("[data-version]")).not.toBeNull();
    expect(container.querySelector("label")).toBeNull();
    expect(container.querySelector(".koe-ui-form-row-label")?.textContent).toBe("Version");
  });
});

describe("FormHeader and FormSection", () => {
  it("draws the group header on its own: the symbol and the title", () => {
    const { container } = render(<FormHeader title="Language" icon="globe" />);
    const header = container.querySelector(".koe-ui-form-group-header");
    expect(header?.querySelector("svg")?.getAttribute("data-icon")).toBe("globe");
    expect(header?.textContent).toBe("Language");
  });

  it("is a region named by its header, over content of its own", () => {
    render(
      <FormSection title="Engines" icon="iphone" data-section="engines">
        <FormGroup>
          <FormRow label="Name" value="Own" />
        </FormGroup>
        <FormFooter>{"Footer"}</FormFooter>
      </FormSection>,
    );
    const region = screen.getByRole("region", { name: "Engines" });
    expect(region.tagName).toBe("SECTION");
    expect(region.dataset["section"]).toBe("engines");
    expect(region.querySelector(".koe-ui-form-group-header svg")?.getAttribute("data-icon")).toBe("iphone");
    const content = region.querySelector(".koe-ui-form-section-content");
    expect([...(content?.children ?? [])].map((child) => child.className)).toEqual(["koe-ui-form-group", "koe-ui-form-footer"]);
  });

  it("can leave the header to its content, still named by a text title", () => {
    render(
      <FormSection title="Voice" headerHidden>
        <FormGroup title="Language" icon="globe" />
      </FormSection>,
    );
    const region = screen.getByRole("region", { name: "Voice" });
    expect(region.querySelectorAll(".koe-ui-form-group-header")).toHaveLength(1);
    expect(region.querySelector(".koe-ui-form-group-header")?.textContent).toBe("Language");
  });
});
