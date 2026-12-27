/*
 * The `controls` screen: every native control with no class, as base.css draws it, in its normal, disabled and
 * focused states, and the icons of @koe/shell (every SF Symbol of the map and FileIcon). A
 * development-only gallery: its labels are not app texts (it lives outside src/, which the texts check scans).
 * Later primitives of @koe/shell add their own section here.
 */
import { FileIcon, Icon } from "@koe/shell";
import type { ReactNode } from "react";
import { SYMBOLS, type SymbolName } from "../../packages/shell/src/icons/symbols";

/** The selector the `controls` entry focuses before the shot: the focus ring of a bare button. */
export const FOCUSED_CONTROL = "#koe-screens-focused";

const FILE_SAMPLES = ["package.json", "README.md", "main.go", "app.tsx", "styles.css", "index.html", "Dockerfile", "notes.txt", "photo.png", "Cargo.toml", "unknown.zzz"];

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="koe-screens-section">
      <h2>{title}</h2>
      {children}
    </section>
  );
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="koe-screens-row">
      <span className="koe-screens-label">{label}</span>
      <div className="koe-screens-cells">{children}</div>
    </div>
  );
}

/** The gallery of bare controls and icons. */
export function ControlsGallery() {
  return (
    <div className="koe-screens-gallery">
      <Section title="Buttons">
        <Row label="button">
          <button type="button">Button</button>
          <button type="button" id="koe-screens-focused">
            Focused
          </button>
          <button type="button" disabled>
            Disabled
          </button>
          <button type="button">
            <Icon name="plus" />
            With icon
          </button>
        </Row>
      </Section>

      <Section title="Fields">
        <Row label="input">
          <input type="text" defaultValue="Orbit Notes" aria-label="text" />
          <input type="text" placeholder="Placeholder" aria-label="placeholder" />
          <input type="text" defaultValue="Disabled" disabled aria-label="disabled text" />
        </Row>
        <Row label="search, number">
          <input type="search" placeholder="Search" aria-label="search" />
          <input type="number" defaultValue={42} aria-label="number" />
          <input type="password" defaultValue="secret" aria-label="password" />
        </Row>
        <Row label="select">
          <select defaultValue="system" aria-label="select">
            <option value="system">System</option>
            <option value="light">Light</option>
            <option value="dark">Dark</option>
          </select>
          <select defaultValue="b" disabled aria-label="disabled select">
            <option value="b">Disabled</option>
          </select>
        </Row>
        <Row label="textarea">
          <textarea rows={3} defaultValue={"A notes app that works offline\nand syncs when it can."} aria-label="textarea" />
          <textarea rows={3} placeholder="Disabled" disabled aria-label="disabled textarea" />
        </Row>
      </Section>

      <Section title="Choices and progress">
        <Row label="checkbox">
          <label>
            <input type="checkbox" defaultChecked /> Checked
          </label>
          <label>
            <input type="checkbox" /> Unchecked
          </label>
          <label>
            <input type="checkbox" defaultChecked disabled /> Disabled
          </label>
        </Row>
        <Row label="radio">
          <label>
            <input type="radio" name="koe-screens-radio" defaultChecked /> One
          </label>
          <label>
            <input type="radio" name="koe-screens-radio" /> Two
          </label>
          <label>
            <input type="radio" name="koe-screens-radio-off" disabled /> Disabled
          </label>
        </Row>
        <Row label="switch">
          <label>
            <input type="checkbox" role="switch" defaultChecked /> On
          </label>
          <label>
            <input type="checkbox" role="switch" /> Off
          </label>
          <label>
            <input type="checkbox" role="switch" defaultChecked disabled /> Disabled
          </label>
        </Row>
        <Row label="progress">
          <progress value={0.35} aria-label="progress" />
          <progress value={1} aria-label="complete" />
        </Row>
        <Row label="link">
          <a href="#controls">A link</a>
        </Row>
      </Section>

      <Section title="Icons (SF Symbol names)">
        <div className="koe-screens-icons">
          {(Object.keys(SYMBOLS) as SymbolName[]).map((name) => (
            <span key={name} className="koe-screens-icon" title={name}>
              <Icon name={name} />
              <span>{name}</span>
            </span>
          ))}
        </div>
        <Row label="semibold, 20 and 12 px">
          <Icon name="gearshape" weight="semibold" />
          <Icon name="gearshape" size={20} />
          <Icon name="gearshape" size={12} />
          <Icon name="arrow.triangle.branch" size={20} weight="semibold" />
        </Row>
      </Section>

      <Section title="File icons">
        <Row label="files">
          {FILE_SAMPLES.map((name) => (
            <span key={name} className="koe-screens-icon">
              <FileIcon name={name} />
              <span>{name}</span>
            </span>
          ))}
        </Row>
        <Row label="folders">
          <span className="koe-screens-icon">
            <FileIcon name="web" directory />
            <span>closed</span>
          </span>
          <span className="koe-screens-icon">
            <FileIcon name="web" directory expanded />
            <span>expanded</span>
          </span>
        </Row>
      </Section>
    </div>
  );
}
