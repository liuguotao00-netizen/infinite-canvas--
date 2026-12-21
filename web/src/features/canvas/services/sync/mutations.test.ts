import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const applyRemoteCanvasOperations = vi.fn();
vi.mock("@/shared/api/user-data", () => ({
    applyRemoteCanvasOperations: (...args: unknown[]) => applyRemoteCanvasOperations(...args),
}));

import { ApiError } from "@/shared/api/client";
import { applyCanvasOperationsReplayingConcurrentWrites } from "./mutations";

const request = { mutationId: "m1", operations: [] } as never;

describe("sync mutations 冲突重放（p-retry）", () => {
    beforeEach(() => {
        vi.useFakeTimers();
        applyRemoteCanvasOperations.mockReset();
    });
    afterEach(() => {
        vi.useRealTimers();
    });

    it("canvas_revision_conflict 按退避重放直到成功", async () => {
        applyRemoteCanvasOperations
            .mockRejectedValueOnce(new ApiError("conflict", 409, "canvas_revision_conflict"))
            .mockRejectedValueOnce(new ApiError("conflict", 409, "canvas_revision_conflict"))
            .mockResolvedValue({ revision: 3, project: { id: "p1" } });
        const assertSession = vi.fn();

        const pending = applyCanvasOperationsReplayingConcurrentWrites("p1", request, assertSession);
        await vi.advanceTimersByTimeAsync(250);
        await vi.advanceTimersByTimeAsync(500);
        const result = await pending;

        expect(result).toMatchObject({ revision: 3 });
        expect(applyRemoteCanvasOperations).toHaveBeenCalledTimes(3);
        expect(assertSession).toHaveBeenCalled();
    });

    it("非冲突错误不重试且透传原错误", async () => {
        const forbidden = new ApiError("无权访问", 403, "forbidden");
        applyRemoteCanvasOperations.mockRejectedValueOnce(forbidden);
        await expect(applyCanvasOperationsReplayingConcurrentWrites("p1", request, () => undefined)).rejects.toBe(forbidden);
        expect(applyRemoteCanvasOperations).toHaveBeenCalledTimes(1);
    });
});
