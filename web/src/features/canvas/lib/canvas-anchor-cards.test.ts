import { describe, expect, test } from "vitest";

import type { CharacterCardRecord, ProductCardRecord } from "@/shared/api/anchor-cards";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas-node";
import {
    PRODUCT_IMAGE_ANGLE_OPTIONS,
    buildAnchorCardSummary,
    characterCardRecordToNodeMetadata,
    compileCharacterCardPrompt,
    compileCharacterVoicePrompt,
    compileProductCardPrompt,
    createCharacterCardFromImageNode,
    createDefaultCharacterCardData,
    createDefaultProductCardData,
    createProductCardFromImageNode,
    extractSelectedAnchorCardsForBrief,
    getAnchorCardActiveImages,
    normalizeCharacterCardData,
    normalizeProductCardData,
    productImageAngleLabel,
    productCardRecordToNodeMetadata,
    selectCharacterOutfit,
    toggleProductActiveImage,
    upsertProductCutoutImage,
} from "./canvas-anchor-cards";
import { collectCanvasMediaReferenceSets, declaredCanvasNodeAssetCategory } from "./canvas-node-asset";

function makeNode(type: CanvasNodeType, metadata: CanvasNodeData["metadata"] = {}, title = "节点"): CanvasNodeData {
    return {
        id: `node-${type}`,
        type,
        title,
        position: { x: 0, y: 0 },
        width: 280,
        height: 360,
        metadata,
    };
}

describe("canvas-anchor-cards 纯域引擎", () => {
    test("比例预设与角度选项单源完整", () => {
        expect(PRODUCT_IMAGE_ANGLE_OPTIONS.map((item) => item.value)).toEqual([
            "cutout",
            "front",
            "side",
            "back",
            "detail",
            "packaging",
            "scene",
        ]);
        expect(productImageAngleLabel("cutout")).toBe("透明主体");
        expect(productImageAngleLabel("packaging")).toBe("包装");
        expect(productImageAngleLabel(undefined)).toBe("正面");
    });

    test("角色卡默认构造、标准化、换装切换与激活图回退", () => {
        const defaultCard = createDefaultCharacterCardData({ name: "林夏" });
        expect(defaultCard.outfits).toHaveLength(1);
        expect(defaultCard.selectedOutfitId).toBe("outfit-default");

        const multi = normalizeCharacterCardData({
            name: "  林夏  ",
            role: "咖啡师女主",
            aliases: ["夏夏", "小林", "夏夏"],
            gender: "女",
            age: "青年（18–29岁）",
            personality: "冷静克制、偶尔自嘲",
            appearance: "黑长直发、左眼角泪痣",
            bodyStyle: "修长清瘦",
            clothing: "简约米白衬衫",
            props: "手冲铜壶",
            consistencyLock: "保持清冷眼神与自然肤质",
            multiViewPrompt: "纯白影棚三视图保持身高头身比一致",
            voiceLanguage: "普通话",
            voiceAge: "青年",
            voiceTimbre: "温柔低沉、语速偏慢",
            voiceName: "林夏原声",
            selectedOutfitId: "missing-id",
            outfits: [
                { id: "o-empty", label: "草稿造型", prompt: "未上传定妆图" },
                { id: "o-casual", label: "日常围裙", storageKey: "resource:char-casual", prompt: "米白帆布围裙与浅蓝衬衫" },
                { id: "o-winter", label: "冬日大衣", previewUrl: "https://cdn.example/winter.png", prompt: "驼色羊毛大衣" },
            ],
        });
        expect(multi.aliases).toEqual(["夏夏", "小林"]);
        // 失效 selectedOutfitId 应优先回退到首套有图服装
        expect(multi.selectedOutfitId).toBe("o-casual");
        const charNode = makeNode(CanvasNodeType.Character, { characterCard: multi }, "林夏");
        expect(getAnchorCardActiveImages(charNode)).toEqual([
            { id: "o-casual", storageKey: "resource:char-casual", label: "日常围裙", isPrimary: true },
        ]);
        const compiledPrompt = compileCharacterCardPrompt(multi);
        expect(compiledPrompt).toContain("日常围裙");
        expect(compiledPrompt).toContain("米白帆布围裙与浅蓝衬衫");
        expect(compiledPrompt).toContain("手冲铜壶");
        expect(compiledPrompt).toContain("纯白影棚三视图");
        expect(compiledPrompt).toContain("夏夏、小林");
        const voicePrompt = compileCharacterVoicePrompt(multi);
        expect(voicePrompt).toContain("【角色声音：林夏】");
        expect(voicePrompt).toContain("语言与口音：普通话");
        expect(voicePrompt).toContain("音色气质：温柔低沉、语速偏慢");

        // 图片 + 音频一键打包转为角色卡
        const imgSrc = makeNode(CanvasNodeType.Image, { storageKey: "resource:img-1", content: "https://cdn.example/a.png" }, "林夏定妆");
        const audSrc = makeNode(CanvasNodeType.Audio, { storageKey: "resource:aud-1", content: "https://cdn.example/v.mp3" }, "林夏试音");
        const packed = createCharacterCardFromImageNode(imgSrc, { audioNode: audSrc, name: "林夏打包版" });
        expect(packed.title).toBe("林夏打包版");
        expect(packed.metadata.characterCard?.outfits[0]?.storageKey).toBe("resource:img-1");
        expect(packed.metadata.characterCard?.voiceSampleResourceKey).toBe("resource:aud-1");
        expect(packed.metadata.characterCard?.voiceName).toBe("林夏试音");

        // 切换到冬日大衣后，激活图与锁定提示词同步变化
        const switched = selectCharacterOutfit(multi, "o-winter");
        expect(switched.selectedOutfitId).toBe("o-winter");
        const switchedNode = makeNode(CanvasNodeType.Character, { characterCard: switched }, "林夏");
        expect(getAnchorCardActiveImages(switchedNode)).toEqual([
            { id: "o-winter", previewUrl: "https://cdn.example/winter.png", label: "冬日大衣", isPrimary: true },
        ]);
        expect(compileCharacterCardPrompt(switched)).toContain("驼色羊毛大衣");

        // 切换到无图草稿造型时，getAnchorCardActiveImages 自动回退首套有图服装
        const fallback = selectCharacterOutfit(multi, "o-empty");
        expect(getAnchorCardActiveImages(makeNode(CanvasNodeType.Character, { characterCard: fallback }))).toEqual([
            { id: "o-casual", storageKey: "resource:char-casual", label: "日常围裙", isPrimary: true },
        ]);
    });

    test("商品卡多图切换、透明主体置顶与结构化提示词编译", () => {
        const base = createDefaultProductCardData({
            name: "极简磨砂保温杯",
            visualAnchor: "哑光雾霾蓝杯身，顶部银色防滑提环，正面居中细白印字 Logo",
            verifiedSpecs: "316 不锈钢内胆，容量 450ml",
            sellingPoints: ["轻盈便携", "单手弹盖", "防漏硅胶圈", "长效保温", "宽口易洗", "超出第6条不进主视觉"],
            avoidClaims: "严禁宣称医疗保健或纳米杀菌",
            activeImageIds: ["img-side", "img-front"],
            images: [
                { id: "img-front", angle: "front", storageKey: "resource:p-front" },
                { id: "img-side", angle: "side", storageKey: "resource:p-side" },
                { id: "img-detail", angle: "detail", storageKey: "resource:p-detail" },
            ],
        });

        // 严格按 activeImageIds 顺序输出且首位 isPrimary=true
        const activeBefore = getAnchorCardActiveImages(makeNode(CanvasNodeType.Product, { productCard: base }));
        expect(activeBefore.map((item) => ({ id: item.id, isPrimary: item.isPrimary }))).toEqual([
            { id: "img-side", isPrimary: true },
            { id: "img-front", isPrimary: false },
        ]);

        // 取消全部勾选后，回退首张有图
        const cleared = toggleProductActiveImage(toggleProductActiveImage(base, "img-side"), "img-front");
        expect(cleared.activeImageIds).toEqual([]);
        expect(getAnchorCardActiveImages(makeNode(CanvasNodeType.Product, { productCard: cleared }))).toEqual([
            { id: "img-front", angle: "front", label: "正面", storageKey: "resource:p-front", isPrimary: true },
        ]);

        // 写入 cutout 透明主体后自动置顶图片列表与激活列表首位
        const withCutout = upsertProductCutoutImage(base, {
            id: "img-cutout",
            storageKey: "resource:p-cutout",
            previewUrl: "https://cdn.example/cutout.png",
        });
        expect(withCutout.images[0]).toMatchObject({ id: "img-cutout", angle: "cutout", label: "透明主体" });
        expect(withCutout.activeImageIds[0]).toBe("img-cutout");

        // 默认视觉编译包含外观视觉锚点与全部卖点（不截断条数）
        const visualPrompt = compileProductCardPrompt(withCutout);
        expect(visualPrompt).toContain("【外观视觉锚点】");
        expect(visualPrompt).toContain("宽口易洗");
        expect(visualPrompt).toContain("超出第6条不进主视觉");

        const summary = buildAnchorCardSummary(withCutout);
        expect(summary).toContain("极简磨砂保温杯");
    });

    test("卡库记录转换与图片节点一键转为角色卡/商品卡零重复上传", () => {
        const charRecord: CharacterCardRecord = {
            id: "cc-1",
            userId: "u-1",
            name: "主播阿宁",
            role: "数码测评师",
            coverResourceKey: "resource:cc-cover",
            selectedOutfitId: "o-1",
            voiceId: "voice-1",
            definition: {
                name: "主播阿宁",
                role: "数码测评师",
                selectedOutfitId: "o-1",
                outfits: [{ id: "o-1", label: "卫衣造型", storageKey: "resource:cc-cover" }],
            },
            revision: 3,
            createdAt: "2026-12-29T00:00:00Z",
            updatedAt: "2026-12-29T00:00:00Z",
        };
        const charMeta = characterCardRecordToNodeMetadata(charRecord);
        expect(charMeta).toMatchObject({
            sourceCardId: "cc-1",
            sourceCardRevision: 3,
            cardSyncPolicy: "pinned",
        });
        expect(charMeta.content).toContain("主播阿宁");

        const prodRecord: ProductCardRecord = {
            id: "pc-1",
            userId: "u-1",
            name: "蓝牙降噪耳机",
            coverResourceKey: "resource:pc-cover",
            definition: {
                name: "蓝牙降噪耳机",
                sellingPoints: ["主动降噪"],
                activeImageIds: ["i-1"],
                images: [{ id: "i-1", angle: "front", storageKey: "resource:pc-cover" }],
            },
            revision: 2,
            createdAt: "2026-12-29T00:00:00Z",
            updatedAt: "2026-12-29T00:00:00Z",
        };
        const prodMeta = productCardRecordToNodeMetadata(prodRecord);
        expect(prodMeta).toMatchObject({
            sourceCardId: "pc-1",
            sourceCardRevision: 2,
            cardSyncPolicy: "pinned",
        });
        expect(prodMeta.content).toContain("蓝牙降噪耳机");

        const sourceImageNode: CanvasNodeData = {
            id: "img-src",
            type: CanvasNodeType.Image,
            title: "抹茶拿铁主图",
            position: { x: 10, y: 20 },
            width: 420,
            height: 236,
            metadata: {
                storageKey: "resource:shared-img-key",
                content: "https://cdn.example/shared.png",
            },
        };
        const convertedChar = createCharacterCardFromImageNode(sourceImageNode);
        expect(convertedChar.title).toBe("抹茶拿铁主图");
        expect(convertedChar.metadata.characterCard?.outfits[0]).toMatchObject({
            storageKey: "resource:shared-img-key",
            previewUrl: "https://cdn.example/shared.png",
        });

        const convertedProd = createProductCardFromImageNode(sourceImageNode);
        expect(convertedProd.title).toBe("抹茶拿铁主图");
        expect(convertedProd.metadata.productCard?.images[0]).toMatchObject({
            angle: "front",
            storageKey: "resource:shared-img-key",
            previewUrl: "https://cdn.example/shared.png",
        });
    });

    test("collectCanvasMediaReferenceSets 完整扫描角色卡与商品卡嵌套 storageKey 与 resource: previewUrl", () => {
        const charNode = makeNode(CanvasNodeType.Character, {
            characterCard: {
                name: "模特A",
                voiceSampleResourceKey: "resource:voice-sample-1",
                outfits: [
                    { id: "o1", label: "造型1", storageKey: "resource:outfit-key-1" },
                    { id: "o2", label: "造型2", previewUrl: "resource:outfit-preview-2" },
                    { id: "o3", label: "造型3", previewUrl: "https://cdn.example/external.png" },
                ],
            },
        });
        const prodNode = makeNode(CanvasNodeType.Product, {
            productCard: normalizeProductCardData({
                name: "香薰蜡烛",
                images: [
                    { id: "p1", angle: "cutout", storageKey: "resource:prod-cutout-1" },
                    { id: "p2", angle: "detail", previewUrl: "resource:prod-detail-2" },
                ],
            }),
        });

        const { resourceKeys } = collectCanvasMediaReferenceSets([charNode, prodNode]);
        expect(resourceKeys).toEqual(
            new Set([
                "resource:voice-sample-1",
                "resource:outfit-key-1",
                "resource:outfit-preview-2",
                "resource:prod-cutout-1",
                "resource:prod-detail-2",
            ]),
        );
        expect(declaredCanvasNodeAssetCategory(charNode)).toBe("character");
        expect(declaredCanvasNodeAssetCategory(prodNode)).toBe("product");
    });

    test("extractSelectedAnchorCardsForBrief 将多图商品卡、纯文本草稿商品卡与角色卡聚合为独立结构化主体", () => {
        const multiImgProd: CanvasNodeData = {
            ...makeNode(CanvasNodeType.Product, {
                productCard: {
                    name: "便携意式咖啡机",
                    visualAnchor: "哑光黑机身配金色刻度环",
                    verifiedSpecs: "20Bar萃取 · 180ml水箱",
                    sellingPoints: ["无线便携", "冷热双萃"],
                    avoidClaims: "勿宣称全自动研磨",
                    activeImageIds: ["front", "detail", "scene"],
                    images: [
                        { id: "front", angle: "front", storageKey: "resource:c-1", previewUrl: "https://cdn.example/c1.png" },
                        { id: "detail", angle: "detail", storageKey: "resource:c-2", previewUrl: "https://cdn.example/c2.png" },
                        { id: "scene", angle: "scene", storageKey: "resource:c-3", previewUrl: "https://cdn.example/c3.png" },
                    ],
                },
            }),
            id: "prod-coffee",
        };
        const textDraftProd: CanvasNodeData = {
            ...makeNode(CanvasNodeType.Product, {
                productCard: {
                    name: "冷萃冻干粉（草稿）",
                    sellingPoints: ["3秒即溶"],
                    activeImageIds: [],
                    images: [],
                },
            }),
            id: "prod-draft",
        };
        const charModel: CanvasNodeData = {
            ...makeNode(CanvasNodeType.Character, {
                characterCard: {
                    name: "咖啡师阿杰",
                    role: "主理人模特",
                    appearance: "微卷短发，工装穿搭",
                    selectedOutfitId: "o-apron",
                    outfits: [{ id: "o-apron", label: "皮质围裙", storageKey: "resource:char-ajie" }],
                },
            }),
            id: "char-ajie",
        };

        const extracted = extractSelectedAnchorCardsForBrief(
            [multiImgProd, textDraftProd, charModel],
            new Set(["prod-coffee", "prod-draft", "char-ajie"]),
        );
        expect(extracted.productCards).toEqual([
            {
                nodeId: "prod-coffee",
                name: "便携意式咖啡机",
                activeImageCount: 3,
                storageKey: "resource:c-1",
                previewUrl: "https://cdn.example/c1.png",
                visualAnchor: "哑光黑机身配金色刻度环",
                verifiedSpecs: "20Bar萃取 · 180ml水箱",
                sellingPoints: ["无线便携", "冷热双萃"],
                avoidClaims: "勿宣称全自动研磨",
            },
            {
                nodeId: "prod-draft",
                name: "冷萃冻干粉（草稿）",
                activeImageCount: 0,
                sellingPoints: ["3秒即溶"],
            },
        ]);
        expect(extracted.characterCards).toEqual([
            {
                nodeId: "char-ajie",
                name: "咖啡师阿杰",
                activeImageCount: 1,
                storageKey: "resource:char-ajie",
                role: "主理人模特",
                outfitLabel: "皮质围裙",
                appearance: "微卷短发，工装穿搭",
            },
        ]);
    });
});
