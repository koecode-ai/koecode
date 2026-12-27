/*
 * The Tasks tab's rail badge (the Mac's `badgeCounts[.tasks]` and `tasksBadgeColor`): the pending tasks the tab shows,
 * red with any of high priority, orange when the highest is medium, green otherwise.
 */
import type { Task, TaskPriority, TaskStatus } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { AreaFilter, tasksBadgeOf, tasksBadgeTint } from "../src";

function task(id: string, o: { status?: TaskStatus; priority?: TaskPriority; area?: string } = {}): Task {
  const { status = "pending", priority = "none", ...rest } = o;
  return { id, title: id, status, priority, createdAt: 0, ...rest };
}

describe("the tasks badge", () => {
  it("is red with a pending task of high priority, orange when the highest is medium, green otherwise", () => {
    expect(tasksBadgeTint([task("a"), task("b", { priority: "medium" }), task("c", { priority: "high" })])).toBe("red");
    expect(tasksBadgeTint([task("a", { priority: "none" }), task("b", { priority: "medium" })])).toBe("orange");
    expect(tasksBadgeTint([task("a", { priority: "none" }), task("b")])).toBe("green");
    expect(tasksBadgeTint([])).toBe("green");
  });

  it("counts only the pending tasks the area filter shows, and their priorities alone colour it", () => {
    const tasks = [
      task("a", { area: "web" }),
      task("b", { priority: "high", area: "app" }),
      task("c", { priority: "high", status: "in_progress", area: "web" }),
      task("d", { priority: "medium", area: "Web" }),
    ];
    expect(tasksBadgeOf(tasks, AreaFilter.all)).toEqual({ count: 3, tint: "red" });
    expect(tasksBadgeOf(tasks, AreaFilter.area("WEB"))).toEqual({ count: 2, tint: "orange" });
    expect(tasksBadgeOf(tasks, AreaFilter.general)).toEqual({ count: 0, tint: "green" });
  });
});
