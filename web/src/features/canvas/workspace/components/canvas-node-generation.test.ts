import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "../../../../shared/types/canvas";
import { selectCharacterOutfit } from "../../lib/canvas-anchor-cards";
import { collectCanvasMediaReferenceSets } from "../../lib/canvas-node-asset";
import { metadataFromConfig, readNodeGenerationSpec } from "../../lib/generation-contract";
import { defaultConfig } from "../../../../shared/lib/model-config-pure";
import {
    buildNodeGenerationContext,
    buildNodeGenerationInputs,
    buildPromptWithInputs,
    resolveGenerationSpecExtrasForTarget,
} from "../canvas-generation-context";
import { buildAllCanvasResourceReferences, resolveReferenceSourceNodeId } from "../utils/canvas-resource-references";

function image(id: string): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: `/${id}`, storageKey: `resource:${id}`, composerContent: "" } };
}

test("uploaded image without @ mention sends no self reference", () => {
    const source = image("source");
    const context = buildNodeGenerationContext("source", [source], [], "一只猫");
    assert.deepEqual(context.referenceImages.map((item) => item.id), []);
});

test("@图片1 on a standalone image includes itself", () => {
    const source = image("source");
    const context = buildNodeGenerationContext("source", [source], [], "把 @图片1 改成夜景");
    assert.deepEqual(context.referenceImages.map((item) => item.id), ["source"]);
});

test("incoming logo+person with @图片2 only sends person", () => {
    const nodes = [image("logo"), image("person"), image("source")];
    const connections: CanvasConnection[] = [
        { id: "1", fromNodeId: "logo", toNodeId: "source" },
        { id: "2", fromNodeId: "person", toNodeId: "source" },
    ];
    const context = buildNodeGenerationContext("source", nodes, connections, "参考 @图片2");
    assert.deepEqual(context.referenceImages.map((item) => item.id), ["person"]);
});

test("bare 图片1 is not a mention", () => {
    const source = image("source");
    const context = buildNodeGenerationContext("source", [source], [], "图片1 一只猫");
    assert.deepEqual(context.referenceImages.map((item) => item.id), []);
});

test("unresolved @图片9 throws", () => {
    const source = image("source");
    assert.throws(() => buildNodeGenerationContext("source", [source], [], "参考 @图片9"), /@图片9/);
});

test("实际生成上下文按稳定资源身份去重，并区分首尾帧、蒙版与普通参考", () => {
    const mask: CanvasNodeData = {
        id: "mask",
        type: CanvasNodeType.Image,
        title: "蒙版",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "/mask", storageKey: "resource:mask-node" },
    };
    const duplicate: CanvasNodeData = {
        id: "duplicate",
        type: CanvasNodeType.Image,
        title: "重复源",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "/source-preview", storageKey: "resource:source" },
    };
    const source: CanvasNodeData = {
        ...image("source"),
            metadata: {
                ...image("source").metadata,
                generationSpec: {
                    version: 1,
                    mode: "image",
                    prompt: "按绑定生成",
                    options: {},
                    textInputMode: "prompt-only",
                    referenceBindings: [
                        { id: "frame", nodeId: "logo", mediaType: "image", role: "first-frame", order: 0, resolution: "latest" },
                        { id: "mask", nodeId: "mask", mediaType: "image", role: "mask", order: 1, resolution: "snapshot" },
                        { id: "ref", nodeId: "duplicate", mediaType: "image", role: "reference", order: 2, resolution: "latest" },
                    ],
                },
            },
        };
        const connections: CanvasConnection[] = [
            { id: "1", fromNodeId: "logo", toNodeId: "source" },
            { id: "2", fromNodeId: "mask", toNodeId: "source" },
            { id: "3", fromNodeId: "duplicate", toNodeId: "source" },
        ];
        const context = buildNodeGenerationContext("source", [source, image("logo"), mask, duplicate], connections, "按绑定生成");
        assert.deepEqual(context.referenceImages.map((item) => item.id), ["duplicate"]);
        assert.equal(context.firstFrame?.id, "logo");
        assert.equal(context.lastFrame, null);
        assert.equal(context.mask?.id, "mask");
        assert.equal(context.mask?.role, "mask");
        assert.equal(context.imageCount, 3);
    });

    test("无合同时同资源多连线只消费一次，标签与预览地址不重复计数", () => {
        const target = image("target");
        const duplicate: CanvasNodeData = {
            id: "duplicate",
            type: CanvasNodeType.Image,
            title: "重复源",
            position: { x: 0, y: 0 },
            width: 100,
            height: 100,
            metadata: { content: "/logo-preview.png", storageKey: "resource:logo" },
        };
        const connections: CanvasConnection[] = [
            { id: "1", fromNodeId: "logo", toNodeId: "target" },
            { id: "2", fromNodeId: "duplicate", toNodeId: "target" },
        ];
        const context = buildNodeGenerationContext("target", [image("logo"), duplicate, target], connections, "生成");
        assert.deepEqual(context.referenceImages.map((item) => item.id), ["logo"]);
        assert.equal(context.imageCount, 1);
    });

test("视频文生模式过滤媒体引用，首尾帧模式只保留帧与文本", () => {
    const textNode: CanvasNodeData = { id: "text", type: CanvasNodeType.Text, title: "提示", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: "镜头推进" } };
    const video = (metadata: CanvasNodeData["metadata"]): CanvasNodeData => ({ id: "video", type: CanvasNodeType.Video, title: "视频", position: { x: 0, y: 0 }, width: 100, height: 100, metadata });
    const nodes = [image("start"), image("end"), textNode, video({ videoReferenceMode: "text" })];
    const connections: CanvasConnection[] = [
        { id: "1", fromNodeId: "start", toNodeId: "video" },
        { id: "2", fromNodeId: "end", toNodeId: "video" },
        { id: "3", fromNodeId: "text", toNodeId: "video" },
    ];
    const textMode = buildNodeGenerationContext("video", [nodes[0], nodes[1], textNode, video({ videoReferenceMode: "text" })], connections, "生成");
    assert.deepEqual(textMode.referenceImages, []);
    assert.equal(textMode.textCount, 1);
    assert.match(textMode.prompt, /镜头推进/);
    const frameVideo = video({ videoReferenceMode: "frames", firstFrameNodeId: "start", lastFrameNodeId: "end" });
    const frameMode = buildNodeGenerationContext("video", [nodes[0], nodes[1], textNode, frameVideo], connections, "生成");
    assert.deepEqual(frameMode.referenceImages, []);
    assert.equal(frameMode.firstFrame?.id, "start");
    assert.equal(frameMode.lastFrame?.id, "end");
    assert.equal(frameMode.imageCount, 2);
});

test("角色卡有图输出图文复合锚点、换装切换联动、无图退化为文本、连入音频保留参考音频与文本", () => {
    const baseCharacterCard = {
        name: "林夏",
        role: "女主咖啡师",
        appearance: "齐肩黑发、温柔眉眼",
        consistencyLock: "保持清澈眼神",
        voiceId: "v-1",
        voiceName: "温柔知性女声",
        voiceSampleResourceKey: "resource:voice-linxia",
        selectedOutfitId: "o-apron",
        outfits: [
            { id: "o-apron", label: "咖啡围裙", storageKey: "resource:char-apron", prompt: "浅棕帆布围裙与白衬衫" },
            { id: "o-coat", label: "风衣造型", storageKey: "resource:char-coat", prompt: "卡其色长款风衣" },
        ],
    };
    const charNode: CanvasNodeData = {
        id: "char-1",
        type: CanvasNodeType.Character,
        title: "林夏",
        position: { x: 0, y: 0 },
        width: 280,
        height: 360,
        metadata: { characterCard: baseCharacterCard },
    };
    const targetImg = image("target-img");
    const connections: CanvasConnection[] = [{ id: "e1", fromNodeId: "char-1", toNodeId: "target-img" }];

    // 1. 有图角色卡连入图片节点：同时产出参考图与 pairedText 注入提示词
    const ctx1 = buildNodeGenerationContext("target-img", [charNode, targetImg], connections, "在窗边手冲咖啡");
    assert.deepEqual(ctx1.referenceImages.map((item) => ({ id: item.id, storageKey: item.storageKey })), [
        { id: "char-1", storageKey: "resource:char-apron" },
    ]);
    assert.equal(ctx1.imageCount, 1);
    assert.match(ctx1.prompt, /在窗边手冲咖啡/);
    assert.match(ctx1.prompt, /浅棕帆布围裙与白衬衫/);

    // 2. 切换服装后，激活图与注入提示词同步切换
    const switchedChar: CanvasNodeData = {
        ...charNode,
        metadata: { characterCard: selectCharacterOutfit(baseCharacterCard, "o-coat") },
    };
    const ctx2 = buildNodeGenerationContext("target-img", [switchedChar, targetImg], connections, "站在雨夜街头");
    assert.equal(ctx2.referenceImages[0]?.storageKey, "resource:char-coat");
    assert.match(ctx2.prompt, /卡其色长款风衣/);
    assert.doesNotMatch(ctx2.prompt, /浅棕帆布围裙/);

    // 3. 无图角色卡退化为纯文本输入
    const textOnlyChar: CanvasNodeData = {
        ...charNode,
        metadata: {
            characterCard: {
                name: "林夏",
                appearance: "短发干练",
                selectedOutfitId: "o-draft",
                outfits: [{ id: "o-draft", label: "草稿", prompt: "黑色西装" }],
            },
        },
    };
    const ctxNoImg = buildNodeGenerationContext("target-img", [textOnlyChar, targetImg], connections, "办公室访谈");
    assert.deepEqual(ctxNoImg.referenceImages, []);
    assert.equal(ctxNoImg.textCount, 1);
    assert.match(ctxNoImg.prompt, /短发干练/);

    // 4. 连入音频节点：保留音色参考音频且不丢失角色档案文本
    const audioTarget: CanvasNodeData = {
        id: "audio-1",
        type: CanvasNodeType.Audio,
        title: "配音",
        position: { x: 200, y: 0 },
        width: 340,
        height: 160,
        metadata: {},
    };
    const ctxAudio = buildNodeGenerationContext(
        "audio-1",
        [charNode, audioTarget],
        [{ id: "e-aud", fromNodeId: "char-1", toNodeId: "audio-1" }],
        "欢迎来到午后咖啡馆",
    );
    assert.equal(ctxAudio.referenceAudios.length, 1);
    assert.equal(ctxAudio.referenceAudios[0]?.storageKey, "resource:voice-linxia");
    assert.match(ctxAudio.prompt, /林夏/);

    // 4.5 连入视频节点：对齐影策，同时携带当前造型图与角色绑定的声音样本及声音画像
    const videoTarget: CanvasNodeData = {
        id: "video-1",
        type: CanvasNodeType.Video,
        title: "分镜视频",
        position: { x: 200, y: 0 },
        width: 420,
        height: 236,
        metadata: { videoReferenceMode: "all" },
    };
    const charWithVoiceProfile: CanvasNodeData = {
        ...charNode,
        metadata: {
            characterCard: {
                ...baseCharacterCard,
                voiceLanguage: "普通话",
                voiceAge: "青年",
                voiceTimbre: "清冷克制",
            },
        },
    };
    const ctxVideo = buildNodeGenerationContext(
        "video-1",
        [charWithVoiceProfile, videoTarget],
        [{ id: "e-vid", fromNodeId: "char-1", toNodeId: "video-1" }],
        "林夏推开咖啡馆木门",
    );
    assert.equal(ctxVideo.referenceImages.length, 1);
    assert.equal(ctxVideo.referenceImages[0]?.storageKey, "resource:char-apron");
    assert.equal(ctxVideo.referenceAudios.length, 1);
    assert.equal(ctxVideo.referenceAudios[0]?.storageKey, "resource:voice-linxia");
    assert.match(ctxVideo.prompt, /【角色声音：林夏】/);
    assert.match(ctxVideo.prompt, /音色气质：清冷克制/);

    // 5. P1-28：连入文本节点时，有激活造型图则展开图片供 VLM 看图，并随图注入角色结构化文本档案
    const textTarget: CanvasNodeData = {
        id: "txt-1",
        type: CanvasNodeType.Text,
        title: "脚本",
        position: { x: 200, y: 0 },
        width: 340,
        height: 240,
        metadata: {},
    };
    const ctxText = buildNodeGenerationContext(
        "txt-1",
        [charNode, textTarget],
        [{ id: "e-txt", fromNodeId: "char-1", toNodeId: "txt-1" }],
        "写一段30秒开场白",
    );
    assert.equal(ctxText.referenceImages.length, 1);
    assert.equal(ctxText.referenceImages[0]?.storageKey, "resource:char-apron");
    assert.match(ctxText.prompt, /女主咖啡师/);
});

test("商品卡多图按序展开、超限上限截断兼容、视觉模式严禁泄露 priceNote、文本节点保留 priceNote", () => {
    const prodNode: CanvasNodeData = {
        id: "prod-1",
        type: CanvasNodeType.Product,
        title: "磨砂保温杯",
        position: { x: 0, y: 0 },
        width: 280,
        height: 360,
        metadata: {
            productCard: {
                name: "磨砂保温杯",
                visualAnchor: "雾霾蓝磨砂圆柱杯身，顶部银环",
                verifiedSpecs: "316不锈钢 450ml",
                sellingPoints: ["轻便防漏", "长效保温"],
                avoidClaims: "不得宣称医疗保健",
                activeImageIds: ["cutout", "detail", "side", "front", "pkg", "extra-6"],
                images: [
                    { id: "front", angle: "front", storageKey: "resource:p-front" },
                    { id: "side", angle: "side", storageKey: "resource:p-side" },
                    { id: "detail", angle: "detail", storageKey: "resource:p-detail" },
                    { id: "cutout", angle: "cutout", storageKey: "resource:p-cutout" },
                    { id: "pkg", angle: "packaging", storageKey: "resource:p-pkg" },
                    { id: "extra-6", angle: "scene", storageKey: "resource:p-extra-6" },
                ],
            },
        },
    };
    const videoTarget: CanvasNodeData = {
        id: "vid-1",
        type: CanvasNodeType.Video,
        title: "商品视频",
        position: { x: 300, y: 0 },
        width: 420,
        height: 236,
        metadata: {},
    };
    const videoConns: CanvasConnection[] = [{ id: "e-v", fromNodeId: "prod-1", toNodeId: "vid-1" }];

    // 1. 视觉模式按 activeImageIds 顺序展开且最多 5 张，全部保持真实 nodeId + 结构化 slotId
    const rawInputs = buildNodeGenerationInputs("vid-1", [prodNode, videoTarget], videoConns);
    assert.equal(rawInputs.length, 5);
    assert.deepEqual(
        rawInputs.map((item) => ({ nodeId: item.nodeId, slotId: item.slotId, sourceNodeId: item.sourceNodeId, hasPaired: Boolean(item.pairedText) })),
        [
            { nodeId: "prod-1", slotId: "cutout", sourceNodeId: "prod-1", hasPaired: true },
            { nodeId: "prod-1", slotId: "detail", sourceNodeId: "prod-1", hasPaired: false },
            { nodeId: "prod-1", slotId: "side", sourceNodeId: "prod-1", hasPaired: false },
            { nodeId: "prod-1", slotId: "front", sourceNodeId: "prod-1", hasPaired: false },
            { nodeId: "prod-1", slotId: "pkg", sourceNodeId: "prod-1", hasPaired: false },
        ],
    );
    // 参考栏展开的 5 张图全部保持真实 nodeId + 结构化 slotId，并支持 `#` 槽位格式还原源节点 ID
    const expandedRefs = buildAllCanvasResourceReferences([prodNode]);
    assert.equal(expandedRefs.length, 5);
    assert.equal(expandedRefs[1]?.nodeId, "prod-1");
    assert.equal(expandedRefs[1]?.slotId, "detail");
    assert.equal(expandedRefs[1]?.sourceNodeId, "prod-1");
    assert.equal(resolveReferenceSourceNodeId("prod-1#detail"), "prod-1");
    assert.equal(resolveReferenceSourceNodeId("char-1#character-voice"), "char-1");
    assert.equal(resolveReferenceSourceNodeId("plain-node"), "plain-node");

    const ctxVideo = buildNodeGenerationContext("vid-1", [prodNode, videoTarget], videoConns, "桌上旋转特写");
    assert.deepEqual(
        ctxVideo.referenceImages.map((img) => img.storageKey),
        ["resource:p-cutout", "resource:p-detail", "resource:p-side", "resource:p-front", "resource:p-pkg"],
    );
    assert.equal(ctxVideo.imageCount, 5);
    assert.match(ctxVideo.prompt, /【外观视觉锚点】雾霾蓝磨砂圆柱杯身/);

    // 2. Composer 仅 @图片2（商品卡细节图）时，也能回溯附带该商品卡的 pairedText
    const ctxMentionSecond = buildNodeGenerationContext(
        "vid-1",
        [prodNode, videoTarget],
        videoConns,
        "微距展示 @图片2 的杯盖质感",
    );
    assert.deepEqual(ctxMentionSecond.referenceImages.map((img) => img.storageKey), ["resource:p-detail"]);
    assert.match(ctxMentionSecond.prompt, /【外观视觉锚点】雾霾蓝磨砂圆柱杯身/);

    // 3. 无图商品卡连入图片节点：退化为文本
    const prodNoImg: CanvasNodeData = {
        ...prodNode,
        metadata: {
            productCard: {
                ...prodNode.metadata!.productCard!,
                images: [],
                activeImageIds: [],
            },
        },
    };
    const imgTarget = image("img-t");
    const ctxNoImg = buildNodeGenerationContext(
        "img-t",
        [prodNoImg, imgTarget],
        [{ id: "e-ni", fromNodeId: "prod-1", toNodeId: "img-t" }],
        "白底主图",
    );
    assert.equal(ctxNoImg.referenceImages.length, 0);
    assert.equal(ctxNoImg.textCount, 1);
    assert.match(ctxNoImg.prompt, /雾霾蓝磨砂圆柱杯身/);

    // 4. 连入文本节点：注入商品事实锚点供脚本使用
    const textTarget: CanvasNodeData = {
        id: "txt-script",
        type: CanvasNodeType.Text,
        title: "口播脚本",
        position: { x: 300, y: 0 },
        width: 340,
        height: 240,
        metadata: {},
    };
    const ctxText = buildNodeGenerationContext(
        "txt-script",
        [prodNode, textTarget],
        [{ id: "e-ts", fromNodeId: "prod-1", toNodeId: "txt-script" }],
        "写一段抖音口播脚本",
    );
    // P1-28：文本节点接入有图商品卡时展开全部 5 张激活图供 VLM 读图，并随图注入结构化规格与卖点
    assert.equal(ctxText.referenceImages.length, 5);
    assert.match(ctxText.prompt, /【已核对规格】316不锈钢 450ml/);

    // 5. buildPromptWithInputs 去重拼接 & collectCanvasMediaReferenceSets 嵌套扫描
    assert.equal(buildPromptWithInputs("主体描述", ["锚点A"], ["锚点A", "锚点B"]), "主体描述\n\n锚点A\n\n锚点B");
    const refs = collectCanvasMediaReferenceSets([prodNode]);
    assert.equal(refs.resourceKeys.has("resource:p-cutout"), true);
    assert.equal(refs.resourceKeys.has("resource:p-pkg"), true);
});

test("prompt-only 生成合同严格跳过上游分镜规划普通文本，但完整保留商品卡/角色卡锚点词与多张激活参考图", () => {
    const prodNode: CanvasNodeData = {
        id: "prod-1",
        type: CanvasNodeType.Product,
        title: "磨砂保温杯",
        position: { x: 0, y: 0 },
        width: 280,
        height: 360,
        metadata: {
            productCard: {
                name: "磨砂保温杯",
                visualAnchor: "雾霾蓝磨砂杯身，银色金属杯盖",
                verifiedSpecs: "316不锈钢 450ml",
                sellingPoints: ["6小时长效保温"],
                avoidClaims: "禁止宣称医疗功效",
                activeImageIds: ["front", "detail"],
                images: [
                    { id: "front", angle: "front", storageKey: "resource:prod-front" },
                    { id: "detail", angle: "detail", storageKey: "resource:prod-detail" },
                    { id: "unused", angle: "back", storageKey: "resource:prod-unused" },
                ],
            },
        },
    };
    const charNode: CanvasNodeData = {
        id: "char-1",
        type: CanvasNodeType.Character,
        title: "通勤模特林夏",
        position: { x: 0, y: 400 },
        width: 280,
        height: 360,
        metadata: {
            characterCard: {
                name: "林夏",
                appearance: "齐肩黑发",
                consistencyLock: "保持清透自然妆面",
                selectedOutfitId: "o1",
                outfits: [{ id: "o1", label: "卡其风衣", storageKey: "resource:char-o1" }],
            },
        },
    };
    const storyboardNoteNode: CanvasNodeData = {
        id: "txt-plan-1",
        type: CanvasNodeType.Text,
        title: "第1屏分镜规划",
        position: { x: 0, y: 800 },
        width: 300,
        height: 200,
        metadata: {
            content: "第1屏主视觉\n生成方式：generate_image（参考 prod-1）\n内部排版备注：切勿作为提示词发送",
        },
    };
    const rawPrompt = "晨光窗边亚麻桌面上摆放雾霾蓝磨砂保温杯，模特轻握杯身";
    const agentImageNode: CanvasNodeData = {
        id: "img-shot-1",
        type: CanvasNodeType.Image,
        title: "主图第1屏",
        position: { x: 420, y: 200 },
        width: 400,
        height: 400,
        metadata: {
            prompt: rawPrompt,
            composerContent: rawPrompt,
            status: "error",
            generationSpec: {
                version: 1,
                mode: "image",
                prompt: rawPrompt,
                options: { size: "1:1" },
                textInputMode: "prompt-only",
                referenceBindings: [
                    { id: "prod-1", nodeId: "prod-1", mediaType: "image", role: "reference", order: 0, resolution: "latest" },
                    { id: "char-1", nodeId: "char-1", mediaType: "image", role: "reference", order: 1, resolution: "latest" },
                    { id: "txt-plan-1", nodeId: "txt-plan-1", mediaType: "text", role: "source-text", order: 2, resolution: "latest" },
                ],
            },
        },
    };
    const connections: CanvasConnection[] = [
        { id: "c1", fromNodeId: "prod-1", toNodeId: "img-shot-1", referenceOrder: 0 },
        { id: "c2", fromNodeId: "char-1", toNodeId: "img-shot-1", referenceOrder: 1 },
        { id: "c3", fromNodeId: "txt-plan-1", toNodeId: "img-shot-1", referenceOrder: 2 },
    ];
    const allNodes = [prodNode, charNode, storyboardNoteNode, agentImageNode];

    const ctx = buildNodeGenerationContext("img-shot-1", allNodes, connections, rawPrompt);
    // 1. 商品卡 2 张激活图 + 角色卡 1 张造型图全部完整保留展开
    assert.deepEqual(
        ctx.referenceImages.map((img) => img.storageKey),
        ["resource:prod-front", "resource:prod-detail", "resource:char-o1"],
    );
    // 2. 商品卡与角色卡的动态锁定提示词完整拼入 effectivePrompt
    assert.match(ctx.prompt, /【商品锚点】磨砂保温杯/);
    assert.match(ctx.prompt, /【外观视觉锚点】雾霾蓝磨砂杯身/);
    assert.match(ctx.prompt, /【角色锚点】林夏/);
    // 3. 上游分镜规划普通文本节点严格跳过，绝不渗入生图提示词
    assert.doesNotMatch(ctx.prompt, /生成方式：generate_image/);
    assert.doesNotMatch(ctx.prompt, /内部排版备注/);
    assert.doesNotMatch(ctx.prompt, /【文本1】/);

    // 4. resolveGenerationSpecExtrasForTarget + metadataFromConfig 保持干净 rawPrompt 并完整保留 referenceBindings 与 textInputMode
    const specExtras = resolveGenerationSpecExtrasForTarget({
        mode: "image",
        targetNode: agentImageNode,
        targetNodeId: "img-shot-1",
        nodes: allNodes,
        connections,
        preserveExistingSpec: true,
        rawPrompt,
    });
    assert.equal(specExtras.textInputMode, "prompt-only");
    assert.equal(specExtras.referenceBindings.length, 3);
    const rebuiltMeta = metadataFromConfig(
        "image",
        rawPrompt,
        { ...defaultConfig, model: "gpt-image-1", activeChannelId: "ch-1", imageChannelId: "ch-1", size: "1:1" },
        specExtras,
    );
    assert.equal(rebuiltMeta.prompt, rawPrompt);
    assert.equal(rebuiltMeta.composerContent, rawPrompt);
    const rebuiltSpec = readNodeGenerationSpec({ type: CanvasNodeType.Image, metadata: rebuiltMeta });
    assert.equal(rebuiltSpec?.prompt, rawPrompt);
    assert.equal(rebuiltSpec?.textInputMode, "prompt-only");
    assert.deepEqual(
        rebuiltSpec?.referenceBindings.map((item) => item.nodeId),
        ["prod-1", "char-1", "txt-plan-1"],
    );
});
