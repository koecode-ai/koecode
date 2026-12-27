/*
 * The desktop's own check (no Kotlin original) that the project's knowledge screen holds and follows its own list
 * whether voice is on or off: voice takes its terms from the engine and no longer loads nor holds the project's
 * `knowledge.list`, so the list the screen shows is the one it asks for, once, kept current by the engine's events.
 */
import { KnowledgeModel, KnowledgeScopeRef, knowledgeLists } from "@koe/organization";
import type { AppContext } from "@koe/shell";
import { sessionRef } from "@koe/state";
import { FakeHost, KoeWire, KoeWireFixtures, settle, storeRig } from "@koe/testing";
import { type KnowledgeEntry, RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { startVoiceMode, voiceMode } from "../../src/index";
import { FakeClock, FakeVoiceEngine } from "../../testFixtures/index";
import * as F from "../mode/fixtures";

function entry(id: string, title: string): KnowledgeEntry {
  return { id, kind: "note", slug: id, title, description: "", tags: ["voice"], createdAt: 0, updatedAt: 0, author: "user", reviewed: true };
}

async function rig() {
  const host = new FakeHost("e1");
  host.seq = 1;
  host.projects = [{ ...KoeWireFixtures.project(KoeWire.P1, { name: "KoeCode" }), rootDirectory: "/repo/koecode" }];
  host.sessions = [{ ...F.session(KoeWire.S1), projectId: KoeWire.P1, voiceVocabulary: { terms: ["KoeCode", "Koe", "FluidAudio"], boosted: ["KoeCode"] } }];
  host.knowledge = new Map([[KoeWire.P1, { entries: [entry("k1", "Notas de FluidAudio")], seq: 1 }]]);
  return storeRig(host);
}

describe("the project's knowledge screen beside voice", () => {
  for (const voiceOn of [true, false]) {
    it(`loads its list once and follows it with voice ${voiceOn ? "on" : "off"}, and voice holds none of it`, async () => {
      const r = await rig();
      let stopVoice = (): void => {};
      if (voiceOn) {
        const app = { client: r.client, dispatcher: r.dispatcher, language: "es", store: () => new F.MemoryStore() } as unknown as AppContext;
        stopVoice = startVoiceMode(app, new FakeVoiceEngine(new FakeClock(0)));
        const ref = sessionRef("e1", KoeWire.S1);
        voiceMode.value!.show(ref);
        voiceMode.value!.activate(ref);
        r.session.stream({ message: { type: "voice.handoff", handoff: "response" } });
        await settle();
        expect(voiceMode.value!.ui.value.session).toEqual(ref);
      }
      const scope = KnowledgeScopeRef.project(KoeWire.P1);
      // Voice asked for nothing, and the state holds no knowledge before the screen opens.
      expect(r.host.callsOf(RpcMethods.KnowledgeList)).toEqual([]);
      expect(r.client.state.value.engine("e1")?.state.heldList(knowledgeLists, scope)).toBeUndefined();

      const screen = new KnowledgeModel(r.client, r.dispatcher, "e1", KoeWire.P1, 0);
      try {
        await settle();
        expect(r.host.callsOf(RpcMethods.KnowledgeList).map((call) => call.paramsOf(RpcMethods.KnowledgeList))).toEqual([knowledgeLists.params(scope)]);
        const titles = () => {
          const list = screen.page.value.list;
          return list.kind === "loaded" ? list.items.map((item) => item.entry.title) : list.kind;
        };
        expect(titles()).toEqual(["Notas de FluidAudio"]);

        // Another client's entry arrives by its event, with no new list asked.
        r.session.emit(KoeWire.event({ type: "knowledge.upsert", scope: "project", projectId: KoeWire.P1, entry: entry("k2", "Arrancar el motor") }, 10));
        await settle();
        expect(titles()).toEqual(["Arrancar el motor", "Notas de FluidAudio"]);
        expect(r.host.callsOf(RpcMethods.KnowledgeList)).toHaveLength(1);
        expect(r.host.callsOf("files.list")).toEqual([]);
      } finally {
        screen.dispose();
        stopVoice();
      }
    });
  }
});
