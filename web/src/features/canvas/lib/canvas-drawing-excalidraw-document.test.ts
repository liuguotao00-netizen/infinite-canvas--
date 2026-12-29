import { describe, expect, test } from "vitest";

import {
    createExcalidrawDrawingFromImage,
    summarizeExcalidrawSnapshot,
} from "./canvas-drawing-excalidraw-document";

describe("canvas-drawing-excalidraw-document（纯域 Excalidraw 场景工具）", () => {
    test("summarizeExcalidrawSnapshot 正确统计有效图元并过滤 isDeleted 元素", () => {
        expect(summarizeExcalidrawSnapshot(null)).toEqual({ shapeCount: 0, pageCount: 1 });
        expect(summarizeExcalidrawSnapshot({})).toEqual({ shapeCount: 0, pageCount: 1 });
        expect(
            summarizeExcalidrawSnapshot({
                elements: [
                    { id: "a", type: "freedraw", isDeleted: false },
                    { id: "b", type: "rectangle", isDeleted: true },
                    { id: "c", type: "image" },
                ],
            }),
        ).toEqual({ shapeCount: 2, pageCount: 1 });
    });

    test("createExcalidrawDrawingFromImage 将底图等比缩放到 1200px 以内并内嵌到 files", () => {
        const { snapshot, pageId } = createExcalidrawDrawingFromImage({
            dataUrl: "data:image/png;base64,iVBORw0KGgo=",
            width: 2400,
            height: 1200,
            mimeType: "image/png",
            name: "原图.png",
        });

        expect(pageId).toBe("excalidraw-page");
        expect(snapshot.appState.viewBackgroundColor).toBe("#ffffff");
        expect(snapshot.elements).toHaveLength(1);

        const imageEl = snapshot.elements[0]!;
        expect(imageEl.type).toBe("image");
        expect(imageEl.width).toBe(1200);
        expect(imageEl.height).toBe(600);
        expect(imageEl.x).toBe(-600);
        expect(imageEl.y).toBe(-300);
        expect(imageEl.status).toBe("saved");
        expect(imageEl.isDeleted).toBe(false);

        const embeddedFile = snapshot.files[imageEl.fileId];
        expect(embeddedFile).toBeDefined();
        expect(embeddedFile?.dataURL).toBe("data:image/png;base64,iVBORw0KGgo=");
        expect(embeddedFile?.mimeType).toBe("image/png");
        expect(summarizeExcalidrawSnapshot(snapshot)).toEqual({ shapeCount: 1, pageCount: 1 });
    });

    test("小于 1200px 的图片保持原尺寸不放大", () => {
        const { snapshot } = createExcalidrawDrawingFromImage({
            dataUrl: "data:image/jpeg;base64,/9j/4AAQ",
            width: 640,
            height: 480,
            mimeType: "image/jpeg",
            name: "small.jpg",
        });
        expect(snapshot.elements[0]?.width).toBe(640);
        expect(snapshot.elements[0]?.height).toBe(480);
    });
});
