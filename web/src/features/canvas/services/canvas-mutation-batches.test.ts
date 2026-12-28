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
        expect(result.project?.revision).toBe(7);
    });

    it("全批次走常规快路径（省略 project）时聚合最新标量元信息", async () => {
        const operations: CanvasOperation[] = Array.from({ length: 501 }, () => ({
            type: "set_field", field: "title", value: "新标题", beforeValue: "旧标题",
        }));
        const state = { request: { mutationId: "m1", baseRevision: 5, operations } as CanvasOperationsRequest };
        const send = vi.fn(async (request: CanvasOperationsRequest): Promise<CanvasOperationsResult> => {
            if (request.operations.length === 500) {
                return { revision: 6, createdAt: "2026-12-01T00:00:00Z", updatedAt: "2026-12-28T01:00:00Z" };
            }
            return { revision: 7, updatedAt: "2026-12-28T01:00:05Z" };
        });

        const result = await submitCanvasMutationBatches(state, {
            persist: vi.fn(async () => undefined),
            assertSession: () => undefined,
            send,
            newId: () => "m2",
        });

        expect(result).toMatchObject({
            revision: 7,
            createdAt: "2026-12-01T00:00:00Z",
            updatedAt: "2026-12-28T01:00:05Z",
        });
        expect(result.project).toBeUndefined();
        expect(result.merged).toBeUndefined();
        expect(result.repaired).toBeUndefined();
    });

    it("跨批聚合 merged 与 repaired 标志；尾批省略 project 时绝不透传旧批过期 project", async () => {
        const operations: CanvasOperation[] = Array.from({ length: 1001 }, () => ({
            type: "set_field", field: "title", value: "新标题", beforeValue: "旧标题",
        }));
        const state = { request: { mutationId: "m1", baseRevision: 10, operations } as CanvasOperationsRequest };
        let callIndex = 0;
        const send = vi.fn(async (): Promise<CanvasOperationsResult> => {
            callIndex += 1;
            if (callIndex === 1) {
                return { revision: 11, merged: true, project: { id: "p1", revision: 11, updatedAt: "2026-12-28T01:00:01Z" } as never };
            }
            if (callIndex === 2) {
                return { revision: 12, repaired: true, project: { id: "p1", revision: 12, updatedAt: "2026-12-28T01:00:02Z" } as never };
            }
            return { revision: 13, updatedAt: "2026-12-28T01:00:03Z" };
        });

        let seq = 1;
        const result = await submitCanvasMutationBatches(state, {
            persist: vi.fn(async () => undefined),
            assertSession: () => undefined,
            send,
            newId: () => `m${++seq}`,
        });

        expect(result.revision).toBe(13);
        expect(result.merged).toBe(true);
        expect(result.repaired).toBe(true);
        expect(result.updatedAt).toBe("2026-12-28T01:00:03Z");
        expect(result.project).toBeUndefined();
    });
});
