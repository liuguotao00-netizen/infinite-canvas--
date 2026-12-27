import { expect, test } from "vitest";

import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { nodeMediaTools } from "./media-tools";

function node(type: CanvasNodeType, metadata: CanvasNodeMetadata = {}): CanvasNodeData {
    return { id: type, type, title: type, position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

test("仅 storageKey 与仅 previewContent 的图片/视频可预览并进入生成设置", () => {
    for (const type of [CanvasNodeType.Image, CanvasNodeType.Panorama, CanvasNodeType.Video]) {
        expect(nodeMediaTools(node(type, { storageKey: "resource:r1" }))).toMatchObject({ hasSource: true, preview: true, settings: true, editable: true });
        expect(nodeMediaTools(node(type, { previewContent: "https://cdn.example/p.jpg" }))).toMatchObject({ hasSource: true, preview: true, settings: true, editable: true });
    }
});

test("空媒体不可预览；音频忽略 previewContent 且只保留生成设置", () => {
    for (const type of [CanvasNodeType.Image, CanvasNodeType.Panorama, CanvasNodeType.Video, CanvasNodeType.Audio]) {
        expect(nodeMediaTools(node(type))).toMatchObject({ hasSource: false, preview: false });
    }
    expect(nodeMediaTools(node(CanvasNodeType.Image))).toMatchObject({ settings: true });
    expect(nodeMediaTools(node(CanvasNodeType.Video))).toMatchObject({ settings: true });
    expect(nodeMediaTools(node(CanvasNodeType.Audio, { storageKey: "resource:a" }))).toMatchObject({ hasSource: true, preview: false, settings: true });
    expect(nodeMediaTools(node(CanvasNodeType.Audio, { previewContent: "https://cdn.example/a.jpg" }))).toMatchObject({ hasSource: false, preview: false, settings: true });
});

test("可编辑文本提供文本生成设置入口，锁定与角色文本不提供；Config 提供生成配置", () => {
    expect(nodeMediaTools(node(CanvasNodeType.Text, { content: "正文" }))).toMatchObject({ preview: false, settings: true, editable: true });
    expect(nodeMediaTools(node(CanvasNodeType.Text, { content: "正文", locked: true }))).toMatchObject({ preview: false, settings: false, editable: false });
    expect(nodeMediaTools(node(CanvasNodeType.Text, { content: "角色", workflowKind: "character" }))).toMatchObject({ preview: false, settings: false });
    expect(nodeMediaTools(node(CanvasNodeType.Config, { generationMode: "image" }))).toMatchObject({ preview: false, settings: true, editable: true });
    expect(nodeMediaTools(node(CanvasNodeType.Image, { previewContent: "https://cdn.example/p.jpg", locked: true }))).toMatchObject({ preview: true, editable: false });
});
