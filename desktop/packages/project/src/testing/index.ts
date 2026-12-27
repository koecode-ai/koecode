/*
 * The test doubles of @koe/project (`@koe/project/testing`): the fake engine's `terminal.*`, `process.*`, `git.*` and
 * `files.*`, and a headless emulator.
 * Nothing here ships in the app.
 */
export {
  DEFAULT_TERMINAL_COLS,
  DEFAULT_TERMINAL_ROWS,
  FakeTerminal,
  type FakeTerminalSnapshot,
  OTHER_DEVICE_CLIENT_ID,
  OtherDevice,
  TERMINAL_BUFFER_BYTES,
  type TerminalViewer,
} from "./FakeTerminal";
export { type AgentOpenOnListener, FakeTerminals, type TerminalFinder, installTerminals, terminalDomain } from "./FakeTerminals";
export { HeadlessEmulator, ManualTimers } from "./HeadlessEmulator";
export {
  FakeProcesses,
  type FakeProcessesOptions,
  PROCESS_SLOT,
  catalogText,
  fakeProcess,
  installProcesses,
  plainLines,
  startLines,
} from "./FakeProcesses";
export {
  FILES_IMAGE_EXTENSIONS,
  FILES_IMAGE_LIMIT,
  FILES_RANGE_LIMIT,
  FILES_SKIPPED_FOLDERS,
  FILES_TEXT_LIMIT,
  FakeFiles,
  type FakeScope,
  type FakeScopes,
  type FakeWorkingTree,
  compareNatural,
  fakeVersion,
  fileBytes,
  installFiles,
  scopeFolder,
} from "./FakeFiles";
export { DEMO_GIT_FILES, FakeGit, type FakeGitFile, installGit, unifiedDiff } from "./FakeGit";
export { FAKE_PNG, type FakePage, type FakePageCall, FakePageWebViews } from "./FakePageWebViews";
export { FakeSessionWebViews, installSessionWebViews } from "./FakeSessionWebViews";
