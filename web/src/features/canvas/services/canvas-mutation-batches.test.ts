import { describe, expect, it, vi } from "vitest";

import type { CanvasOperation, CanvasOperationsRequest, CanvasOperationsResult } from "@/shared/api/user-data";
import { submitCanvasMutationBatches } from "./canvas-mutation-batches";

describe("canvas mutation batches", () => {
    it("每批基于上一批返回的 revision 继续提交", async () => {
        const operations: CanvasOperation[] = Array.from({ length: 501 }, () => ({
            type: "set_field", field: "title", value: "新标题", beforeValue: "旧标题",
        }));
        const state = { request: { mutationId: "m1", baseRevision: 5, operations } as CanvasOperationsRequest };
        const requests: CanvasOperationsRequest[] = [];
        const send = vi.fn(async (request: CanvasOperationsRequest): Promise<CanvasOperationsResult> => {
            requests.push({ ...request, operations: [...request.operations] });
            const revision = request.operations.length === 500 ? 6 : 7;
            return { revision, project: { id: "p1", revision } as never };
        });

        const result = await submitCanvasMutationBatches(state, {
            persist: vi.fn(async () => undefined),
            assertSession: () => undefined,
            send,
            newId: () => "m2",
        });

        expect(requests).toHaveLength(2);
        expect(requests[0]).toMatchObject({ mutationId: "m1", baseRevision: 5 });
        expect(requests[0]?.operations).toHaveLength(500);
        expect(requests[1]).toMatchObject({ mutationId: "m2", baseRevision: 6 });
        expect(requests[1]?.operations).toHaveLength(1);
        expect(result.revision).toBe(7);
    });
});
