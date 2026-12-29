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
    CANVAS_GENERATE_SUBMENU_SPECS,
    CANVAS_NODE_FILTER_OPTIONS,
    CANVAS_NODE_REGISTRY,
    CANVAS_NODE_TYPE_ORDER,
    CANVAS_TOP_LEVEL_CREATE_SPECS,
    NODE_DEFAULT_SIZE,
    PANORAMA_NODE_SIZE,
    getNodeSpec,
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

describe("canvas node-registry", () => {
    test("100% 覆盖全部 10 个 CanvasNodeType 且与权威顺序表一致", () => {
        const allTypes = Object.values(CanvasNodeType);
        expect(allTypes).toHaveLength(10);
        expect(CANVAS_NODE_TYPE_ORDER).toHaveLength(10);
        expect(new Set(CANVAS_NODE_TYPE_ORDER)).toEqual(new Set(allTypes));
        expect(Object.keys(CANVAS_NODE_REGISTRY).sort()).toEqual([...allTypes].sort());
        expect(Object.keys(NODE_DEFAULT_SIZE).sort()).toEqual([...allTypes].sort());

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

    test("默认尺寸、标题、简称与初始 metadata 与既有契约完全一致", () => {
        expect(PANORAMA_NODE_SIZE).toEqual({ width: 340, height: 170 });
        expect(PANORAMA_NODE_SIZE_REEXPORT).toBe(PANORAMA_NODE_SIZE);

        expect(NODE_DEFAULT_SIZE).toEqual({
            [CanvasNodeType.Image]: { width: 420, height: 236, title: "图片" },
            [CanvasNodeType.Panorama]: { width: 340, height: 170, title: "全景图" },
            [CanvasNodeType.Text]: { width: 340, height: 240, title: "文本" },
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
        expect(getNodeSpec(CanvasNodeType.Config).metadata).toEqual({
            content: "",
            status: "idle",
            generationMode: "image",
            imageSizeSource: "default",
        });

        // 校验命令搜索简称与侧栏筛选下拉文案
        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Panorama].shortLabel).toBe("全景");
        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Config].shortLabel).toBe("配置");
        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Director].shortLabel).toBe("导演");
        expect(CANVAS_NODE_REGISTRY[CanvasNodeType.Group].shortLabel).toBe("分组");
        expect(CANVAS_NODE_FILTER_OPTIONS).toEqual([
            { label: "全部", value: "all" },
            { label: "图片", value: CanvasNodeType.Image },
            { label: "全景图", value: CanvasNodeType.Panorama },
            { label: "文本", value: CanvasNodeType.Text },
            { label: "配置", value: CanvasNodeType.Config },
            { label: "视频", value: CanvasNodeType.Video },
            { label: "音频", value: CanvasNodeType.Audio },
            { label: "调色", value: CanvasNodeType.ColorGrade },
            { label: "图像预处理", value: CanvasNodeType.MediaConversion },
            { label: "导演台", value: CanvasNodeType.Director },
            { label: "组", value: CanvasNodeType.Group },
        ]);
    });

    test("创建菜单分区、顺序、标题与描述完整且与连线菜单保持一致", () => {
        expect(CANVAS_GENERATE_SUBMENU_SPECS.map((spec) => spec.type)).toEqual([
            CanvasNodeType.Text,
            CanvasNodeType.Image,
            CanvasNodeType.Video,
        ]);
        expect(CANVAS_TOP_LEVEL_CREATE_SPECS.map((spec) => spec.type)).toEqual([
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

        // Group 不出现在任何创建菜单中
        expect(CANVAS_CONNECTION_CREATE_SPECS.some((spec) => spec.type === CanvasNodeType.Group)).toBe(false);
        expect(CANVAS_GENERATE_SUBMENU_SPECS.some((spec) => spec.type === CanvasNodeType.Group)).toBe(false);
        expect(CANVAS_TOP_LEVEL_CREATE_SPECS.some((spec) => spec.type === CanvasNodeType.Group)).toBe(false);

        expect(
            CANVAS_CONNECTION_CREATE_SPECS.map((spec) => ({
                type: spec.type,
                title: spec.createMenu.title,
                description: spec.createMenu.description,
            })),
        ).toEqual([
            { type: CanvasNodeType.Text, title: "文本生成", description: undefined },
            { type: CanvasNodeType.Image, title: "图片生成", description: undefined },
            { type: CanvasNodeType.Video, title: "视频生成", description: undefined },
            { type: CanvasNodeType.Audio, title: "音频参考", description: undefined },
            { type: CanvasNodeType.Panorama, title: "全景图", description: "文生全景、图生全景" },
            { type: CanvasNodeType.ColorGrade, title: "实时调色", description: "无损亮度/对比度/饱和度/色相" },
            { type: CanvasNodeType.Config, title: "配置节点", description: "模型、尺寸、数量和输入顺序" },
            { type: CanvasNodeType.MediaConversion, title: "图像预处理", description: "本地灰度 / Canny 边缘 / 线稿" },
            { type: CanvasNodeType.Director, title: "3D 导演台", description: "3D场景、角色、机位" },
        ]);
    });

    test("注册表静态 capabilities 与 canvas-node-toolbar-by-type 全部 11 个规则函数严格一致", () => {
        for (const type of CANVAS_NODE_TYPE_ORDER) {
            const caps = CANVAS_NODE_REGISTRY[type].capabilities;
            const emptyNode = makeNode(type, {});
            const sourcedNode = makeNode(type, { content: "https://cdn.example/media.bin" });

            // 生成入口与主工具条按钮
            expect(generationEntryOnPrimaryToolbar(emptyNode)).toBe(caps.generationEntry === "primary-toolbar");
            expect(generationEntryOnPrimaryToolbar(sourcedNode)).toBe(caps.generationEntry === "primary-toolbar");
            expect(shouldShowGenerationToolbarButton(emptyNode)).toBe(caps.generationEntry === "primary-toolbar");
            expect(generationEntryInMoreMenu(emptyNode)).toBe(caps.generationEntry === "more-menu");
            expect(generationEntryInMoreMenu(sourcedNode)).toBe(caps.generationEntry === "more-menu");

            // 宽高比锁定（纯静态能力）
            expect(moreMenuAspectLock(emptyNode)).toBe(caps.aspectLock);
            expect(moreMenuAspectLock(sourcedNode)).toBe(caps.aspectLock);

            // 上传（无源）/ 替换（有源）
            expect(mediaUploadOnPrimaryToolbar(emptyNode)).toBe(caps.uploadReplace);
            expect(mediaUploadOnPrimaryToolbar(sourcedNode)).toBe(false);
            expect(mediaReplaceInMoreMenu(emptyNode)).toBe(false);
            expect(mediaReplaceInMoreMenu(sourcedNode)).toBe(caps.uploadReplace);
            expect(moreMenuReplaceImage(emptyNode)).toBe(false);
            expect(moreMenuReplaceImage(sourcedNode)).toBe(type === CanvasNodeType.Image && caps.uploadReplace);

            // 反推提示词 / 预览 / 下载（有源时生效）
            expect(moreMenuReversePrompt(emptyNode)).toBe(false);
            expect(moreMenuReversePrompt(sourcedNode)).toBe(caps.reversePrompt);
            expect(primaryToolbarPreview(emptyNode)).toBe(false);
            expect(primaryToolbarPreview(sourcedNode)).toBe(caps.preview);
            expect(primaryToolbarDownload(emptyNode)).toBe(false);
            expect(primaryToolbarDownload(sourcedNode)).toBe(caps.download);

            // 保存到素材策略
            expect(moreMenuSaveToAsset(emptyNode)).toBe(caps.saveToAsset === "editable-text");
            expect(moreMenuSaveToAsset(sourcedNode)).toBe(
                caps.saveToAsset === "editable-text" || caps.saveToAsset === "when-has-source",
            );
        }

        // Text(character) 角色卡运行时特例不受静态注册表破坏
        const characterNode = makeNode(CanvasNodeType.Text, { workflowKind: "character", content: "主角设定" });
        expect(generationEntryOnPrimaryToolbar(characterNode)).toBe(false);
        expect(shouldShowGenerationToolbarButton(characterNode)).toBe(false);
        expect(generationEntryInMoreMenu(characterNode)).toBe(false);
        expect(moreMenuSaveToAsset(characterNode)).toBe(false);
    });
});
