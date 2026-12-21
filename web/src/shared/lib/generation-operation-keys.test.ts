import { beforeEach, describe, expect, it, vi } from "vitest";

const memory = new Map<string, unknown>();

vi.mock("@/shared/lib/scoped-idb-store", () => ({
    createScopedIdbStore: () => ({
        getItem: async (key: string) => (memory.has(key) ? memory.get(key) : null),
        setItem: async (key: string, value: unknown) => {
            memory.set(key, value);
            return value;
        },
    }),
}));

import { resetGenerationOperationKeyMemory, resolveGenerationOperationKeys } from "./generation-operation-keys";
import { setActiveUserScope } from "./user-scope";

describe("generation-operation-keys", () => {
    beforeEach(() => {
        memory.clear();
        resetGenerationOperationKeyMemory();
        setActiveUserScope("user-keys");
    });

    it("同一 clientTaskId 重放复用同一幂等键", async () => {
        const first = await resolveGenerationOperationKeys({ clientTaskId: "client-1" });
        resetGenerationOperationKeyMemory();
        const replay = await resolveGenerationOperationKeys({ clientTaskId: "client-1" });
        expect(replay.idempotencyKey).toBe(first.idempotencyKey);
        expect(replay.clientTaskId).toBe("client-1");
    });

    it("不同输出使用不同 clientTaskId 时不会共用幂等键", async () => {
        const first = await resolveGenerationOperationKeys({ clientTaskId: "client-output-0" });
        const second = await resolveGenerationOperationKeys({ clientTaskId: "client-output-1" });
        expect(first.clientTaskId).not.toBe(second.clientTaskId);
        expect(first.idempotencyKey).not.toBe(second.idempotencyKey);
        resetGenerationOperationKeyMemory();
        const replayFirst = await resolveGenerationOperationKeys({ clientTaskId: "client-output-0" });
        expect(replayFirst.idempotencyKey).toBe(first.idempotencyKey);
    });
});
