/*
 * Files and Git side by side over the same file: each panel's text is saved over the version it came from, whatever the
 * other one has read since.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionsFeature } from "@koe/sessions";
import { sessionRef } from "@koe/state";
import { settle } from "@koe/testing";
import { RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { SHARED, mount, one, sizedPanels, twoEngines } from "../../shell/test/support";
import { iframeFrame, projectFeature, setTerminalEnvironment } from "../src/index";
import { DEMO_GIT_FILES, FakeFiles, FakeGit, fakeVersion, installFiles, installGit } from "../src/testing/index";
import { DIFF_PAGE, type DiffPage, EDITOR_PAGE, type EditorPage } from "./monacoStandIns";

const MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const ROOT = "/Users/dev/app main";
const FILE = "app/src/Main.kt";
const V1 = DEMO_GIT_FILES[FILE]!.working!;
const V2 = "from the agent\n";

const restore: (() => void)[] = [];
afterEach(() => {
  cleanup();
  for (const each of restore.splice(0)) each();
});

/** Both panels on screen with {@link FILE} open in each. */
async function setUp() {
  restore.push(sizedPanels(1600, 900).restore);
  const engines = await twoEngines({ capabilities: ["files_watch"] });
  const m = await mount({ features: [sessionsFeature, projectFeature], engines });
  setTerminalEnvironment(m.app.client, { keyboard: "pc" });
  const { host, link } = m.engines.own;
  const git = installGit(host, link, new FakeGit().seed(ROOT, "main", DEMO_GIT_FILES));
  installFiles(host, new FakeFiles({ working: git }), link);
  const run = async () => {
    for (let i = 0; i < 4; i++) {
      await act(async () => {
        await settle();
        await new Promise((resolve) => setTimeout(resolve, 0));
        await settle();
      });
    }
  };
  const click = async (selector: string, within: Element = m.container) => {
    fireEvent.click(one(within as HTMLElement, selector));
    await run();
  };
  const load = async <P,>(selector: string, page: string): Promise<P> => {
    const iframe = one(m.container, selector) as HTMLIFrameElement;
    iframeFrame(iframe).run(page);
    act(() => void fireEvent.load(iframe));
    await run();
    return iframe.contentWindow as unknown as P;
  };
  const change = (gesture: Parameters<typeof m.app.navigation.changePanels>[2]) => act(() => m.app.navigation.changePanels(MAIN, new Set(), gesture));
  act(() => m.app.navigation.select(MAIN));
  await run();
  change({ kind: "show", tab: "files" });
  await run();
  change({ kind: "split", tab: "git", edge: "right" });
  await run();
  for (const path of ["app", "app/src", FILE]) await click(`.koe-files-node[data-path="${ROOT}/${path}"] > .koe-files-row`);
  await click(`.koe-git-row[data-path="${FILE}"]`);
  const files = await load<EditorPage>(".koe-files-editor iframe", EDITOR_PAGE);
  const diff = await load<DiffPage>(".koe-git-diff iframe", DIFF_PAGE);
  expect([files.value, diff.shownText()]).toEqual([V1, V1]);
  return {
    files,
    diff,
    run,
    onEngine: () => git.filesOf(ROOT).get(FILE)?.working,
    agentWrites: async () => {
      git.edit(ROOT, FILE, V2);
      await run();
    },
    save: async (page: { userSaves(): void }) => {
      act(() => page.userSaves());
      await run();
    },
    versions: (method: typeof RpcMethods.GitSave | typeof RpcMethods.FilesWrite) => host.callsOf(method.name).map((call) => call.paramsOf(method as typeof RpcMethods.GitSave).ifVersion),
    question: () => document.body.querySelector('[role="alertdialog"]'),
  };
}

describe("FilesAndGitTest", () => {
  it("what was typed in Git is not saved over what the agent wrote and Files read", async () => {
    const r = await setUp();
    act(() => r.diff.userTypes("mine\n"));
    await r.agentWrites();
    expect([r.files.value, r.diff.shownText()]).toEqual([V2, `${V1}mine\n`]);
    await r.save(r.diff);
    expect(r.versions(RpcMethods.GitSave)).toEqual([fakeVersion(V1)]);
    expect(r.question()).not.toBeNull();
    expect(r.onEngine()).toBe(V2);
  });

  it("what was typed in Files is not saved over what the agent wrote and Git read, and Git with nothing typed writes nothing", async () => {
    const r = await setUp();
    act(() => r.files.userTypes("mine\n"));
    await r.run();
    await r.agentWrites();
    expect([r.files.value, r.diff.shownText()]).toEqual([`${V1}mine\n`, V2]);
    await r.save(r.diff);
    expect(r.versions(RpcMethods.GitSave)).toEqual([]);
    await r.save(r.files);
    expect(r.versions(RpcMethods.FilesWrite)).toEqual([fakeVersion(V1)]);
    expect(r.question()).not.toBeNull();
    expect(r.onEngine()).toBe(V2);
  });

  it("a save in one panel is another program's change for what is typed in the other", async () => {
    const r = await setUp();
    act(() => r.diff.userTypes("git\n"));
    act(() => r.files.userTypes("files\n"));
    await r.run();
    await r.save(r.files);
    expect([r.onEngine(), r.question()]).toEqual([`${V1}files\n`, null]);
    await r.save(r.diff);
    expect(r.question()).not.toBeNull();
    expect(r.onEngine()).toBe(`${V1}files\n`);
  });
});
