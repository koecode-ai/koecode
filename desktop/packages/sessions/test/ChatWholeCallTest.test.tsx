/*
 * A call whose input the engine clipped in the chat: opened, or on the permission card, it is asked for whole once,
 * and a failure is said with its retry. Over the app's window and its fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { refKey, sessionRef } from "@koe/state";
import { FakeRpcError, KoeWire, KoeWireFixtures, page, requestIdOf, resultFields } from "@koe/testing";
import { type ChatItem, KoeValue, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { P_WEB, S_WEB, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { sessionsFeature } from "../src/index";

afterEach(cleanup);

const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const START = Date.UTC(2026, 11, 15, 9, 33);
const WHOLE = "cat <<EOF\nuno\ndos\nEOF";

function bash(running: boolean, clipped: boolean): ChatItem {
  return {
    ...KoeWire.item("x1", 2, START + 2_000, "tool", { sessionId: S_WEB }),
    tool: {
      toolUseId: "x1",
      name: "Bash",
      kind: "execute",
      state: running ? "running" : "succeeded",
      input: new Map([["command", KoeValue.str(clipped ? "cat <<EOF\nuno…" : WHOLE)]]),
      ...(clipped ? { inputTruncated: true } : {}),
    },
  };
}

async function chatWith(running: boolean) {
  const m = await mount({ features: [sessionsFeature], engines: await twoEngines() });
  const host = m.engines.own.host;
  host.history = () => page([KoeWire.userItem("u1", START, "Hazlo", { sessionId: S_WEB }), bash(running, true)]);
  let refuse = false;
  host.handlers.set(RpcMethods.ChatItem.name, () => {
    if (refuse) throw new FakeRpcError("internal", "no");
    return resultFields(RpcMethods.ChatItem, { item: bash(running, false) });
  });
  act(() => m.app.navigation.select(WEB));
  await m.settle();
  return {
    m,
    chat: () => one(m.container, `.koe-chat[data-ref="${refKey(WEB)}"] .koe-chat-list`),
    asked: () => host.callsOf(RpcMethods.ChatItem).map((call) => call.paramsOf(RpcMethods.ChatItem)),
    refuse: (value: boolean) => void (refuse = value),
  };
}

it("a clipped command is asked for whole when it opens, and a failure can be retried", async () => {
  const { m, chat, asked, refuse } = await chatWith(false);
  const line = () => one(chat(), '[data-row="command"] .koe-thread-line');
  expect(asked()).toEqual([]);
  refuse(true);
  fireEvent.click(line());
  expect(all(chat(), '[role="status"]')).toHaveLength(1);
  await m.settle();
  expect(asked()).toEqual([{ sessionId: S_WEB, itemId: "x1" }]);
  refuse(false);
  fireEvent.click(one(chat(), '[data-action="retry-whole-call"]'));
  await m.settle();
  expect(textsOf(chat(), ".koe-thread-prompt, .koe-thread-detail pre").join("\n")).toContain(WHOLE);
  expect(all(chat(), '[role="status"], [data-note="whole-call-failed"]')).toEqual([]);
  fireEvent.click(line());
  fireEvent.click(line());
  await m.settle();
  expect(asked()).toHaveLength(2);
});

it("the permission card shows the whole command", async () => {
  const { m, chat, asked } = await chatWith(true);
  const pending = { ...KoeWireFixtures.permission("Bash", "x1", "cat", true), requestId: requestIdOf("x1") };
  act(() => m.engines.own.link.current.emit(KoeWire.upsert({ ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, rev: 9 }), activity: "waiting_permission", pendingPermission: pending })));
  await m.settle();
  expect(textsOf(chat(), ".koe-thread-permission-command")).toEqual([`$ ${WHOLE}`]);
  expect(asked()).toHaveLength(1);
});
