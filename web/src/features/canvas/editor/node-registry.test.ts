import { describe, expect, test } from "vitest";

import { PANORAMA_IMAGE_SIZE } from "@/features/canvas/generation/domain/config";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    generationEntryInMoreMenu,
    generationEntryOnPrimaryToolbar,
    mediaReplaceInMoreMenu,
    mediaUploadOnPrimaryToolbar,
    moreMenuAspectLock,
    moreMenuReplaceImage,
    moreMenuReversePrompt,
    moreMenuSaveToAsset,
    primaryToolbarDownload,
    primaryToolbarPreview,
    shouldShowGenerationToolbarButton,
} from "../workspace/components/canvas-node-toolbar-by-type";
import { PANORAMA_NODE_SIZE as PANORAMA_NODE_SIZE_REEXPORT } from "../workspace/utils/canvas-panorama";
import {
    CANVAS_CONNECTION_CREATE_SPECS,
    CANVAS_CREATABLE_NODE_SPECS,
    CANVAS_GENERATE_SUBMENU_SPECS,
    CANVAS_NODE_FILTER_OPTIONS,
    CANVAS_NODE_REGISTRY,
    CANVAS_NODE_TYPE_ORDER,
    CANVAS_TOP_LEVEL_CREATE_SPECS,
    NODE_DEFAULT_SIZE,
    PANORAMA_NODE_SIZE,
    getNodeSpec,
    nodeSupportsBottomPanel,
} from "./node-registry";

function makeNode(type: CanvasNodeType, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    const spec = getNodeSpec(type);
    return {
        id: `test-${type}`,
        type,
        title: spec.title,
        position: { x: 0, y: 0 },
        width: spec.width,
        height: spec.height,
        metadata,
    };
}

function makeSourcedMetadata(type: CanvasNodeType): CanvasNodeData["metadata"] {
    if (type === CanvasNodeType.Character) {
        return {
            content: "主角摘要",
            characterCard: {
                name: "主角",
                selectedOutfitId: "o1",
                outfits: [{ id: "o1", label: "默认造型", storageKey: "resource:char-1" }],
            },
        };
    }
    if (type === CanvasNodeType.Product) {
        return {
            content: "商品摘要",
            productCard: {
                name: "商品",
                sellingPoints: ["轻巧便携"],
                activeImageIds: ["p1"],
                images: [{ id: "p1", angle: "front", storageKey: "resource:prod-1" }],
            },
        };
    }
    return { content: "https://cdn.example/media.bin" };
}

describe("canvas node-registry", () => {
    test("100% 覆盖全部 13 个 CanvasNodeType 且与权威顺序表一致", () => {
        const allTypes = Object.values(CanvasNodeType);
        expect(allTypes).toHaveLength(13);
        expect(CANVAS_NODE_TYPE_ORDER).toHaveLength(13);
        expect(new Set(CANVAS_NODE_TYPE_ORDER)).toEqual(new Set(allTypes));
        expect(Object.keys(CANVAS_NODE_REGISTRY).sort()).toEqual([...allTypes].sort());
        expect(Object.keys(NODE_DEFAULT_SIZE).sort()).toEqual([...allTypes].sort());
        expect(CANVAS_CREATABLE_NODE_SPECS.map((spec) => spec.type)).not.toContain(CanvasNodeType.Group);
        expect(CANVAS_CREATABLE_NODE_SPECS).toHaveLength(12);

        for (const type of allTypes) {
            const spec = getNodeSpec(type);
            expect(spec).toBe(CANVAS_NODE_REGISTRY[type]);
            expect(spec.type).toBe(type);
            expect(spec.width).toBeGreaterThan(0);
            expect(spec.height).toBeGreaterThan(0);
            expect(spec.title.trim().length).toBeGreaterThan(0);
            expect(spec.label.trim().length).toBeGreaterThan(0);
            expect(spec.shortLabel.trim().length).toBeGreaterThan(0);
            expect(NODE_DEFAULT_SIZE[type]).toEqual({
                width: spec.width,
                height: spec.height,
                title: spec.title,
            });
        }
    });

    test("默认尺寸、标题、简称与初始 metadata 与 13 节点权威契约一致", () => {
        expect(PANORAMA_NODE_SIZE).toEqual({ width: 340, height: 170 });
        expect(PANORAMA_NODE_SIZE_REEXPORT).toBe(PANORAMA_NODE_SIZE);

        expect(NODE_DEFAULT_SIZE).toEqual({
            [CanvasNodeType.Image]: { width: 420, height: 236, title: "图片" },
            [CanvasNodeType.Panorama]: { width: 340, height: 170, title: "全景图" },
            [CanvasNodeType.Text]: { width: 340, height: 240, title: "文本" },
            [CanvasNodeType.Note]: { width: 260, height: 220, title: "便笺" },
            [CanvasNodeType.Character]: { width: 280, height: 360, title: "角色卡" },
            [CanvasNodeType.Product]: { width: 280, height: 360, title: "商品卡" },
            [CanvasNodeType.Config]: { width: 440, height: 240, title: "生成配置" },
            [CanvasNodeType.Video]: { width: 420, height: 236, title: "视频" },
            [CanvasNodeType.Audio]: { width: 340, height: 160, title: "音频" },
            [CanvasNodeType.ColorGrade]: { width: 320, height: 340, title: "调色" },
            [CanvasNodeType.MediaConversion]: { width: 340, height: 320, title: "图像预处理" },
            [CanvasNodeType.Director]: { width: 360, height: 320, title: "导演台" },
            [CanvasNodeType.Group]: { width: 760, height: 480, title: "组" },
        });

        expect(getNodeSpec(CanvasNodeType.Panorama).metadata).toEqual({
            content: "",
            status: "idle",
            size: PANORAMA_IMAGE_SIZE,
            panoramaSourcePrompt: "",
        });
        expect(getNodeSpec(CanvasNodeType.Text).metadata).toEqual({
            content: "",
            status: "idle",
            fontSize: 14,
        });
        expect(getNodeSpec(CanvasNodeType.Character).metadata).toMatchObject({
            content: "",
            status: "idle",
            characterCard: {
                name: "",
                selectedOutfitId: "outfit-default",
            },
        });
        expect(getNodeSpec(CanvasNodeType.Product).metadata).toMatchObject({
            content: "",
            status: "idle",
            productCard: {
                name: "",
            },
        });
        expect(getNodeSpec(CanvasNodeType.Config).metadata).toEqual({
            content: "",
            status: "idle",
            generationMode: "image",
            imageSizeSource: "default",
        });

        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Character].shortLabel).toBe("角色");
        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Product].shortLabel).toBe("商品");
        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Panorama].shortLabel).toBe("全景");
        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Config].shortLabel).toBe("配置");
        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Director].shortLabel).toBe("导演");
        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Group].shortLabel).toBe("分组");
        expect(CANVAS_NODE_FILTER_OPTIONS).toEqual([
            { label: "全部", value: "all" },
            { label: "图片", value: CanvasNodeType.Image },
            { label: "全景图", value: CanvasNodeType.Panorama },
            { label: "文本", value: CanvasNodeType.Text },
            { label: "便笺", value: CanvasNodeType.Note },
            { label: "角色卡", value: CanvasNodeType.Character },
            { label: "商品卡", value: CanvasNodeType.Product },
            { label: "配置", value: CanvasNodeType.Config },
            { label: "视频", value: CanvasNodeType.Video },
            { label: "音频", value: CanvasNodeType.Audio },
            { label: "调色", value: CanvasNodeType.ColorGrade },
            { label: "图像预处理", value: CanvasNodeType.MediaConversion },
            { label: "导演台", value: CanvasNodeType.Director },
            { label: "组", value: CanvasNodeType.Group },
        ]);
    });

    test("创建菜单分区、顺序、标题与描述完整且角色卡/商品卡不进入连线创建菜单", () => {
        expect(CANVAS_GENERATE_SUBMENU_SPECS.map((spec) => spec.type)).toEqual([
            CanvasNodeType.Text,
            CanvasNodeType.Image,
            CanvasNodeType.Video,
        ]);
        expect(CANVAS_TOP_LEVEL_CREATE_SPECS.map((spec) => spec.type)).toEqual([
            CanvasNodeType.Note,
            CanvasNodeType.Character,
            CanvasNodeType.Product,
            CanvasNodeType.Audio,
            CanvasNodeType.Panorama,
            CanvasNodeType.ColorGrade,
            CanvasNodeType.Config,
            CanvasNodeType.MediaConversion,
            CanvasNodeType.Director,
        ]);
        expect(CANVAS_CONNECTION_CREATE_SPECS.map((spec) => spec.type)).toEqual([
            CanvasNodeType.Text,
            CanvasNodeType.Image,
            CanvasNodeType.Video,
            CanvasNodeType.Audio,
            CanvasNodeType.Panorama,
            CanvasNodeType.ColorGrade,
            CanvasNodeType.Config,
            CanvasNodeType.MediaConversion,
            CanvasNodeType.Director,
        ]);

        // Group 不出现在任何创建菜单中；Character / Product 仅出现在顶层添加菜单中
        expect(CANVAS_CONNECTION_CREATE_SPECS.some((spec) => spec.type === CanvasNodeType.Group)).toBe(false);
        expect(CANVAS_CONNECTION_CREATE_SPECS.some((spec) => spec.type === CanvasNodeType.Character)).toBe(false);
        expect(CANVAS_CONNECTION_CREATE_SPECS.some((spec) => spec.type === CanvasNodeType.Product)).toBe(false);
        expect(CANVAS_GENERATE_SUBMENU_SPECS.some((spec) => spec.type === CanvasNodeType.Group)).toBe(false);
        expect(CANVAS_TOP_LEVEL_CREATE_SPECS.some((spec) => spec.type === CanvasNodeType.Group)).toBe(false);

        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Character].createMenu).toEqual({
            inConnectionMenu: false,
            slot: "top-level",
            order: 3.1,
            title: "角色卡",
            description: "主角 / 模特 / 换装",
        });
        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Product].createMenu).toEqual({
            inConnectionMenu: false,
            slot: "top-level",
            order: 3.2,
            title: "商品卡",
            description: "商品图 / 卖点事实",
        });
    });

    test("注册表静态 capabilities 与 canvas-node-toolbar-by-type 全部 11 个规则函数严格一致", () => {
        for (const type of CANVAS_NODE_TYPE_ORDER) {
            const caps = CANVAS_NODE_REGISTRY[type].capabilities;
            const emptyNode = makeNode(type, {});
            const sourcedNode = makeNode(type, makeSourcedMetadata(type));

            expect(generationEntryOnPrimaryToolbar(emptyNode)).toBe(caps.generationEntry === "primary-toolbar");
            expect(generationEntryOnPrimaryToolbar(sourcedNode)).toBe(caps.generationEntry === "primary-toolbar");
            expect(shouldShowGenerationToolbarButton(emptyNode)).toBe(caps.generationEntry === "primary-toolbar");
            expect(generationEntryInMoreMenu(emptyNode)).toBe(caps.generationEntry === "more-menu");
            expect(generationEntryInMoreMenu(sourcedNode)).toBe(caps.generationEntry === "more-menu");

            expect(moreMenuAspectLock(emptyNode)).toBe(caps.aspectLock);
            expect(moreMenuAspectLock(sourcedNode)).toBe(caps.aspectLock);

            expect(mediaUploadOnPrimaryToolbar(emptyNode)).toBe(caps.uploadReplace);
            expect(mediaUploadOnPrimaryToolbar(sourcedNode)).toBe(false);
            expect(mediaReplaceInMoreMenu(emptyNode)).toBe(false);
            expect(mediaReplaceInMoreMenu(sourcedNode)).toBe(caps.uploadReplace);
            expect(moreMenuReplaceImage(emptyNode)).toBe(false);
            expect(moreMenuReplaceImage(sourcedNode)).toBe(type === CanvasNodeType.Image && caps.uploadReplace);

            expect(moreMenuReversePrompt(emptyNode)).toBe(false);
            expect(moreMenuReversePrompt(sourcedNode)).toBe(caps.reversePrompt);
            expect(primaryToolbarPreview(emptyNode)).toBe(false);
            expect(primaryToolbarPreview(sourcedNode)).toBe(caps.preview);
            expect(primaryToolbarDownload(emptyNode)).toBe(false);
            expect(primaryToolbarDownload(sourcedNode)).toBe(caps.download);

            expect(moreMenuSaveToAsset(emptyNode)).toBe(caps.saveToAsset === "editable-text");
            expect(moreMenuSaveToAsset(sourcedNode)).toBe(
                caps.saveToAsset === "editable-text" || caps.saveToAsset === "when-has-source",
            );
        }

        // 一等角色卡与商品卡无生成入口、不走通用存素材；仅在具备激活图时允许预览
        const characterEmpty = makeNode(CanvasNodeType.Character, { content: "仅文本摘要" });
        const productEmpty = makeNode(CanvasNodeType.Product, { content: "仅商品摘要" });
        for (const cardNode of [characterEmpty, productEmpty]) {
            expect(generationEntryOnPrimaryToolbar(cardNode)).toBe(false);
            expect(shouldShowGenerationToolbarButton(cardNode)).toBe(false);
            expect(generationEntryInMoreMenu(cardNode)).toBe(false);
            expect(moreMenuSaveToAsset(cardNode)).toBe(false);
            expect(primaryToolbarPreview(cardNode)).toBe(false);
        }
    });

    test("nodeSupportsBottomPanel 与 capabilities.generationEntry 严格同源，拦截无生成面板节点误弹", () => {
        for (const type of CANVAS_NODE_TYPE_ORDER) {
            expect(nodeSupportsBottomPanel(type)).toBe(CANVAS_NODE_REGISTRY[type].capabilities.generationEntry !== "none");
        }
        expect(nodeSupportsBottomPanel(undefined)).toBe(false);
        for (const blocked of [
            CanvasNodeType.Character,
            CanvasNodeType.Product,
            CanvasNodeType.ColorGrade,
            CanvasNodeType.MediaConversion,
            CanvasNodeType.Director,
            CanvasNodeType.Group,
        ]) {
            expect(nodeSupportsBottomPanel(blocked)).toBe(false);
        }
        for (const allowed of [
            CanvasNodeType.Image,
            CanvasNodeType.Panorama,
            CanvasNodeType.Text,
            CanvasNodeType.Config,
            CanvasNodeType.Video,
            CanvasNodeType.Audio,
        ]) {
            expect(nodeSupportsBottomPanel(allowed)).toBe(true);
        }
    });
});
