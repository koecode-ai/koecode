/*
 * The colour of a full-screen program's edges. xterm paints whole cells: the strip it keeps for its scroll bar and
 * the part of a cell that does not fit stay in the theme's background. A TUI that paints its own background
 * (OpenCode's, near black) then looks boxed in a lighter frame, with its last rows apart from the panel. On the
 * alternate screen the terminal takes the TUI's background at its corners for its own, as Ghostty's
 * `window-padding-color = extend` does, so the TUI reaches the panel's edges.
 */

/** The cells' API this needs: the one of `@xterm/xterm` and `@xterm/headless`. */
interface EdgeCell {
  isBgRGB(): boolean;
  isBgPalette(): boolean;
  getBgColor(): number;
}

interface EdgeBuffer {
  readonly type: "normal" | "alternate";
  getLine(y: number): { getCell(x: number): EdgeCell | undefined } | undefined;
}

/**
 * The background a program on the alternate screen paints at its right corners, both the same, as `#rrggbb`;
 * undefined on the normal screen, with the default background there, or with one of the 16 theme colours (the
 * theme's own). 256-colour backgrounds take xterm's palette.
 */
export function edgeBackground(buffer: EdgeBuffer, cols: number, rows: number): string | undefined {
  if (buffer.type !== "alternate" || cols <= 0 || rows <= 0) return undefined;
  const top = cellBackground(buffer.getLine(0)?.getCell(cols - 1));
  const bottom = cellBackground(buffer.getLine(rows - 1)?.getCell(cols - 1));
  return top !== undefined && top === bottom ? top : undefined;
}

function cellBackground(cell: EdgeCell | undefined): string | undefined {
  if (cell === undefined) return undefined;
  if (cell.isBgRGB()) return hex(cell.getBgColor());
  if (!cell.isBgPalette()) return undefined;
  const index = cell.getBgColor();
  if (index < 16 || index > 255) return undefined;
  if (index >= 232) {
    const level = 8 + (index - 232) * 10;
    return hex((level << 16) | (level << 8) | level);
  }
  const cube = index - 16;
  const step = (n: number) => (n === 0 ? 0 : 55 + n * 40);
  return hex((step(Math.floor(cube / 36)) << 16) | (step(Math.floor(cube / 6) % 6) << 8) | step(cube % 6));
}

function hex(rgb: number): string {
  return `#${(rgb & 0xffffff).toString(16).padStart(6, "0")}`;
}
