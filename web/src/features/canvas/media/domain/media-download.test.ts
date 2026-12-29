import { describe, expect, test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    buildCanvasMediaDownloadBaseName,
    imageDownloadExtension,
    isCanvasMediaCompositePending,
    preferredImageDownloadFormat,
    sanitizeDownloadSegment,
} from "./media-download";

const makeNode = (overrides: Partial<CanvasNodeData> = {}): CanvasNodeData => ({
    id: "img-1",
    type: CanvasNodeType.Image,
    title: "角色设定",
    position: { x: 0, y: 0 },
    width: 300,
    height: 300,
    metadata: { storageKey: "resource:r1" },
    ...overrides,
});

describe("media-download domain rules", () => {
    test("isCanvasMediaCompositePending blocks downloading updating layer groups", () => {
        expect(isCanvasMediaCompositePending(makeNode({ metadata: { imageLayerGroup: { layers: [], compositeStatus: "updating" } } }))).toBe(true);
        expect(isCanvasMediaCompositePending(makeNode({ metadata: { imageLayerGroup: { layers: [], compositeStatus: "ready" } } }))).toBe(false);
        expect(isCanvasMediaCompositePending(makeNode())).toBe(false);
    });

    test("preferredImageDownloadFormat reads imageOutputFormat first, then imageParameters JSON", () => {
        expect(preferredImageDownloadFormat(makeNode({ metadata: { imageOutputFormat: "jpg" } }))).toBe("jpeg");
        expect(preferredImageDownloadFormat(makeNode({ metadata: { imageOutputFormat: "WEBP" } }))).toBe("webp");
        expect(
            preferredImageDownloadFormat(makeNode({ metadata: { imageParameters: JSON.stringify({ output_format: "jpeg" }) } })),
        ).toBe("jpeg");
        expect(preferredImageDownloadFormat(makeNode({ type: CanvasNodeType.Video, metadata: { imageOutputFormat: "jpeg" } }))).toBeUndefined();
        expect(imageDownloadExtension("jpeg")).toBe("jpg");
        expect(imageDownloadExtension("webp")).toBe("webp");
    });

    test("sanitizeDownloadSegment strips illegal chars and escapes Windows reserved device names", () => {
        expect(sanitizeDownloadSegment('镜头/A:B*?"<>|', "fallback")).toBe("镜头_A_B_");
        expect(sanitizeDownloadSegment("CON", "fallback")).toBe("_CON");
        expect(sanitizeDownloadSegment("lpt1", "fallback")).toBe("_lpt1");
        expect(sanitizeDownloadSegment("   ...  ", "fallback")).toBe("fallback");
    });

    test("buildCanvasMediaDownloadBaseName formats projectTitle_nodeTitle_YYYYMMDD safely", () => {
        const date = new Date(2026, 11, 29);
        expect(buildCanvasMediaDownloadBaseName(makeNode({ title: "镜头/1" }), "主画布:终稿", date)).toBe("主画布_终稿_镜头_1_20261229");
        expect(buildCanvasMediaDownloadBaseName(makeNode({ title: "" }), undefined, date)).toBe("canvas-image-img-1_20261229");
    });
});
