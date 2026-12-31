import { describe, expect, test } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { nodeMediaTools } from "../editor/media-tools";
import {
    extractNodePrimaryVisual,
    extractNodeSearchableText,
    extractNodeVisualList,
    nodeMinimapRole,
    nodeSupportsVariant,
} from "../editor/node-registry";
import { buildGenerationConfig } from "../generation/domain/config";
import {
    expandCanvasNodeToInputs,
    normalizeAudioSlotRef,
    normalizeFrameSlotRef,
    resolveNodePrimaryResourceKind,
} from "../generation/domain/node-input-expansion";
import { effectiveInputCandidateFromNode } from "../generation/domain/effective-inputs";
import { canvasNodeToAsset } from "../lib/canvas-node-asset";
import {
    buildAllCanvasResourceReferences,
    buildAssistantCanvasNodeReferences,
} from "./utils/canvas-resource-references";
import { resolveUpstreamCompareNode, buildCompareImageItem } from "../lib/canvas-compare-source";
import { layoutCanvasAuto } from "../lib/canvas-layout";
import { mediaConversionSourceFingerprint } from "../media/domain/media-conversion";
import { preferredImageDownloadFormat } from "../media/domain/media-download";
import { CANVAS_AGENT_GENERATED_TOOL_SCHEMAS } from "./agent/canvas-agent-tool-schemas.generated";
import { extractSelectedAnchorCardsForBrief } from "../lib/canvas-anchor-cards";
import { buildNodeGenerationContext, resolveGenerationSpecExtrasForTarget } from "./canvas-generation-context";
import { buildCanvasClipboard, buildPastedCanvasNodes } from "./utils/canvas-clipboard";
import { extractGroupFolderCoverNodes } from "./utils/canvas-group";
import { deriveCanvasContextMenuState } from "./[id]/components/canvas-context-menu-props";

function makeCharacterNode(id = "char-1"): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Character,
        title: "主角林夏",
        position: { x: 0, y: 0 },
        width: 280,
        height: 360,
        metadata: {
            characterCard: {
                name: "林夏",
                role: "咖啡师女主",
                aliases: ["小夏"],
                voiceId: "minimax-voice-linxia",
                voiceName: "清冷女声",
                voiceSampleResourceKey: "resource:voice-linxia",
                selectedOutfitId: "outfit-2",
                outfits: [
                    { id: "outfit-1", label: "常服", storageKey: "resource:char-casual" },
                    { id: "outfit-2", label: "围裙造型", storageKey: "resource:char-apron", previewUrl: "https://cdn.example/apron.png" },
                ],
            },
        },
    };
}

function makeProductNode(id = "prod-1"): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Product,
        title: "保温杯",
        position: { x: 0, y: 0 },
        width: 280,
        height: 360,
        metadata: {
            productCard: {
                name: "磨砂保温杯",
                visualAnchor: "雾霾蓝磨砂杯身",
                sellingPoints: ["316不锈钢", "长效保温24小时"],
                activeImageIds: ["cutout", "detail"],
                images: [
                    { id: "cutout", angle: "cutout", label: "透明主体", storageKey: "resource:prod-cutout", previewUrl: "https://cdn.example/cutout.png" },
                    { id: "detail", angle: "detail", label: "杯盖细节", storageKey: "resource:prod-detail", previewUrl: "https://cdn.example/detail.png" },
                ],
            },
        },
    };
}

describe("域 4：零胶水外部 Agent 桥、12 节点能力注册表与结构化槽位回归", () => {
    test("P0-14 / P0-15：49 工具单源生成 schema 精确划分 external 与 cloud/bridge 策略边界", () => {
        expect(CANVAS_AGENT_GENERATED_TOOL_SCHEMAS).toHaveLength(49);
        const byName = new Map(CANVAS_AGENT_GENERATED_TOOL_SCHEMAS.map((t) => [t.function.name, t]));
        const externalNames = new Set(
            CANVAS_AGENT_GENERATED_TOOL_SCHEMAS
                .filter((t) => t.policy.environments.includes("external"))
                .map((t) => t.function.name),
        );
        expect(externalNames.has("anchor_card_search")).toBe(true);
        expect(externalNames.has("place_anchor_card")).toBe(true);
        expect(externalNames.has("upsert_character_card_node")).toBe(true);
        expect(externalNames.has("upsert_product_card_node")).toBe(true);
        expect(externalNames.has("knowledge_search")).toBe(true);
        expect(externalNames.has("generate_media_batch")).toBe(true);
        expect(externalNames.has("media_batch_control")).toBe(false);
        expect(externalNames.has("canvas_inspect_image")).toBe(false);
        expect(externalNames.has("agent_profile_read")).toBe(false);
        expect(externalNames.has("analyze_video")).toBe(false);

        expect(byName.get("place_anchor_card")?.policy.write).toBe(true);
        expect(byName.get("generate_media_batch")?.policy.billing).toBe(true);
        expect(byName.get("anchor_card_search")?.policy.readOnly).toBe(true);

        for (const bridgeTool of ["bridge_list_devices", "bridge_list_capabilities", "bridge_submit_job", "bridge_get_job", "bridge_cancel_job"]) {
            expect(byName.has(bridgeTool)).toBe(true);
        }
        expect(byName.get("bridge_submit_job")?.domain).toBe("bridge");
        expect(byName.get("bridge_submit_job")?.policy.write).toBe(true);
        expect(byName.get("bridge_submit_job")?.policy.billing).toBe(false);
        expect(byName.get("bridge_list_devices")?.policy.readOnly).toBe(true);
    });

    test("P0-15：extractSelectedAnchorCardsForBrief 输出结构化角色卡与商品卡摘要", () => {
        const charNode = makeCharacterNode();
        const prodNode = makeProductNode();
        const cards = extractSelectedAnchorCardsForBrief([charNode, prodNode], new Set(["char-1", "prod-1"]));
        expect(cards.characterCards).toHaveLength(1);
        expect(cards.characterCards[0]?.name).toBe("林夏");
        expect(cards.productCards).toHaveLength(1);
        expect(cards.productCards[0]?.name).toBe("磨砂保温杯");
        expect(cards.productCards[0]?.sellingPoints).toEqual(["316不锈钢", "长效保温24小时"]);
    });

    test("P0-16 / P0-17：12 节点能力注册表驱动视觉提取、调色节点与图像预处理过期指纹", () => {
        const charNode = makeCharacterNode();
        const prodNode = makeProductNode();
        expect(extractNodePrimaryVisual(charNode)?.storageKey).toBe("resource:char-apron");
        expect(extractNodeVisualList(prodNode).map((v) => v.slotId)).toEqual(["cutout", "detail"]);

        // 角色卡 → 调色节点 → 生图全链路解析
        const gradeNode: CanvasNodeData = {
            id: "grade-1",
            type: CanvasNodeType.ColorGrade,
            title: "调色",
            position: { x: 200, y: 0 },
            width: 320,
            height: 340,
            metadata: { colorGrade: { brightness: 115, contrast: 105, saturate: 100, hueRotate: 0 } },
        };
        const expanded = expandCanvasNodeToInputs(gradeNode, {
            allNodes: [charNode, gradeNode],
            connections: [{ id: "e1", fromNodeId: "char-1", toNodeId: "grade-1" }],
            includeColorGrade: true,
        });
        expect(expanded).toHaveLength(1);
        expect(expanded[0]?.storageKey).toBe("resource:char-apron");
        expect(expanded[0]?.colorGradeSource?.upstreamStorageKey).toBe("resource:char-apron");

        // 角色卡切换造型后，图像预处理指纹精准变化
        const fp1 = mediaConversionSourceFingerprint(charNode);
        const switchedChar: CanvasNodeData = {
            ...charNode,
            metadata: {
                ...charNode.metadata,
                characterCard: { ...charNode.metadata!.characterCard!, selectedOutfitId: "outfit-1" },
            },
        };
        expect(mediaConversionSourceFingerprint(switchedChar)).not.toBe(fp1);
    });

    test("P0-18：角色卡连入音频节点时，有声音样本默认 unified_edit，纯预设音色自动继承 voiceId", () => {
        const charWithSample = makeCharacterNode();
        const charVoiceOnly: CanvasNodeData = {
            ...charWithSample,
            id: "char-voice-only",
            metadata: {
                characterCard: {
                    ...charWithSample.metadata!.characterCard!,
                    voiceSampleResourceKey: undefined,
                    voiceSampleUrl: undefined,
                },
            },
        };
        const audioNode: CanvasNodeData = {
            id: "audio-1",
            type: CanvasNodeType.Audio,
            title: "配音",
            position: { x: 300, y: 0 },
            width: 340,
            height: 160,
            metadata: {},
        };
        const globalCfg: AiConfig = { ...defaultConfig, audioMode: "", audioVoice: "default-voice" };
        const cfgWithSample = buildGenerationConfig(globalCfg, audioNode, "audio", [charWithSample]);
        expect(cfgWithSample.audioMode).toBe("unified_edit");

        const cfgWithPreset = buildGenerationConfig(globalCfg, audioNode, "audio", [charVoiceOnly]);
        expect(cfgWithPreset.audioVoice).toBe("minimax-voice-linxia");
    });

    test("P0-19 / P1-27：全屏预览支持锚点卡主图，supportsVariant 排除锚点卡并保护强类型 imageParameters", () => {
        const charNode = makeCharacterNode();
        const emptyProd: CanvasNodeData = {
            id: "prod-empty",
            type: CanvasNodeType.Product,
            title: "空白商品",
            position: { x: 0, y: 0 },
            width: 280,
            height: 360,
            metadata: { productCard: { name: "空", sellingPoints: [], activeImageIds: [], images: [] } },
        };
        expect(nodeMediaTools(charNode).preview).toBe(true);
        expect(nodeMediaTools(emptyProd).preview).toBe(false);

        expect(nodeSupportsVariant(CanvasNodeType.Character)).toBe(false);
        expect(nodeSupportsVariant(CanvasNodeType.Product)).toBe(false);
        expect(nodeSupportsVariant(CanvasNodeType.ColorGrade)).toBe(false);
        expect(nodeSupportsVariant(CanvasNodeType.Image)).toBe(true);
        expect(
            deriveCanvasContextMenuState({
                menu: { type: "node", x: 0, y: 0, nodeId: charNode.id },
                node: charNode,
                nodes: [charNode],
                selectedNodeIds: new Set([charNode.id]),
            }).canCreateVariant,
        ).toBe(false);

        // 强类型 imageParameters 保留 boolean / number 且 media-download 兼容对象读取
        const typedImageConfig: AiConfig = {
            ...defaultConfig,
            imageModel: "seedream-test",
            imageChannelId: "ch-img",
            publicChannels: [
                {
                    id: "ch-img",
                    name: "测试生图渠道",
                    protocol: "openai",
                    baseUrl: "https://api.example.com",
                    enabled: true,
                    models: ["seedream-test"],
                    modelCosts: [
                        {
                            model: "seedream-test",
                            capability: "image",
                            protocol: "seedream",
                            capabilityConfig: {
                                image: {
                                    size: { mode: "ratio", default: "1:1", ratios: ["1:1"] },
                                    resolution: { default: "auto", values: ["auto"] },
                                    quality: { default: "auto", values: ["auto"] },
                                    count: { min: 1, max: 4, default: 1 },
                                    parameters: [
                                        { name: "watermark", label: "水印", type: "boolean", default: true },
                                        { name: "steps", label: "步数", type: "integer", min: 1, max: 50, default: 20 },
                                    ],
                                },
                            },
                        },
                    ],
                },
            ],
        };
        const imgNode: CanvasNodeData = {
            id: "img-params",
            type: CanvasNodeType.Image,
            title: "生图",
            position: { x: 0, y: 0 },
            width: 420,
            height: 236,
            metadata: {
                model: "seedream-test",
                channelId: "ch-img",
                imageParameters: { watermark: false, steps: 28, output_format: "webp" },
            },
        };
        const imgCfg = buildGenerationConfig(typedImageConfig, imgNode, "image");
        expect(imgCfg.imageParameters?.watermark).toBe(false);
        expect(imgCfg.imageParameters?.steps).toBe(28);
        expect(preferredImageDownloadFormat(imgNode)).toBe("webp");
    });

    test("P1-28：视频首尾帧选择商品卡结构化槽位保留 first-frame/last-frame 角色且零 `::` 伪 ID", () => {
        const prodNode = makeProductNode();
        const videoNode: CanvasNodeData = {
            id: "vid-1",
            type: CanvasNodeType.Video,
            title: "首尾帧视频",
            position: { x: 320, y: 0 },
            width: 420,
            height: 236,
            metadata: {
                videoReferenceMode: "frames",
                firstFrameNodeId: "prod-1",
                firstFrameSlotId: "cutout",
                lastFrameNodeId: "prod-1",
                lastFrameSlotId: "detail",
            },
        };
        const conns: CanvasConnection[] = [{ id: "e1", fromNodeId: "prod-1", toNodeId: "vid-1" }];
        const extras = resolveGenerationSpecExtrasForTarget({
            mode: "video",
            targetNode: videoNode,
            targetNodeId: "vid-1",
            nodes: [prodNode, videoNode],
            connections: conns,
        });
        expect(extras.referenceBindings.map((b) => ({ nodeId: b.nodeId, role: b.role }))).toEqual([
            { nodeId: "prod-1", role: "first-frame" },
            { nodeId: "prod-1", role: "last-frame" },
        ]);

        const ctx = buildNodeGenerationContext("vid-1", [prodNode, videoNode], conns, "平滑过渡展示");
        expect(ctx.firstFrame?.storageKey).toBe("resource:prod-cutout");
        expect(ctx.lastFrame?.storageKey).toBe("resource:prod-detail");
        // 使用 `#` 结构化槽位格式解析首尾帧与角色音色引用
        expect(normalizeFrameSlotRef("prod-1#detail")).toEqual({ nodeId: "prod-1", slotId: "detail" });
        expect(normalizeAudioSlotRef("char-1#character-voice")).toEqual({ nodeId: "char-1", slot: "character-voice" });
    });

    test("P1-29：剪贴板粘贴重映射或清理 audioVoiceBindings 与 directorProject 旧节点引用", () => {
        const charNode = makeCharacterNode("char-src");
        const audioNode: CanvasNodeData = {
            id: "audio-src",
            type: CanvasNodeType.Audio,
            title: "配音节点",
            position: { x: 300, y: 0 },
            width: 340,
            height: 160,
            metadata: {
                audioVoiceBindings: [
                    { characterNodeId: "char-src", audioNodeId: "audio-src" },
                    { characterNodeId: "external-missing", audioNodeId: "audio-src" },
                ],
            },
        };
        const directorNode: CanvasNodeData = {
            id: "dir-src",
            type: CanvasNodeType.Director,
            title: "导演台",
            position: { x: 600, y: 0 },
            width: 360,
            height: 320,
            metadata: {
                directorProject: {
                    backdropNodeId: "char-src",
                    layers: [{ sourceNodeId: "external-missing", opacity: 1 }],
                },
            },
        };
        const payload = buildCanvasClipboard(
            [charNode, audioNode, directorNode],
            [],
            new Set(["char-src", "audio-src", "dir-src"]),
            "tok-1",
        )!;
        const pasted = buildPastedCanvasNodes(payload, { x: 100, y: 100 });
        const pastedChar = pasted.pastedNodes.find((n: CanvasNodeData) => n.type === CanvasNodeType.Character)!;
        const pastedAudio = pasted.pastedNodes.find((n: CanvasNodeData) => n.type === CanvasNodeType.Audio)!;
        const pastedDirector = pasted.pastedNodes.find((n: CanvasNodeData) => n.type === CanvasNodeType.Director)!;

        expect(pastedAudio.metadata?.audioVoiceBindings).toEqual([
            { characterNodeId: pastedChar.id, audioNodeId: pastedAudio.id },
        ]);
        const dirProj = pastedDirector.metadata?.directorProject as { backdropNodeId?: string; layers: Array<{ sourceNodeId?: string }> };
        expect(dirProj.backdropNodeId).toBe(pastedChar.id);
        expect(dirProj.layers[0]?.sourceNodeId).toBeUndefined();
    });

    test("P2-6 / P2-7：搜索文本、Minimap 色阶、分组折叠封面、对比原图与跨组排版 projectCrossGroupEdges 全连通", () => {
        const charNode = makeCharacterNode();
        const prodNode = makeProductNode();
        expect(extractNodeSearchableText(charNode)).toContain("小夏");
        expect(extractNodeSearchableText(prodNode)).toContain("长效保温24小时");
        expect(nodeMinimapRole(CanvasNodeType.Character)).toBe("anchor");
        expect(nodeMinimapRole(CanvasNodeType.Product)).toBe("anchor");
        expect(extractGroupFolderCoverNodes([charNode, prodNode])).toHaveLength(2);

        const derivedImg: CanvasNodeData = {
            id: "derived-1",
            type: CanvasNodeType.Image,
            title: "换装成图",
            position: { x: 400, y: 0 },
            width: 420,
            height: 236,
            metadata: { content: "https://cdn.example/derived.png", storageKey: "resource:derived-1" },
        };
        const upstream = resolveUpstreamCompareNode(
            derivedImg,
            [charNode, derivedImg],
            [{ id: "e-cmp", fromNodeId: "char-1", toNodeId: "derived-1" }],
        );
        expect(upstream?.id).toBe("char-1");
        expect(buildCompareImageItem(upstream!).storageKey).toBe("resource:char-apron");

        // P2-7：跨组边投影使派生节点紧邻源组右侧排布而非落入底部孤立泳道
        const group: CanvasNodeData = {
            id: "grp-1",
            type: CanvasNodeType.Group,
            title: "锚点卡组",
            position: { x: 0, y: 0 },
            width: 400,
            height: 400,
            metadata: {},
        };
        const groupedProd: CanvasNodeData = {
            ...prodNode,
            position: { x: 40, y: 40 },
            metadata: { ...prodNode.metadata, groupId: "grp-1" },
        };
        const shotNode: CanvasNodeData = {
            id: "shot-1",
            type: CanvasNodeType.Image,
            title: "派生分镜",
            position: { x: 0, y: 600 },
            width: 300,
            height: 200,
            metadata: {},
        };
        const laidOut = layoutCanvasAuto(
            [group, groupedProd, shotNode],
            [{ id: "e-cross", fromNodeId: "prod-1", toNodeId: "shot-1" }],
        );
        const groupPos = laidOut.get("grp-1")!;
        const shotPos = laidOut.get("shot-1")!;
        expect(shotPos.x).toBeGreaterThanOrEqual(groupPos.x + group.width);
    });

    test("T5.1：MediaConversion 与有效 ColorGrade 打通素材转换、参考引用、有效输入与右键下载", () => {
        const srcImg: CanvasNodeData = {
            id: "src-img",
            type: CanvasNodeType.Image,
            title: "源图",
            position: { x: 0, y: 0 },
            width: 320,
            height: 240,
            metadata: { storageKey: "resource:src-1", content: "/api/resources/src-1/file", status: "success" },
        };
        const convNode: CanvasNodeData = {
            id: "conv-1",
            type: CanvasNodeType.MediaConversion,
            title: "Canny线稿",
            position: { x: 360, y: 0 },
            width: 340,
            height: 320,
            metadata: {
                storageKey: "resource:conv-1",
                content: "/api/resources/conv-1/file",
                status: "success",
                mediaConversion: { operation: "edge-canny", status: "completed" },
            },
        };
        const gradeNode: CanvasNodeData = {
            id: "grade-1",
            type: CanvasNodeType.ColorGrade,
            title: "电影调色",
            position: { x: 360, y: 360 },
            width: 320,
            height: 340,
            metadata: { colorGrade: { brightness: 112, contrast: 108, saturate: 95, hueRotate: 0 } },
        };
        const conns: CanvasConnection[] = [{ id: "e-cg", fromNodeId: "src-img", toNodeId: "grade-1" }];

        expect(canvasNodeToAsset(convNode, { canvasId: "c1", source: "canvas-manual" })?.kind).toBe("image");
        expect(resolveNodePrimaryResourceKind(convNode)).toBe("image");
        expect(resolveNodePrimaryResourceKind(gradeNode, { allNodes: [srcImg, gradeNode], connections: conns })).toBe("image");
        expect(effectiveInputCandidateFromNode(convNode)?.storageKey).toBe("resource:conv-1");
        expect(effectiveInputCandidateFromNode(gradeNode, { allNodes: [srcImg, gradeNode], connections: conns })?.storageKey).toBe("resource:src-1");

        const refs = buildAllCanvasResourceReferences([convNode, gradeNode], {
            allNodes: [srcImg, convNode, gradeNode],
            connections: conns,
        });
        expect(refs.map((item) => item.nodeId)).toEqual(["conv-1", "grade-1"]);
        expect(refs[1]?.previewUrl).toBe("/api/resources/src-1/file");

        const menuState = deriveCanvasContextMenuState({
            menu: { type: "node", x: 0, y: 0, nodeId: "conv-1" },
            node: convNode,
            nodes: [convNode],
            selectedNodeIds: new Set(["conv-1"]),
        });
        expect(menuState.canSaveAsset).toBe(true);
        expect(menuState.canBatchDownload).toBe(true);
    });

    test("T5.2：buildAssistantCanvasNodeReferences 对多图商品卡与角色卡严格只产出一枚 id===node.id 聚合引用", () => {
        const prodNode = makeProductNode("prod-agg");
        const charNode = makeCharacterNode("char-agg");
        // 画布连线路径展开为多槽位
        const expanded = buildAllCanvasResourceReferences([prodNode]);
        expect(expanded.length).toBe(2);
        // Agent 对话面板聚合引用严格 1 节点 1 项且 id === nodeId === node.id
        const assistantRefs = buildAssistantCanvasNodeReferences([prodNode, charNode]);
        expect(assistantRefs).toHaveLength(2);
        expect(assistantRefs.map((r) => ({ id: r.id, nodeId: r.nodeId }))).toEqual([
            { id: "prod-agg", nodeId: "prod-agg" },
            { id: "char-agg", nodeId: "char-agg" },
        ]);
    });

    test("T5.4：粘贴 Stack 仅按可见顶层容器算包围盒中心偏移，不被远端隐藏成员坐标拉偏", () => {
        const stack: CanvasNodeData = {
            id: "stk-1",
            type: CanvasNodeType.Group,
            title: "堆叠",
            position: { x: 100, y: 100 },
            width: 300,
            height: 200,
            metadata: { groupKind: "stack" },
        };
        const member1: CanvasNodeData = {
            id: "m-1",
            type: CanvasNodeType.Image,
            title: "图1",
            position: { x: 5000, y: 5000 },
            width: 300,
            height: 200,
            metadata: { groupId: "stk-1", stackOrder: 0, storageKey: "resource:m1", content: "/m1" },
        };
        const member2: CanvasNodeData = {
            id: "m-2",
            type: CanvasNodeType.Image,
            title: "图2",
            position: { x: -4000, y: 4000 },
            width: 300,
            height: 200,
            metadata: { groupId: "stk-1", stackOrder: 1, storageKey: "resource:m2", content: "/m2" },
        };
        const clipboard = buildCanvasClipboard([stack, member1, member2], [], new Set(["stk-1"]), "tok-stk");
        expect(clipboard).not.toBeNull();
        const { pastedNodes } = buildPastedCanvasNodes(clipboard!, { x: 600, y: 400 });
        const pastedStack = pastedNodes.find((n) => n.type === CanvasNodeType.Group)!;
        // 堆叠中心应精确落于 (600, 400)，即左上角 (450, 300)
        expect(pastedStack.position).toEqual({ x: 450, y: 300 });
    });
});
