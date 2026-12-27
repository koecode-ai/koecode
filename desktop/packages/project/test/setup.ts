// xterm.js probes a 2D canvas when it is imported (its colour parser); jsdom has none and says so on every test
// file. Without a context xterm.js falls back to parsing colours by hand, which is what it does in jsdom anyway.
// A test file in Node's environment (monacoResources.test.ts) has no canvas at all.
if (typeof HTMLCanvasElement !== "undefined") {
  HTMLCanvasElement.prototype.getContext = (() => null) as typeof HTMLCanvasElement.prototype.getContext;
}
