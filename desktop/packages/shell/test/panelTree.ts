import type { PanelLayout, PanelNode, SessionTabId } from "../src/index";

/** A layout written as a tree: a tab is a leaf; `h(…)` and `v(…)` a split, with its sizes first when they matter. */
type Shape = SessionTabId | { axis: "horizontal" | "vertical"; sizes?: number[]; children: Shape[] };
export const h = (...args: (Shape | number[])[]): Shape => split("horizontal", args);
export const v = (...args: (Shape | number[])[]): Shape => split("vertical", args);
function split(axis: "horizontal" | "vertical", args: (Shape | number[])[]): Shape {
  const [first, ...rest] = args;
  return Array.isArray(first) ? { axis, sizes: first, children: rest as Shape[] } : { axis, children: args as Shape[] };
}

export function layout(shape: Shape, focus = 1): PanelLayout {
  let id = 0;
  const node = (s: Shape): PanelNode => {
    if (typeof s === "string") return { type: "leaf", id: ++id, tabs: [s], active: s };
    const children = s.children.map(node);
    return { type: "split", axis: s.axis, children, sizes: s.sizes ?? children.map(() => 1 / children.length) };
  };
  return { version: 1, root: node(shape), focus };
}
