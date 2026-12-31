import { expect, test } from "vitest";

import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { nodeMediaTools } from "./media-tools";

function node(type: CanvasNodeType, metadata: CanvasNodeMetadata = {}): CanvasNodeData {
    return { id: type, type, title: type, position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

test("仅 storageKey 与仅 previewContent 的图片/视频可预览并进入生成设置", () => {
    for (const type of [CanvasNodeType.Image, CanvasNodeType.Panorama, CanvasNodeType.Video]) {
        expect(nodeMediaTools(node(type, { storageKey: "resource:r1" }))).toMatchObject({
            hasSource: true,
            preview: true,
            settings: true,
            editable: true,
        });
        expect(nodeMediaTools(node(type, { previewContent: "https://cdn.example/p.jpg" }))).toMatchObject({
            hasSource: true,
            preview: true,
            settings: true,
            editable: true,
        });
    }
});

test("空媒体不可预览；音频忽略 previewContent 且只保留生成设置", () => {
    for (const type of [CanvasNodeType.Image, CanvasNodeType.Panorama, CanvasNodeType.Video, CanvasNodeType.Audio]) {
        expect(nodeMediaTools(node(type))).toMatchObject({ hasSource: false, preview: false });
    }
    expect(nodeMediaTools(node(CanvasNodeType.Image))).toMatchObject({ settings: true });
    expect(nodeMediaTools(node(CanvasNodeType.Video))).toMatchObject({ settings: true });
    expect(nodeMediaTools(node(CanvasNodeType.Audio, { storageKey: "resource:a" }))).toMatchObject({
        hasSource: true,
        preview: false,
        settings: true,
    });
    expect(nodeMediaTools(node(CanvasNodeType.Audio, { previewContent: "https://cdn.example/a.jpg" }))).toMatchObject({
        hasSource: false,
        preview: false,
        settings: true,
    });
});

test("覆盖全部 12 节点：Text/Config/锚点卡/预处理/调色/导演台/分组工具位准确", () => {
    expect(nodeMediaTools(node(CanvasNodeType.Text, { content: "正文" }))).toMatchObject({
        preview: false,
        settings: true,
        editable: true,
    });
    expect(nodeMediaTools(node(CanvasNodeType.Text, { content: "正文", locked: true }))).toMatchObject({
        preview: false,
        settings: false,
        editable: false,
    });
    expect(nodeMediaTools(node(CanvasNodeType.Config, { generationMode: "image" }))).toMatchObject({
        preview: false,
        settings: true,
        editable: true,
    });
    expect(nodeMediaTools(node(CanvasNodeType.Image, { previewContent: "https://cdn.example/p.jpg", locked: true }))).toMatchObject({
        preview: true,
        editable: false,
    });

    // 角色卡与商品卡：有激活图时允许预览，不进入通用生成设置；无激活图不可预览
    expect(nodeMediaTools(node(CanvasNodeType.Character, { content: "仅文本摘要" }))).toMatchObject({
        hasSource: false,
        preview: false,
        settings: false,
        editable: true,
    });
    expect(
        nodeMediaTools(
            node(CanvasNodeType.Character, {
                characterCard: {
                    name: "林夏",
                    selectedOutfitId: "o1",
                    outfits: [{ id: "o1", label: "日常", storageKey: "resource:c1" }],
                },
            }),
        ),
    ).toMatchObject({ hasSource: true, preview: true, settings: false, editable: true });

    expect(nodeMediaTools(node(CanvasNodeType.Product, { content: "仅摘要" }))).toMatchObject({
        hasSource: false,
        preview: false,
        settings: false,
        editable: true,
    });
    expect(
        nodeMediaTools(
            node(CanvasNodeType.Product, {
                productCard: {
                    name: "保温杯",
                    sellingPoints: [],
                    activeImageIds: ["p1"],
                    images: [{ id: "p1", angle: "front", previewUrl: "https://cdn.example/cup.png" }],
                },
            }),
        ),
    ).toMatchObject({ hasSource: true, preview: true, settings: false, editable: true });

    // 调色 / 图像预处理 / 导演台 / 分组
    expect(nodeMediaTools(node(CanvasNodeType.ColorGrade))).toMatchObject({
        hasSource: false,
        preview: false,
        settings: false,
    });
    expect(nodeMediaTools(node(CanvasNodeType.MediaConversion, { storageKey: "resource:mc-1" }))).toMatchObject({
        hasSource: true,
        preview: true,
        settings: false,
    });
    expect(nodeMediaTools(node(CanvasNodeType.Director))).toMatchObject({
        hasSource: false,
        preview: false,
        settings: false,
    });
    expect(nodeMediaTools(node(CanvasNodeType.Group))).toMatchObject({
        hasSource: false,
        preview: false,
        settings: false,
    });
});
