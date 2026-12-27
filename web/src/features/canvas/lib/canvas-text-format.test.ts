import { describe, expect, test } from "vitest";

import { isMarkdownText, resolveCanvasTextContent } from "./canvas-text-format";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

function textNode(metadata: CanvasNodeData["metadata"]): CanvasNodeData {
    return { id: "n1", type: CanvasNodeType.Text, title: "文本", position: { x: 0, y: 0 }, width: 340, height: 240, metadata };
}

describe("canvas-text-format", () => {
    test("只有 textFormat=markdown 才按 Markdown 展示", () => {
        expect(isMarkdownText(textNode({ textFormat: "markdown" }))).toBe(true);
        expect(isMarkdownText(textNode({ textFormat: "plain" }))).toBe(false);
        expect(isMarkdownText(textNode({}))).toBe(false);
        expect(isMarkdownText(null)).toBe(false);
    });

    test("正文直接取 metadata.content，不因内容形似资源 URL 回退 prompt", () => {
        expect(resolveCanvasTextContent(textNode({ content: "/api/resources/res-1/file", prompt: "原始文本" }))).toBe("/api/resources/res-1/file");
        expect(resolveCanvasTextContent(textNode({ content: "正常文本", prompt: "旧提示词" }))).toBe("正常文本");
        expect(resolveCanvasTextContent(textNode({ content: "", prompt: "旧提示词" }))).toBe("");
        expect(resolveCanvasTextContent(null)).toBe("");
    });
});
