import assert from "node:assert/strict";
import { test } from "vitest";

import { canvasMetadataHasBlobUrl, createImageUploadPlaceholder, formatFileUploadStatusLabel, interruptFileUpload, uploadPreviewClarity } from "./canvas-file-upload";
import { CanvasNodeType } from "@/shared/types/canvas";

test("upload placeholder never stores a blob url", () => {
    const node = createImageUploadPlaceholder("image-1", { name: "a.png", size: 12, type: "image/png" }, { x: 100, y: 80 }, { width: 200, height: 100 });
    assert.equal(node.type, CanvasNodeType.Image);
    assert.equal(node.metadata?.fileUpload, "uploading");
    assert.equal(node.metadata?.content, undefined);
    assert.equal(canvasMetadataHasBlobUrl(node.metadata), false);
});

test("interrupted uploads become retryable errors", () => {
    const node = createImageUploadPlaceholder("image-1", { name: "a.png", size: 12, type: "image/png" }, { x: 0, y: 0 }, { width: 10, height: 10 });
    const interrupted = interruptFileUpload(node);
    assert.equal(interrupted.metadata?.fileUpload, "error");
    assert.match(interrupted.metadata?.errorDetails || "", /中断/);
});

test("upload status label for external header reads transient progress", () => {
    const node = createImageUploadPlaceholder("image-1", { name: "a.png", size: 12, type: "image/png" }, { x: 0, y: 0 }, { width: 1920, height: 1080 });
    assert.equal(formatFileUploadStatusLabel(node), "准备中");
    assert.equal(formatFileUploadStatusLabel(node, 42), "42%");
    assert.equal(formatFileUploadStatusLabel(node, 100), "处理中");
    assert.equal(formatFileUploadStatusLabel(interruptFileUpload(node), 42), "上传失败");
});

test("preview clarity stays below full opacity until the node is committed", () => {
    assert.equal(uploadPreviewClarity(0), 0);
    assert.ok(uploadPreviewClarity(100) < 1);
});
