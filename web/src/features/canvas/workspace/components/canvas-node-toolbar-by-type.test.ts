import { expect, test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    generationEntryInMoreMenu,
    generationEntryOnPrimaryToolbar,
    isAnchorCardNode,
    moreMenuAspectLock,
    moreMenuReplaceImage,
    moreMenuReversePrompt,
    moreMenuSaveToAsset,
    mediaReplaceInMoreMenu,
    mediaUploadOnPrimaryToolbar,
    primaryToolbarPreview,
    shouldShowGenerationToolbarButton,
} from "./canvas-node-toolbar-by-type";

function node(type: CanvasNodeType, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return { id: type, type, title: type, position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

test("按节点类型：生成入口主条 vs ⋯", () => {
    expect(generationEntryOnPrimaryToolbar(node(CanvasNodeType.Text, { content: "a" }))).toBe(true);
    expect(generationEntryOnPrimaryToolbar(node(CanvasNodeType.Config))).toBe(true);
    expect(generationEntryOnPrimaryToolbar(node(CanvasNodeType.Image, { content: "x" }))).toBe(false);
    expect(generationEntryInMoreMenu(node(CanvasNodeType.Video, { content: "v" }))).toBe(true);
    expect(generationEntryOnPrimaryToolbar(node(CanvasNodeType.Audio, { content: "a" }))).toBe(true);
    expect(generationEntryInMoreMenu(node(CanvasNodeType.Audio, { content: "a" }))).toBe(false);
    expect(generationEntryInMoreMenu(node(CanvasNodeType.Director))).toBe(false);
    expect(generationEntryInMoreMenu(node(CanvasNodeType.Group))).toBe(false);
    expect(shouldShowGenerationToolbarButton(node(CanvasNodeType.Text, { content: "a", locked: true }))).toBe(true);
});

test("按节点类型：⋯ 素材与图片特有项", () => {
    const img = node(CanvasNodeType.Image, { content: "https://x/a.png" });
    const pano = node(CanvasNodeType.Panorama, { content: "https://x/p.jpg" });
    expect(moreMenuAspectLock(img)).toBe(true);
    expect(moreMenuAspectLock(pano)).toBe(false);
    expect(moreMenuReplaceImage(img)).toBe(true);
    expect(moreMenuReplaceImage(pano)).toBe(false);
    expect(moreMenuReversePrompt(img)).toBe(true);
    expect(moreMenuReversePrompt(pano)).toBe(false);
    expect(moreMenuSaveToAsset(node(CanvasNodeType.Text, { content: "文案" }))).toBe(true);
    const emptyAudio = node(CanvasNodeType.Audio);
    const audio = node(CanvasNodeType.Audio, { content: "a.mp3" });
    expect(mediaUploadOnPrimaryToolbar(emptyAudio)).toBe(true);
    expect(mediaUploadOnPrimaryToolbar(audio)).toBe(false);
    expect(mediaReplaceInMoreMenu(emptyAudio)).toBe(false);
    expect(mediaReplaceInMoreMenu(audio)).toBe(true);
    expect(moreMenuSaveToAsset(audio)).toBe(true);
    expect(moreMenuSaveToAsset(node(CanvasNodeType.Video, { content: "v.mp4" }))).toBe(true);
});

test("按节点类型：角色卡与商品卡一等锚点卡能力判定", () => {
    const characterWithImg = node(CanvasNodeType.Character, {
        characterCard: {
            name: "林岚",
            selectedOutfitId: "o1",
            outfits: [{ id: "o1", label: "日常装", storageKey: "resource:char-1" }],
        },
    });
    const productWithoutImg = node(CanvasNodeType.Product, {
        productCard: {
            name: "轻量冲锋衣",
            sellingPoints: ["防风防水"],
            activeImageIds: [],
            images: [],
        },
    });
    const productWithImg = node(CanvasNodeType.Product, {
        productCard: {
            name: "轻量冲锋衣",
            sellingPoints: ["防风防水"],
            activeImageIds: ["p1"],
            images: [{ id: "p1", angle: "front", storageKey: "resource:prod-1" }],
        },
    });

    expect(isAnchorCardNode(characterWithImg)).toBe(true);
    expect(isAnchorCardNode(productWithoutImg)).toBe(true);
    expect(isAnchorCardNode(node(CanvasNodeType.Text, { content: "普通文本" }))).toBe(false);
    expect(isAnchorCardNode(node(CanvasNodeType.Image, { content: "https://x/a.png" }))).toBe(false);

    for (const card of [characterWithImg, productWithoutImg, productWithImg]) {
        expect(moreMenuSaveToAsset(card)).toBe(false);
        expect(generationEntryOnPrimaryToolbar(card)).toBe(false);
        expect(generationEntryInMoreMenu(card)).toBe(false);
        expect(shouldShowGenerationToolbarButton(card)).toBe(false);
    }

    // P0-19：具备激活参考图的锚点卡允许全屏预览展示首张激活图，无图商品卡保持禁止。
    expect(primaryToolbarPreview(characterWithImg)).toBe(true);
    expect(primaryToolbarPreview(productWithoutImg)).toBe(false);
    expect(primaryToolbarPreview(productWithImg)).toBe(true);
});