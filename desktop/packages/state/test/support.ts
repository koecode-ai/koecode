import type { HeldListKind } from "@koe/state";
import { RpcMethods, type Task, type TaskScope, type TaskListParams, type TaskListResult } from "@koecode/koewire";

/** A scope's tasks, as a test's own kind of held list (the real one is `@koe/organization`'s). */
export interface TaskScopeRef {
  readonly scope: TaskScope;
  readonly scopeId: string;
}

export interface TestTaskList {
  readonly tasks: readonly Task[];
}

/** What a feature registers in `Feature.heldLists`: the loading call, the key, and what its events do. */
export const TEST_TASKS: HeldListKind<TaskScopeRef, TaskListParams, TaskListResult, TestTaskList> = {
  id: "test.tasks",
  method: RpcMethods.TaskList,
  keyOf: (key) => `${key.scope}/${key.scopeId}`,
  params: (key) => ({ scope: key.scope, scopeId: key.scopeId }),
  fromResult: (result) => ({ tasks: result.tasks }),
  reduce(list, frame, key) {
    const message = frame.message;
    if (message.type !== "task.upsert" && message.type !== "task.removed" && message.type !== "task.reordered") return null;
    if (message.scope !== key.scope || message.scopeId !== key.scopeId) return null;
    switch (message.type) {
      case "task.upsert": {
        const held = list.tasks.some((task) => task.id === message.task.id);
        const tasks = held ? list.tasks.map((task) => (task.id === message.task.id ? message.task : task)) : [...list.tasks, message.task];
        return { tasks };
      }
      case "task.removed":
        return { tasks: list.tasks.filter((task) => !message.taskIds.includes(task.id)) };
      case "task.reordered": {
        const place = (task: Task): number => {
          const at = message.taskIds.indexOf(task.id);
          return at < 0 ? message.taskIds.length : at;
        };
        return { tasks: [...list.tasks].sort((a, b) => place(a) - place(b)) };
      }
    }
  },
};
