import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/shared/api/client";
import type { CanvasOperationsRequest, CanvasOperationsResult } from "@/shared/api/user-data";
import { applyCanvasOperationsReplayingConcurrentWrites } from "./mutations";

const request = { mutationId: "m1", baseRevision: 4, operations: [] } as CanvasOperationsRequest;
const send = vi.fn<(projectId: string, request: CanvasOperationsRequest) => Promise<CanvasOperationsResult>>();

describe("sync mutations 版本前置条件", () => {
    beforeEach(() => {
        send.mockReset();
    });

    it("携带 baseRevision 提交且不盲目重放版本冲突", async () => {
        const conflict = new ApiError("conflict", 409, "canvas_revision_conflict");
        send.mockRejectedValueOnce(conflict);
        const assertSession = vi.fn();

        await expect(applyCanvasOperationsReplayingConcurrentWrites("p1", request, assertSession, send)).rejects.toBe(conflict);
        expect(send).toHaveBeenCalledTimes(1);
        expect(send).toHaveBeenCalledWith("p1", request);
        expect(assertSession).toHaveBeenCalled();
    });

    it("成功时直接返回服务端结果，非冲突错误透传", async () => {
        send.mockResolvedValueOnce({ revision: 5, project: { id: "p1" } } as unknown as CanvasOperationsResult);
        const result = await applyCanvasOperationsReplayingConcurrentWrites("p1", request, () => undefined, send);
        expect(result).toMatchObject({ revision: 5 });

        const forbidden = new ApiError("无权访问", 403, "forbidden");
        send.mockRejectedValueOnce(forbidden);
        await expect(applyCanvasOperationsReplayingConcurrentWrites("p1", request, () => undefined, send)).rejects.toBe(forbidden);
        expect(send).toHaveBeenCalledTimes(2);
    });
});
