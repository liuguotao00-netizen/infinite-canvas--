import { beforeEach, describe, expect, it, vi } from "vitest";

const memory = new Map<string, unknown>();

vi.mock("@/shared/lib/scoped-idb-store", () => ({
    createScopedIdbStore: () => ({
        getItem: async (key: string) => (memory.has(key) ? memory.get(key) : null),
        setItem: async (key: string, value: unknown) => {
            memory.set(key, value);
            return value;
        },
        keys: async () => [...memory.keys()],
    }),
}));

import {
    filterTombstonedGenerationHistory,
    isGenerationHistoryTombstoned,
    resetGenerationHistoryTombstoneMemory,
    writeGenerationHistoryTombstones,
} from "./generation-history-tombstones";
import { HIDE_TASK_FROM_HISTORY_CONTENT } from "./generation-history-hide";

describe("generation-history-tombstones", () => {
    beforeEach(() => {
        memory.clear();
        resetGenerationHistoryTombstoneMemory();
    });

    it("隐藏确认文案明确不取消运行且可能继续计费", () => {
        expect(HIDE_TASK_FROM_HISTORY_CONTENT).toContain("从历史中移除");
        expect(HIDE_TASK_FROM_HISTORY_CONTENT).toContain("不会停止");
        expect(HIDE_TASK_FROM_HISTORY_CONTENT).toContain("继续计费");
    });

    it("写入墓碑后迟到回填不会复活", async () => {
        await writeGenerationHistoryTombstones(["log-1", "task-1"]);
        expect(isGenerationHistoryTombstoned(["task-1"])).toBe(true);
        const revived = filterTombstonedGenerationHistory(
            [
                { id: "log-1", taskId: "task-1" },
                { id: "log-2", taskId: "task-2" },
            ],
            (item) => [item.id, item.taskId],
        );
        expect(revived.map((item) => item.id)).toEqual(["log-2"]);
    });
});
