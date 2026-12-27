/*
 * Stand-ins of Monaco's pages for a real iframe of the test's window, with the Mac's functions (jsdom cannot run Monaco
 * itself).
 */

/** The stand-in of `monaco-editor.html`: its functions, recording their calls, and an editor whose text is `value`. */
export const EDITOR_PAGE = `
var calls = [];
var value = "";
let editor = null;
function initEditor(config) {
  calls.push(["initEditor", config.language, config.readOnly]);
  editor = { getValue: function () { return value; } };
  setTimeout(function () { window.webkit.messageHandlers.monacoReady.postMessage({}); }, 0);
}
var revision = 0;
function setContent(content, viewState, r) { revision = r; calls.push(["setContent", content, viewState]); value = content; }
var typing = null;
function userTypesOnReload(text) { typing = text; }
function getViewState() {
  var state = JSON.stringify({ at: value.length });
  if (typing !== null) { var text = typing; typing = null; userTypes(text); }
  return state;
}
function setLanguage(language) { calls.push(["setLanguage", language]); }
function setTheme(theme) {}
function revealLine() {}
function revealRange() {}
function getEditorState() { return "{}"; }
function userTypes(text) { value = value + text; window.webkit.messageHandlers.monacoModified.postMessage({ text: value, revision: revision }); }
function userSaves() { window.webkit.messageHandlers.monacoSave.postMessage({ text: value, revision: revision }); }
`;

export interface EditorPage {
  calls: unknown[][];
  value: string;
  userTypes(text: string): void;
  userSaves(): void;
  /** Types `text` when the app asks for the view state, right before it puts another text in. */
  userTypesOnReload(text: string): void;
}

/** The stand-in of `monaco-diff.html`: its functions, recording their calls, and the two models. */
export const DIFF_PAGE = `
var calls = [];
let originalModel = null;
let modifiedModel = null;
var changes = 2;
var at = -1;
function initEditor(config) {
  calls.push(["initEditor", config.readOnly]);
  var original = "", modified = "";
  originalModel = { getValue: function () { return original; }, setValue: function (v) { original = v; } };
  modifiedModel = { getValue: function () {
    var read = modified;
    if (typing !== null && --typing.reads === 0) { modified += typing.text; typing = null; }
    return read;
  }, setValue: function (v) { modified = v; } };
  setTimeout(function () { window.webkit.messageHandlers.monacoReady.postMessage({}); }, 0);
}
var revision = 0;
var typing = null;
function userTypesAfterReads(reads, text) { typing = { reads: reads, text: text }; }
function setDiffContent(original, modified, r) { revision = r; calls.push(["setDiffContent", original, modified]); originalModel.setValue(original); modifiedModel.setValue(modified); }
function setLanguage(language) { calls.push(["setLanguage", language]); }
function setTheme(theme) {}
function setSideBySide(enabled) { calls.push(["setSideBySide", enabled]); }
function navigateNextDiff() { at = (at + 1) % changes; return JSON.stringify({ index: at, total: changes }); }
function navigatePrevDiff() { at = at <= 0 ? changes - 1 : at - 1; return JSON.stringify({ index: at, total: changes }); }
function resetDiffNavigation() { at = -1; calls.push(["resetDiffNavigation"]); }
function userTypes(text) {
  modifiedModel.setValue(modifiedModel.getValue() + text);
  window.webkit.messageHandlers.monacoModified.postMessage({ text: modifiedModel.getValue(), revision: revision });
}
function userUndoes(text) {
  modifiedModel.setValue(modifiedModel.getValue().slice(0, -text.length));
  window.webkit.messageHandlers.monacoModified.postMessage({ text: modifiedModel.getValue(), revision: revision });
}
function shownText() { return modifiedModel.getValue(); }
function userSaves() { window.webkit.messageHandlers.monacoSave.postMessage({ text: modifiedModel.getValue(), revision: revision }); }
`;

export interface DiffPage {
  calls: unknown[][];
  userTypes(text: string): void;
  /** Takes the last `text` typed back. */
  userUndoes(text: string): void;
  userSaves(): void;
  /** Types `text` right after the app has read the modified side `reads` times. */
  userTypesAfterReads(reads: number, text: string): void;
  /** The modified side, as the user sees it. */
  shownText(): string;
}
