import { describe, expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    reorderMergeItems,
    resolveFfmpegOperationTimeoutMs,
    resolveVideoMergeOutputDimensions,
    sortVideoNodesForMerge,
    validateMergeItems,
} from "./video-merge";
import { createVideoMergeUseCase } from "../application/video-merge";

const makeVideoNode = (id: string, x: number, y: number, extra: Partial<CanvasNodeData["metadata"]> = {}): CanvasNodeData => ({
    id,
    type: CanvasNodeType.Video,
    title: `镜头-${id}`,
    position: { x, y },
    width: 320,
    height: 180,
    metadata: {
        storageKey: `resource:${id}`,
        durationMs: 4000,
        naturalWidth: 1920,
        naturalHeight: 1080,
        status: "success",
        ...extra,
    },
});

describe("video-merge domain & application use case", () => {
    test("sortVideoNodesForMerge 按画布行优先空间顺序排列并过滤加载中节点", () => {
        const nodes = [
            makeVideoNode("row2-a", 100, 400),
            makeVideoNode("row1-b", 500, 120),
            makeVideoNode("row1-a", 100, 100),
            makeVideoNode("loading", 50, 50, { status: "loading" }),
        ];
        const sorted = sortVideoNodesForMerge(nodes);
        expect(sorted.map((item) => item.id)).toEqual(["row1-a", "row1-b", "row2-a"]);

        const reordered = reorderMergeItems(sorted, 2, 0);
        expect(reordered.map((item) => item.id)).toEqual(["row2-a", "row1-a", "row1-b"]);
    });

    test("validateMergeItems、输出偶数尺寸限制与动态超时计算", () => {
        const items = sortVideoNodesForMerge([makeVideoNode("a", 0, 0), makeVideoNode("b", 400, 0)]);
        expect(validateMergeItems(items)).toBeNull();
        expect(validateMergeItems([items[0]!])).toContain("至少需要");

        const dims = resolveVideoMergeOutputDimensions(items);
        expect(dims.width % 2).toBe(0);
        expect(dims.height % 2).toBe(0);
        expect(dims.width).toBeLessThanOrEqual(1280);

        expect(resolveFfmpegOperationTimeoutMs(2000)).toBe(45_000);
        expect(resolveFfmpegOperationTimeoutMs(200_000)).toBe(300_000);
    });

    test("createVideoMergeUseCase 依次下载原件、调用合并适配器并返回 MP4 File", async () => {
        const items = sortVideoNodesForMerge([makeVideoNode("v1", 0, 0), makeVideoNode("v2", 400, 0)]);
        const mergeBlobs = vi.fn(async () => new Blob(["merged-mp4"], { type: "video/mp4" }));
        const useCase = createVideoMergeUseCase({
            resolveVideoUrl: async (item) => `https://cdn.example/${item.id}.mp4`,
            downloadVideoBlob: async (url) => new Blob([url], { type: "video/mp4" }),
            mergeBlobs,
        });

        const progresses: number[] = [];
        const controller = new AbortController();
        const result = await useCase.merge(items, controller.signal, (p) => progresses.push(p.percent));
        expect(result.file.type).toBe("video/mp4");
        expect(result.totalDurationMs).toBe(8000);
        expect(mergeBlobs).toHaveBeenCalledTimes(1);
        expect(progresses.length).toBeGreaterThanOrEqual(3);
    });
});
