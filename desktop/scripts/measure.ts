/**
 * The harness's measuring pass (`npm run screenshots -- --measure`): on every screen it reads the boxes
 * (`getBoundingClientRect`, CSS pixels, the captures' 1×) of the elements the Mac fixes in size, and checks them
 * against the size tokens of packages/shell/src/theme/tokens.css:
 *
 * - controls: a regular control is 28 high (--koe-control-h), a small one 22 (--koe-control-h-sm) and a large one 32
 *   (--koe-control-h-lg); a bordered native control without a class may be any of the three;
 * - headers and toolbars: 36 high (--koe-header-h);
 * - the session's tab rail: 44 wide (--koe-rail-w);
 * - the session's bar: 48 high (--koe-bar-h) while its field holds one line;
 *   a few controls the Mac draws at its own size are left out (MAC_SIZED below), and so is a bordered native button
 *   that holds more than one line (a card);
 * - neighbouring headers (side by side, as in a split session or the files and git tabs): their bottom edges, and the
 *   tops of the content under them, on one line;
 * - lists: rows of one kind one height, a list row's leading symbol in one column and centred on its text, its
 *   trailing accessory ending in one column (the same distance from the row's edge), and a symbol-only button's symbol
 *   in its middle, both ways, level with the button before it;
 * - text cut through without an ellipsis, and horizontal scroll bars where the Mac has none;
 * - text covered by something that floats over it (positioned absolute, fixed or sticky, not a dialog, menu or
 *   notice that lies over the window on purpose): the floating thing, not the text, is what the pointer finds there.
 *
 * `collectMeasures` runs in the page (Playwright serialises it, so it uses nothing from outside its body);
 * `outOfRange` and `report` run in Node over what it returns.
 */

export type MeasureKind = "control" | "header" | "rail" | "bar" | "align" | "row" | "column" | "baseline" | "clip" | "scroll" | "cover";

export interface Measure {
  readonly kind: MeasureKind;
  /** The element: its tag, first classes, label and position, enough to find it in the capture. */
  readonly element: string;
  /** What was measured. */
  readonly axis: "height" | "width" | "bottom" | "content-top" | "left" | "right" | "centre" | "centre-x" | "overflow" | "overlap";
  readonly actual: number;
  /** The accepted values: any of them within the tolerance passes. */
  readonly expected: readonly number[];
}

/** The tolerance of the requirements for a size: ±1 px at 1×. */
export const TOLERANCE = 1;
/** Two edges «on one line»: less than a device pixel apart at the captures' scale 2. */
export const ALIGN_TOLERANCE = 0.5;

/** The measures of `measures` that miss every expected value by more than their tolerance. */
export function outOfRange(measures: readonly Measure[]): Measure[] {
  return measures.filter((m) => {
    const tolerance = m.kind === "align" || m.kind === "column" ? ALIGN_TOLERANCE : TOLERANCE;
    return !m.expected.some((value) => Math.abs(m.actual - value) <= tolerance + 1e-6);
  });
}

/** One line per measure out of range, under its screen and theme. */
export function report(results: readonly { screen: string; theme: string; measures: readonly Measure[] }[]): string {
  const lines: string[] = [];
  for (const { screen, theme, measures } of results) {
    for (const m of outOfRange(measures)) {
      lines.push(`${screen} (${theme}): ${m.kind} ${m.axis} ${round(m.actual)} not ${m.expected.join("/")}: ${m.element}`);
    }
  }
  return lines.join("\n");
}

function round(value: number): number {
  return Math.round(value * 100) / 100;
}

/** Runs in the page: the measures of the window (or gallery) on screen now. */
export function collectMeasures(): Measure[] {
  const CONTROL = 28;
  const CONTROL_SM = 22;
  const CONTROL_LG = 32;
  const HEADER = 36;
  const RAIL = 44;
  const BAR = 48;
  /** How far apart two headers may sit and still count as neighbours (a 1 px divider, a split handle). */
  const NEIGHBOUR_GAP = 8;

  /** Controls the Mac sizes itself, not at a control height. */
  const MAC_SIZED = [
    // The permission prompt's buttons: 15 medium with 12 above and below (SharedPermissionPromptView.swift).
    ".koe-prompt-choice",
    // The theme buttons of Settings › General: 8 above and below a line (SharedGeneralSettingsView.swift).
    ".koe-appearance-themes",
    // The task board's area chips: callout with 4 above and below (TaskBoardView.swift).
    ".koe-area-filter-chip",
    // A question's options: 15 medium (and a description) with 10 above and below (SharedAskUserQuestionView.swift).
    ".koe-prompt-option",
    // The sidebar's compact list selector: 22×16 segments in a track padded 2, 20 high (SessionListFilterViews.swift).
    ".koe-sidebar-list-selector",
    // The header's island: its buttons (the focused panel's actions, drawn through a slot, and «Cerrar panel») fill one
    // capsule (--koe-island-h, 28 on macOS) inside its 1 px border, as Xcode's pairs of buttons; the capsule, not each
    // button, has the control's height.
    ".koe-session-pair .koe-ui-icon-button",
    // Settings' back button, a round island of its own before the breadcrumbs': as high as the islands of each system's
    // bar (--koe-island-h), not a control's height.
    '.koe-ui-icon-button[data-island="back"]',
  ].join(",");

  const out: Measure[] = [];
  const viewport = { width: document.documentElement.clientWidth, height: document.documentElement.scrollHeight };

  const visible = (element: Element): DOMRect | null => {
    if (element.getClientRects().length === 0) return null;
    const box = element.getBoundingClientRect();
    if (box.width === 0 || box.height === 0) return null;
    if (box.right <= 0 || box.bottom <= 0 || box.left >= viewport.width || box.top >= viewport.height) return null;
    const style = getComputedStyle(element);
    if (style.visibility === "hidden" || style.display === "contents") return null;
    for (let node: Element | null = element; node !== null; node = node.parentElement) {
      if (getComputedStyle(node).opacity === "0") return null;
    }
    return box;
  };

  const describe = (element: Element, box: DOMRect): string => {
    const classes = [...element.classList].slice(0, 3).map((name) => `.${name}`).join("");
    const label = (element.getAttribute("aria-label") ?? element.getAttribute("title") ?? element.textContent ?? "").trim().replace(/\s+/g, " ").slice(0, 32);
    return `${element.tagName.toLowerCase()}${classes}${label === "" ? "" : ` «${label}»`} at ${Math.round(box.left)},${Math.round(box.top)}`;
  };

  const push = (kind: MeasureKind, element: Element, box: DOMRect, axis: Measure["axis"], actual: number, expected: number[]) => {
    out.push({ kind, element: describe(element, box), axis, actual, expected });
  };

  // Controls: the primitives by their size attribute.
  const sized = (element: Element): number[] => {
    const size = element.closest("[data-size]")?.getAttribute("data-size");
    if (size === "sm" || size === "small") return [CONTROL_SM];
    if (size === "lg" || size === "large") return [CONTROL_LG];
    return [CONTROL];
  };
  const PRIMITIVE_CONTROLS = [
    '.koe-ui-button:not([data-variant="link"], [data-variant="plain"])',
    ".koe-ui-icon-button",
    ".koe-ui-text-field",
    ".koe-ui-select-control",
    ".koe-ui-segmented",
  ];
  const seen = new Set<Element>();
  for (const element of document.querySelectorAll(PRIMITIVE_CONTROLS.join(","))) {
    seen.add(element);
    if (element.matches(MAC_SIZED)) continue;
    const box = visible(element);
    if (box !== null) push("control", element, box, "height", box.height, sized(element));
  }
  for (const element of document.querySelectorAll(".koe-ui-tab-strip[data-size='small'] .koe-ui-tab-strip-button")) {
    seen.add(element);
    const box = visible(element);
    if (box !== null) push("control", element, box, "height", box.height, [CONTROL_SM]);
  }
  // Native controls without a primitive: a bordered push button, pop-up or single-line field (base.css's look).
  const SINGLE_LINE = 'input:not([type]), input[type="text"], input[type="search"], input[type="url"], input[type="email"], input[type="password"], input[type="number"], input[type="tel"]';
  for (const element of document.querySelectorAll(`button, select:not([multiple], [size]), ${SINGLE_LINE}`)) {
    if (seen.has(element) || element.matches(MAC_SIZED) || element.closest(".koe-ui-segmented, .koe-ui-select, .koe-ui-tab-strip, .koe-ui-tab-rail")) continue;
    const style = getComputedStyle(element);
    // A card: its content is taller than one and a half lines.
    const fontSize = parseFloat(style.fontSize);
    const lineHeight = style.lineHeight === "normal" ? fontSize * 1.2 : parseFloat(style.lineHeight);
    const inner = element.getBoundingClientRect().height - ["padding-top", "padding-bottom", "border-top-width", "border-bottom-width"].reduce((sum, name) => sum + parseFloat(style.getPropertyValue(name)), 0);
    if (inner > lineHeight * 1.5) continue;
    const bordered = ["Top", "Bottom", "Left", "Right"].every((side) => {
      const width = parseFloat(style.getPropertyValue(`border-${side.toLowerCase()}-width`));
      const color = style.getPropertyValue(`border-${side.toLowerCase()}-color`);
      return width > 0 && style.getPropertyValue(`border-${side.toLowerCase()}-style`) !== "none" && !/rgba\(.*,\s*0\)$|transparent/.test(color);
    });
    if (!bordered) continue;
    const box = visible(element);
    if (box !== null) push("control", element, box, "height", box.height, [CONTROL_SM, CONTROL, CONTROL_LG]);
  }

  // Headers and toolbars.
  const HEADERS = [".koe-ui-panel-header", ".koe-ui-toolbar", '.koe-ui-tab-strip[data-size="regular"]', ".koe-files-tabbar", ".koe-area-filter"];
  const headers: { element: Element; box: DOMRect }[] = [];
  for (const element of document.querySelectorAll(HEADERS.join(","))) {
    // A header inside another header (a tab strip in a toolbar) is measured as the outer one.
    if (element.parentElement?.closest(HEADERS.join(",")) != null) continue;
    const box = visible(element);
    if (box === null) continue;
    headers.push({ element, box });
    push("header", element, box, "height", box.height, [HEADER]);
  }

  // The tab rail and the session's bar, but a bar whose field holds more than a line (it grows with it).
  for (const element of document.querySelectorAll(".koe-ui-tab-rail")) {
    const box = visible(element);
    if (box !== null) push("rail", element, box, "width", box.width, [RAIL]);
  }
  for (const element of document.querySelectorAll('.koe-slot[data-slot="session.statusBar"]')) {
    const input = element.querySelector<HTMLTextAreaElement>(".koe-chat-input");
    if (input !== null && input.scrollHeight > parseFloat(getComputedStyle(input).lineHeight) * 1.5) continue;
    const box = visible(element);
    if (box !== null) push("bar", element, box, "height", box.height, [BAR]);
  }

  // Neighbouring headers: side by side (a small gap between them) and level (their boxes overlap vertically).
  const contentTop = (element: Element): number | null => {
    for (let next = element.nextElementSibling; next !== null; next = next.nextElementSibling) {
      const box = visible(next);
      if (box !== null) return box.top;
    }
    return null;
  };
  for (const a of headers) {
    for (const b of headers) {
      if (a === b) continue;
      const gap = b.box.left - a.box.right;
      if (gap < -1 || gap > NEIGHBOUR_GAP) continue;
      if (a.box.top >= b.box.bottom || b.box.top >= a.box.bottom) continue;
      push("align", b.element, b.box, "bottom", b.box.bottom, [a.box.bottom]);
      const topA = contentTop(a.element);
      const topB = contentTop(b.element);
      if (topA !== null && topB !== null) push("align", b.element, b.box, "content-top", topB, [topA]);
    }
  }

  // Lists: in one scrolling list, rows of one kind are one height, and a `ListRow`'s leading symbol sits in one
  // column with its centre on the centre of the text beside it. A `ListRow`'s kind is its classes, density and
  // whether it has a second line; another row's (a card, a server) is also every class inside it, since what it
  // holds may make it taller.
  const ROWS = [".koe-ui-list-row", ".koe-process-chip", ".koe-plan-step-row", ".koe-mcp-server", ".koe-task-card"];
  const scroller = (element: Element): Element => {
    for (let node = element.parentElement; node !== null; node = node.parentElement) {
      if (/auto|scroll/.test(getComputedStyle(node).overflowY)) return node;
    }
    return document.body;
  };
  const own = (element: Element) => [...element.classList].sort().join(".");
  const kindOf = (element: Element): string => {
    if (element.classList.contains("koe-ui-list-row")) {
      return `${own(element)}|${element.getAttribute("data-density") ?? ""}|${element.querySelector(":scope > .koe-ui-list-row-text > .koe-ui-list-row-subtitle") === null ? 1 : 2}`;
    }
    const inner = new Set<string>();
    for (const child of element.querySelectorAll("[class]")) for (const name of child.classList) if (name.startsWith("koe-")) inner.add(name);
    return `${own(element)}|${[...inner].sort().join(".")}`;
  };
  type Row = { element: Element; box: DOMRect };
  const add = (map: Map<string, Row[]>, key: string, row: Row) => map.set(key, [...(map.get(key) ?? []), row]);
  const byHeight = new Map<string, Row[]>();
  const byColumn = new Map<string, Row[]>();
  const lists = new Map<Element, number>();
  for (const element of document.querySelectorAll(ROWS.join(","))) {
    const box = visible(element);
    if (box === null) continue;
    const list = scroller(element);
    if (!lists.has(list)) lists.set(list, lists.size);
    const id = lists.get(list)!;
    add(byHeight, `${id}|${kindOf(element)}`, { element, box });
    if (element.classList.contains("koe-ui-list-row")) add(byColumn, `${id}|${own(element)}`, { element, box });
  }
  const centreY = (box: DOMRect) => box.top + box.height / 2;
  const centreX = (box: DOMRect) => box.left + box.width / 2;
  const mostCommon = (values: number[]): number => {
    const rounded = values.map((value) => Math.round(value * 2) / 2);
    return rounded.reduce((best, value) => (rounded.filter((v) => v === value).length > rounded.filter((v) => v === best).length ? value : best), rounded[0]!);
  };
  for (const rows of byHeight.values()) {
    if (rows.length < 2) continue;
    const common = mostCommon(rows.map((row) => row.box.height));
    for (const { element, box } of rows) push("row", element, box, "height", box.height, [common]);
  }
  for (const rows of byColumn.values()) {
    const symbols: { element: Element; box: DOMRect; offset: number }[] = [];
    for (const { element, box } of rows) {
      const leading = element.querySelector(":scope > .koe-ui-list-row-leading");
      const text = element.querySelector(":scope > .koe-ui-list-row-text");
      if (leading === null || text === null) continue;
      // The symbol itself: the last drawn thing of the leading column (a tree row's file icon, after its chevron).
      const drawn = [...leading.querySelectorAll("svg, img, .koe-ui-project-badge")].filter((node) => node.parentElement?.closest("svg") == null);
      const symbol = drawn.at(-1) ?? leading;
      const symbolBox = visible(symbol);
      const textBox = visible(text);
      if (symbolBox === null || textBox === null) continue;
      const paddingLeft = parseFloat(getComputedStyle(element).paddingLeft);
      symbols.push({ element, box, offset: symbolBox.left + symbolBox.width / 2 - box.left - paddingLeft });
      push("baseline", element, box, "centre", centreY(symbolBox), [centreY(textBox)]);
    }
    if (symbols.length < 2) continue;
    const column = mostCommon(symbols.map((symbol) => symbol.offset));
    for (const { element, box, offset } of symbols) push("column", element, box, "centre", offset, [column]);
  }
  // A `ListRow`'s trailing accessory: what it draws last (a dot, a chevron) ends the same distance from the row's
  // right edge in every row of its kind, whatever the accessory holds before it or keeps out of sight.
  for (const rows of byColumn.values()) {
    const ends: { element: Element; box: DOMRect; inset: number }[] = [];
    for (const { element, box } of rows) {
      const accessory = element.querySelector(":scope > .koe-ui-list-row-accessory");
      if (accessory === null) continue;
      const drawn = [...accessory.querySelectorAll("*")].filter((node) => node.childElementCount === 0 || node.matches("svg")).filter((node) => node.parentElement?.closest("svg") == null);
      const right = Math.max(...drawn.map((node) => visible(node)?.right ?? Number.NEGATIVE_INFINITY));
      if (!Number.isFinite(right)) continue;
      ends.push({ element, box, inset: box.right - parseFloat(getComputedStyle(element).paddingRight) - right });
    }
    if (ends.length < 2) continue;
    const column = mostCommon(ends.map((end) => end.inset));
    for (const { element, box, inset } of ends) push("column", element, box, "right", inset, [column]);
  }

  // A button that only holds a symbol: the symbol in its middle, and level with the controls beside it.
  for (const element of document.querySelectorAll("button")) {
    const symbols = element.querySelectorAll("svg");
    const symbol = symbols.length === 1 ? symbols[0]! : null;
    if (symbol === null || (element.textContent ?? "").trim() !== "" || element.querySelector("img") !== null) continue;
    const box = visible(element);
    const symbolBox = visible(symbol);
    if (box === null || symbolBox === null) continue;
    push("baseline", element, box, "centre", centreY(symbolBox), [centreY(box)]);
    push("baseline", element, box, "centre-x", centreX(symbolBox), [centreX(box)]);
    // The button before it on the same line (a chip's toggle after its name).
    const previous = element.previousElementSibling;
    const previousBox = previous === null ? null : visible(previous);
    if (previous !== null && previousBox !== null && previous.matches("button") && previousBox.right <= box.left + 1 && previousBox.top < box.bottom && box.top < previousBox.bottom) {
      push("baseline", element, box, "centre", centreY(box), [centreY(previousBox)]);
    }
  }

  // Text cut by a box that hides what overflows it (no ellipsis), and horizontal scroll bars.
  // What the Mac scrolls sideways too: the editors and the terminal, code, tables and the editor's tab strip.
  const OWN_SCROLLERS = ".monaco-editor, .xterm, .koe-terminal, pre, code, table, .koe-ui-tab-strip, .koe-chat-diff-lines";
  for (const element of document.querySelectorAll("body *")) {
    if (element.closest(".monaco-editor, .xterm, svg") !== null) continue;
    const hasText = [...element.childNodes].some((node) => node.nodeType === Node.TEXT_NODE && (node.textContent ?? "").trim() !== "");
    const style = getComputedStyle(element);
    if (/auto|scroll/.test(style.overflowX) && element.scrollWidth > element.clientWidth + 1 && element.closest(OWN_SCROLLERS) === null) {
      const box = visible(element);
      if (box !== null) push("scroll", element, box, "overflow", element.scrollWidth - element.clientWidth, [0]);
    }
    if (!hasText) continue;
    const box = visible(element);
    if (box === null) continue;
    // Its own text past its edge, cut without an ellipsis.
    if (/hidden|clip/.test(style.overflowX) && style.textOverflow !== "ellipsis" && element.scrollWidth > element.clientWidth + 1) {
      push("clip", element, box, "overflow", element.scrollWidth - element.clientWidth, [0]);
      continue;
    }
    // Its box past the edge of an ancestor that hides what overflows it, unless it is out of sight (a closed fold).
    for (let node = element.parentElement; node !== null && node !== document.body; node = node.parentElement) {
      const clip = getComputedStyle(node);
      // Inside something that scrolls, what is out of sight is scrolled away, not cut.
      if (/auto|scroll/.test(clip.overflowX) || /auto|scroll/.test(clip.overflowY)) break;
      // A box that ends its line in an ellipsis draws one where the text is cut.
      if (clip.textOverflow === "ellipsis") break;
      const x = /hidden|clip/.test(clip.overflowX);
      const y = /hidden|clip/.test(clip.overflowY);
      if (!x && !y) continue;
      const edge = node.getBoundingClientRect();
      const past = Math.max(x ? Math.max(edge.left - box.left, box.right - edge.right) : 0, y ? Math.max(edge.top - box.top, box.bottom - edge.bottom) : 0);
      const outside = box.right <= edge.left || box.left >= edge.right || box.bottom <= edge.top || box.top >= edge.bottom;
      if (past > 1 && !outside) {
        push("clip", element, box, "overflow", past, [0]);
        break;
      }
    }
  }

  // Text under something that floats over it. The floating things: positioned out of the flow, holding something
  // drawn, and not a layer that covers the window on purpose (a dialog, a menu, a popover, a tooltip, the notes and the
  // provisional message that float above the session's bar like the Mac's banners, on an opaque fill; while a tab is
  // dragged, the chip at the pointer and the drop's preview over the panels).
  const LAYERS = 'dialog, [role="dialog"], [role="alertdialog"], [role="menu"], [role="listbox"], [role="tooltip"], [aria-modal], [popover], [data-base-ui-portal], .koe-ui-dialog-backdrop, .koe-ui-dialog, .koe-ui-popover, .koe-chat-bar-notes, .koe-ui-drag-overlay, .koe-panel-drop';
  const floating: { element: Element; box: DOMRect }[] = [];
  for (const element of document.querySelectorAll("body *")) {
    if (!/absolute|fixed|sticky/.test(getComputedStyle(element).position)) continue;
    if (element.closest(`${LAYERS}, .monaco-editor, .xterm, svg`) !== null) continue;
    const box = visible(element);
    if (box === null || box.width * box.height > (viewport.width * viewport.height) / 4) continue;
    floating.push({ element, box });
  }
  // The part of `box` that its clipping ancestors (scrollers, hidden overflow) leave in sight.
  const inSight = (element: Element, box: DOMRect): DOMRect | null => {
    let { left, top, right, bottom } = box;
    for (let node = element.parentElement; node !== null && node !== document.body; node = node.parentElement) {
      const style = getComputedStyle(node);
      if (style.overflowX === "visible" && style.overflowY === "visible") continue;
      const edge = node.getBoundingClientRect();
      left = Math.max(left, edge.left);
      top = Math.max(top, edge.top);
      right = Math.min(right, edge.right);
      bottom = Math.min(bottom, edge.bottom);
    }
    return right - left > 1 && bottom - top > 1 ? new DOMRect(left, top, right - left, bottom - top) : null;
  };
  if (floating.length > 0) {
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    const reported = new Set<Element>();
    for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
      const owner = node.parentElement;
      if (owner === null || reported.has(owner) || (node.textContent ?? "").trim() === "") continue;
      if (owner.closest(".monaco-editor, .xterm, svg") !== null || visible(owner) === null) continue;
      const range = document.createRange();
      range.selectNodeContents(node);
      for (const line of range.getClientRects()) {
        const shown = inSight(owner, line);
        if (shown === null) continue;
        const cover = floating.find(({ element, box }) => {
          if (element.contains(owner) || owner.contains(element)) return false;
          const left = Math.max(shown.left, box.left);
          const right = Math.min(shown.right, box.right);
          const top = Math.max(shown.top, box.top);
          const bottom = Math.min(shown.bottom, box.bottom);
          if (right - left <= 1 || bottom - top <= 1) return false;
          // On top where they meet: the pointer finds the floating thing, not the text.
          const hit = document.elementFromPoint((left + right) / 2, (top + bottom) / 2);
          return hit !== null && element.contains(hit) && !hit.contains(owner);
        });
        if (cover === undefined) continue;
        const width = Math.min(shown.right, cover.box.right) - Math.max(shown.left, cover.box.left);
        push("cover", owner, shown, "overlap", width, [0]);
        out[out.length - 1] = { ...out[out.length - 1]!, element: `${out[out.length - 1]!.element} under ${describe(cover.element, cover.box)}` };
        reported.add(owner);
        break;
      }
    }
  }
  return out;
}
