// @vitest-environment node
/*
 * The agents' icons against the monorepo's common source (assets/agents/icons): every icon of the source has its light
 * and dark picture in this app, the app has none the source lacks, and an id without one of its own (a `user-…` agent,
 * one the source does not know, an agent the attributions keep generic) takes the generic one.
 */
import { readFileSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { AGENT_ICONS, GENERIC_AGENT_ID, agentLogo, indexAgentIcons } from "../src/agentLogos";
import { agentIcon } from "../src/index";

const SOURCE = fileURLToPath(new URL("../../../../assets/agents/icons/", import.meta.url));

/** The ids the source draws: one per SVG, the generic one included. */
const sourceIDs = readdirSync(SOURCE)
  .filter((file) => file.endsWith(".svg"))
  .map((file) => file.slice(0, -".svg".length))
  .sort();

/** The ids the attributions keep on the generic icon (`decision: generic`). */
const genericIDs = Object.entries(JSON.parse(readFileSync(`${SOURCE}attributions.json`, "utf8")) as Record<string, { decision: string }>)
  .filter(([, entry]) => entry.decision === "generic")
  .map(([id]) => id);

describe("AgentIconsTest", () => {
  it("has the light and the dark picture of every icon of the source, and none more", () => {
    expect(sourceIDs).toContain(GENERIC_AGENT_ID);
    expect([...AGENT_ICONS.keys()].sort()).toEqual(sourceIDs);
    for (const id of sourceIDs) {
      const icon = AGENT_ICONS.get(id);
      // Vite gives each picture's URL (small ones inlined as `data:` URLs): two, one per appearance.
      expect(icon?.image, id).toBeTruthy();
      expect(icon?.dark, id).toBeTruthy();
      expect(icon?.dark, id).not.toBe(icon?.image);
      expect(agentIcon(id), id).toEqual(icon);
    }
  });

  it("gives the generic icon to a user's agent, an unknown id and an agent kept generic", () => {
    const generic = AGENT_ICONS.get(GENERIC_AGENT_ID);
    expect(generic).toBeDefined();
    for (const id of ["user-mi-agente", "user-gemini", "unknown-agent", "fake-acp", "", ...genericIDs]) expect(agentIcon(id), id).toEqual(generic);
    expect(agentLogo("opencode")).not.toEqual(generic);
  });

  it("leaves out an id with only one of its pictures", () => {
    const icons = indexAgentIcons({ "../assets/agents/a.light.svg": "a-l", "../assets/agents/a.dark.svg": "a-d", "../assets/agents/b.light.svg": "b-l", "../assets/agents/c.png": "c" });
    expect([...icons]).toEqual([["a", { image: "a-l", dark: "a-d" }]]);
  });
});
