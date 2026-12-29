import { expect, test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    generationEntryInMoreMenu,
    generationEntryOnPrimaryToolbar,
    moreMenuAspectLock,
    moreMenuReplaceImage,
    moreMenuReversePrompt,
    moreMenuSaveToAsset,
    mediaReplaceInMoreMenu,
    mediaUploadOnPrimaryToolbar,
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
    expect(moreMenuSaveToAsset(node(CanvasNodeType.Text, { workflowKind: "character", content: "角色" }))).toBe(false);
    const emptyAudio = node(CanvasNodeType.Audio);
    const audio = node(CanvasNodeType.Audio, { content: "a.mp3" });
    expect(mediaUploadOnPrimaryToolbar(emptyAudio)).toBe(true);
    expect(mediaUploadOnPrimaryToolbar(audio)).toBe(false);
    expect(mediaReplaceInMoreMenu(emptyAudio)).toBe(false);
    expect(mediaReplaceInMoreMenu(audio)).toBe(true);
    expect(moreMenuSaveToAsset(audio)).toBe(true);
    expect(moreMenuSaveToAsset(node(CanvasNodeType.Video, { content: "v.mp4" }))).toBe(true);
});