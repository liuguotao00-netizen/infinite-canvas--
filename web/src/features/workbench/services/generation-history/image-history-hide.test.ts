import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/shared/lib/scoped-idb-store", () => ({
    createScopedIdbStore: () => ({
        getItem: async () => null,
        setItem: async (_key: string, value: unknown) => value,
        keys: async () => [],
        iterate: async () => undefined,
        removeItem: async () => undefined,
        clear: async () => undefined,
    }),
}));

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { resetGenerationHistoryTombstoneMemory, writeGenerationHistoryTombstones } from "@/shared/lib/generation-history-tombstones";
import { mergeBackendImageTasks } from "./image-history";

describe("image history hide merge", () => {
    beforeEach(() => {
        resetGenerationHistoryTombstoneMemory();
    });

    it("已隐藏的未完成任务不会被后端回填复活", async () => {
        await writeGenerationHistoryTombstones(["task-hidden"]);
        const merged = mergeBackendImageTasks(
            [],
            [{ id: "task-hidden", status: "running", prompt: "hidden" }, { id: "task-live", status: "running", prompt: "live" }],
            defaultConfig,
        );
        expect(merged.map((log) => log.task?.id)).toEqual(["task-live"]);
    });
});
