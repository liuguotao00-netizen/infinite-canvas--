import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    applyImageLayerPlanningPurpose,
    buildImageLayerDecompositionPrompt,
    buildImageLayerTaskPrompt,
    defaultImageLayerDecompositionModel,
    defaultImageLayerPlannerModel,
    imageLayerDecompositionAvailability,
    imageLayerDecompositionModels,
    imageLayerDecompositionSourceError,
    imageLayerOutputSize,
    imageLayerPlanTargets,
    imageLayerPlannerError,
    imageLayerPlannerModels,
    imageLayerPlanningPrompt,
    imageLayerTargetName,
    MAX_IMAGE_LAYER_REGIONS,
    normalizeImageLayerDecompositionPayload,
    parseImageLayerPlan,
    resolveImageLayerPlanRequests,
    type ImageLayerDecompositionGenerationConfig,
    type ImageLayerPlanLayer,
    type ImageLayerPlanningPurpose,
    type ImageLayerPlanRequest,
    type ImageLayerSize,
    type NormalizedImageLayerDecompositionPayload,
} from "./image-layer-plan";
import {
    buildImageToolsConfig,
    LAYER_DEDICATED_MODEL,
    LAYER_SEEDREAM_MODEL,
    PLAIN_IMAGE_MODEL,
    PLAIN_TEXT_MODEL,
    VISION_TEXT_MODEL,
} from "./image-tools-test-fixture";

function validPlan(overrides: Record<string, unknown> = {}) {
    return {
        canPlan: true,
        layout: "composition",
        coordinateSpace: "normalized1000",
        reasoning: { structure: "分层海报", editingGoal: "分离背景与主体", strategy: "生成透明前景" },
        layers: [
            {
                name: "背景",
                description: "蓝色渐变底板",
                kind: "background",
                generation: { prompt: "移除主体并补全底板", background: "opaque" },
                editUnit: "group",
                removeFromBackground: false,
            },
            {
                name: "主体",
                description: "中央产品",
                kind: "object",
                generation: { prompt: "仅保留产品轮廓", background: "transparent" },
                editUnit: "object",
                removeFromBackground: true,
                bbox: [200, 100, 800, 900],
            },
        ],
        ...overrides,
    };
}

test("识图规划模型必须可用且声明了图片输入能力，默认模型按目录选择", () => {
    const config = buildImageToolsConfig();
    expect(imageLayerPlannerModels(config)).toEqual([VISION_TEXT_MODEL]);
    expect(imageLayerDecompositionModels(config)).toEqual([LAYER_DEDICATED_MODEL, LAYER_SEEDREAM_MODEL, PLAIN_IMAGE_MODEL]);
    expect(defaultImageLayerPlannerModel(config)).toBe(VISION_TEXT_MODEL);
    expect(defaultImageLayerDecompositionModel(config)).toBe(LAYER_DEDICATED_MODEL);
    expect(defaultImageLayerDecompositionModel(config, LAYER_SEEDREAM_MODEL)).toBe(LAYER_SEEDREAM_MODEL);
    expect(imageLayerPlannerError(config, "")).toContain("请选择");
    expect(imageLayerPlannerError(config, PLAIN_TEXT_MODEL)).toContain("未配置识图");
    expect(imageLayerPlannerError(config, LAYER_DEDICATED_MODEL)).toContain("不是可用的文本模型");
    expect(imageLayerPlannerError(config, VISION_TEXT_MODEL)).toBe("");
});

test("[H-D4] 多渠道同名模型校验严格按显式 plannerChannelId / layerChannelId 查找能力", () => {
    const base = buildImageToolsConfig();
    const config = buildImageToolsConfig({
        textChannelId: "ch-a",
        imageChannelId: "ch-a",
        publicChannels: [
            {
                id: "ch-a",
                name: "渠道 A（无识图 / 仅 1:1）",
                models: [VISION_TEXT_MODEL, LAYER_DEDICATED_MODEL],
                modelCosts: [
                    {
                        model: VISION_TEXT_MODEL,
                        capability: "text",
                        capabilityConfig: { text: { references: { maxImages: 0 } } },
                    },
                    {
                        model: LAYER_DEDICATED_MODEL,
                        capability: "image",
                        capabilityConfig: {
                            image: {
                                references: { maxImages: 1 },
                                size: { parameter: "size", values: ["1:1"], default: "1:1", allowCustom: false },
                            },
                        },
                    },
                ],
            },
            {
                id: "ch-b",
                name: "渠道 B（支持识图 / 支持 4:3）",
                models: [VISION_TEXT_MODEL, LAYER_DEDICATED_MODEL],
                modelCosts: [
                    {
                        model: VISION_TEXT_MODEL,
                        capability: "text",
                        capabilityConfig: { text: { references: { maxImages: 4 } } },
                    },
                    {
                        model: LAYER_DEDICATED_MODEL,
                        capability: "image",
                        capabilityConfig: {
                            image: {
                                references: { maxImages: 4 },
                                size: { parameter: "size", values: ["4:3"], default: "4:3", allowCustom: false },
                            },
                        },
                    },
                ],
            },
        ],
    });
    expect(base.publicChannels.length).toBeGreaterThan(0);
    // 不传 channelId 时落到全局 ch-a
    expect(imageLayerPlannerError(config, VISION_TEXT_MODEL)).toContain("未配置识图");
    expect(imageLayerOutputSize(config, LAYER_DEDICATED_MODEL, { width: 1024, height: 768 })).toBe("");
    // 显式传入 ch-b 时按 ch-b 能力通过
    expect(imageLayerPlannerError(config, VISION_TEXT_MODEL, "ch-b")).toBe("");
    expect(imageLayerOutputSize(config, LAYER_DEDICATED_MODEL, { width: 1024, height: 768 }, "ch-b")).toBe("4:3");
});

test("规划提示词声明 JSON 合同、每层独立参数与坐标单位", () => {
    const normalized = imageLayerPlanningPrompt("拆分背景和主体");
    expect(normalized).toContain("每层 generation 必填");
    expect(normalized).toContain("不会收到其他层描述或用户总体要求");
    expect(normalized).toContain('coordinateSpace="normalized1000"');
    const pixels = imageLayerPlanningPrompt("拆分", { width: 1000, height: 500 }, "materials");
    expect(pixels).toContain('imageSize={"width":1000,"height":500}');
    expect(pixels).toContain("无需重画底板");
    const purpose: ImageLayerPlanningPurpose = "recompose";
    expect(imageLayerPlanningPrompt("拆分", undefined, purpose)).toContain("不是原图副本");
});

test("规划解析校验语义层、生成参数、坐标单位与提取策略", () => {
    const parsed = parseImageLayerPlan("```json\n" + JSON.stringify(validPlan()) + "\n```");
    expect(parsed.layers).toHaveLength(2);
    expect(parsed.layout).toBe("composition");
    expect(parsed.reasoning?.strategy).toBe("生成透明前景");
    expect(parsed.layers[1]).toMatchObject({ name: "主体", bbox: [200, 100, 800, 900], removeFromBackground: true, editUnit: "object" });
    const pixelPlan = parseImageLayerPlan(
        JSON.stringify(validPlan({ coordinateSpace: "pixels", imageSize: { width: 1000, height: 500 }, layers: [validPlan().layers[0], { ...validPlan().layers[1], bbox: [100, 100, 400, 400] }] })),
        { width: 1000, height: 500 },
    );
    expect(pixelPlan.layers[1].bbox).toEqual([100, 200, 400, 800]);
    expect(parseImageLayerPlan(JSON.stringify(validPlan({ coordinateSpace: "pixels", imageSize: { width: 500, height: 250 } }))).layers[1]).not.toHaveProperty("bbox");
    expect(parseImageLayerPlan(JSON.stringify(validPlan({ coordinateSpace: "unknown" }))).warnings?.[0]).toContain("区域坐标无效");
    expect(parseImageLayerPlan(JSON.stringify(validPlan({ layout: "bad", reasoning: { structure: 1 } }))).warnings?.join(" ")).toContain("规划依据");
    expect(parseImageLayerPlan(JSON.stringify(validPlan())).layers[0]).not.toHaveProperty("model");
    expect(() => parseImageLayerPlan(JSON.stringify({ canPlan: false, reason: "无法读取图片" }))).toThrow("无法读取图片");
    expect(() => parseImageLayerPlan("我建议分三层")).toThrow("JSON");
    expect(() => parseImageLayerPlan(JSON.stringify(validPlan({ layers: [validPlan().layers[0]] })))).toThrow("2–8");
    expect(() => parseImageLayerPlan(JSON.stringify(validPlan({ layers: Array.from({ length: 9 }, (_, index) => ({ ...validPlan().layers[1], name: `层${index}` })) })))).toThrow("2–8");
    expect(() => parseImageLayerPlan(JSON.stringify(validPlan({ layers: [validPlan().layers[0], { ...validPlan().layers[1], name: "背景" }] })))).toThrow("重复");
    expect(() => parseImageLayerPlan(JSON.stringify(validPlan({ layers: [{ ...validPlan().layers[0], kind: "object" }, validPlan().layers[1]] })))).toThrow("背景底图");
    expect(() => parseImageLayerPlan(JSON.stringify(validPlan({ layers: [validPlan().layers[0], { ...validPlan().layers[1], generation: { prompt: "对象", background: "opaque" } }] })))).toThrow("图层角色冲突");
    expect(() => parseImageLayerPlan(JSON.stringify(validPlan({ layers: [validPlan().layers[0], { ...validPlan().layers[1], removeFromBackground: "true" }] })))).toThrow("移除选项");
});

test("规划解析保留原图提取与冲突坐标提示，不猜测区域", () => {
    const sourceRegion = parseImageLayerPlan(
        JSON.stringify(
            validPlan({
                layers: [
                    validPlan().layers[0],
                    {
                        ...validPlan().layers[1],
                        editUnit: "scene",
                        bbox: [50, 100, 450, 800],
                        extraction: { method: "source-region", shape: "rounded-rect", radiusRatio: 0.1 },
                    },
                ],
            }),
        ),
    );
    expect(sourceRegion.layers[1].extraction).toEqual({
        method: "source-region",
        region: { bbox: [50, 100, 450, 800], shape: "rounded-rect", radiusRatio: 0.1 },
    });
    const missingBbox = parseImageLayerPlan(
        JSON.stringify(validPlan({ layers: [validPlan().layers[0], { ...validPlan().layers[1], bbox: undefined, extraction: { method: "source-region", shape: "rect" } }] })),
    );
    expect(missingBbox.layers[1].extraction).toEqual({ method: "source-region" });
    expect(missingBbox.warnings?.join(" ")).toContain("需要先在原图框选");
    const conflict = parseImageLayerPlan(
        JSON.stringify(validPlan({ layers: [validPlan().layers[0], { ...validPlan().layers[1], extraction: { method: "generate", bbox: [1, 2, 3, 4] } }] })),
    );
    expect(conflict.layers[1]).not.toHaveProperty("bbox");
    expect(conflict.warnings?.join(" ")).toContain("冲突");
    expect(() =>
        parseImageLayerPlan(
            JSON.stringify(validPlan({ layers: [validPlan().layers[0], { ...validPlan().layers[1], extraction: { method: "source-region", shape: "star" } }] })),
        ),
    ).toThrow("形状无效");
});

test("规划目的约束工具选择并保留警告，连续场景裁块不冒充素材", () => {
    const raw = parseImageLayerPlan(
        JSON.stringify(
            validPlan({
                layout: "continuous",
                layers: [
                    validPlan().layers[0],
                    { ...validPlan().layers[1], editUnit: "scene", extraction: { method: "source-region", shape: "rect" }, bbox: [100, 100, 500, 500] },
                ],
            }),
        ),
    );
    expect(() => applyImageLayerPlanningPurpose(raw, "recompose")).toThrow("没有可靠的独立素材");
    const materials = applyImageLayerPlanningPurpose(
        parseImageLayerPlan(
            JSON.stringify(
                validPlan({
                    layers: [
                        { ...validPlan().layers[0], extraction: { method: "generate" } },
                        validPlan().layers[1],
                        { ...validPlan().layers[1], name: "次要对象", bbox: [10, 10, 100, 100] },
                    ],
                }),
            ),
        ),
        "materials",
    );
    expect(materials.layers[0]).toMatchObject({ name: "原图底板", extraction: { method: "source" } });
    expect(materials.layers.slice(1).every((layer: ImageLayerPlanLayer) => layer.removeFromBackground === false)).toBe(true);
    expect(materials.warnings?.join(" ")).toContain("保留原图底板");
    const recompose = applyImageLayerPlanningPurpose(rawPlanForRecompose(), "recompose");
    expect(recompose.layers[0]).toMatchObject({ name: "背景底图", extraction: { method: "generate" } });
    expect(recompose.layers.slice(1).every((layer) => layer.removeFromBackground === true)).toBe(true);
});

function rawPlanForRecompose() {
    return parseImageLayerPlan(
        JSON.stringify(
            validPlan({
                layers: [
                    { ...validPlan().layers[0], extraction: { method: "source" } },
                    { ...validPlan().layers[1], removeFromBackground: false, editUnit: "scene" },
                ],
            }),
        ),
    );
}

test("拆层参数校验提示词、选区、提取策略与数量匹配", () => {
    const normalized: NormalizedImageLayerDecompositionPayload = normalizeImageLayerDecompositionPayload({
        prompt: " 拆分背景和主体 ",
        plannerModel: " vision-text ",
        regions: [[10.4, 20.6, 500, 600]],
        extractions: [{ method: "generate" }, { method: "generate" }],
        removeFromBackground: [false, true],
        generationConfig: { model: " layer-dedicated ", channelId: " ch ", quality: " high " } as Partial<ImageLayerDecompositionGenerationConfig>,
    });
    expect(normalized).toMatchObject({
        prompt: "拆分背景和主体",
        plannerModel: "vision-text",
        regions: [[10, 21, 500, 600]],
        generationConfig: { model: "layer-dedicated", channelId: "ch", quality: "high" },
    });
    expect(() => normalizeImageLayerDecompositionPayload({ prompt: " ", plannerModel: "x" })).toThrow("请填写拆层要求");
    expect(() => normalizeImageLayerDecompositionPayload({ prompt: "x".repeat(8001), plannerModel: "x" })).toThrow("过长");
    expect(() => normalizeImageLayerDecompositionPayload({ prompt: "拆分", plannerModel: " " })).toThrow("识图规划");
    expect(() => normalizeImageLayerDecompositionPayload({ prompt: "拆分", plannerModel: "x", regions: [[0, 0, 1, 1]] })).toThrow("框选区域坐标无效");
    expect(() =>
        normalizeImageLayerDecompositionPayload({
            prompt: "拆分",
            plannerModel: "x",
            regions: Array.from({ length: MAX_IMAGE_LAYER_REGIONS + 1 }, () => [0, 0, 100, 100]),
        }),
    ).toThrow("数量无效");
    expect(() =>
        normalizeImageLayerDecompositionPayload({
            prompt: "拆分",
            plannerModel: "x",
            extractions: [{ method: "generate" }],
            removeFromBackground: [false, true],
        }),
    ).toThrow("数量不一致");
    expect(() => normalizeImageLayerDecompositionPayload({ prompt: "拆分", plannerModel: "x", extractions: [{ method: "source-region" }] })).toThrow("区域缺失");
    expect(() => normalizeImageLayerDecompositionPayload({ prompt: "拆分", plannerModel: "x", extractions: [{ method: "bad" as never }] })).toThrow("提取方式配置无效");
});

test("拆层提示词与任务提示词携带选区坐标和层规划", () => {
    const prompt = buildImageLayerDecompositionPrompt("拆分背景", [[10, 20, 300, 400]]);
    expect(prompt).toContain("自动拆分");
    expect(prompt).toContain("区域1 <bbox>10 20 300 400</bbox>");
    expect(buildImageLayerDecompositionPrompt("拆分背景")).not.toContain("重点处理用户框选的区域");
    expect(() => buildImageLayerDecompositionPrompt(" ")).toThrow("请填写拆层要求");
    const plan = parseImageLayerPlan(JSON.stringify(validPlan()));
    const taskPrompt = buildImageLayerTaskPrompt(plan, "保留阴影");
    expect(taskPrompt).toContain("按以下独立图层规划拆分参考图片");
    expect(taskPrompt).toContain("保留阴影");
    expect(taskPrompt).toContain(JSON.stringify(plan.layers));
    expect(() => buildImageLayerTaskPrompt({ layers: [] })).toThrow("规划为空");
    expect(imageLayerPlanTargets(plan)).toEqual(["背景：蓝色渐变底板", "主体：中央产品，区域 <bbox>200 100 800 900</bbox>"]);
    expect(imageLayerTargetName("主体：中央产品，区域 <bbox>200 100 800 900</bbox>")).toBe("主体");
    expect(imageLayerTargetName("<bbox>1 2 3 4</bbox>")).toBe("图层素材");
});

test("结果层请求按规划解析标题、提取方式、移除策略与本层提示词", () => {
    const plan = parseImageLayerPlan(
        JSON.stringify(
            validPlan({
                layers: [
                    validPlan().layers[0],
                    { ...validPlan().layers[1], extraction: { method: "source-region", shape: "rect" } },
                ],
            }),
        ),
    );
    const requests: ImageLayerPlanRequest[] = resolveImageLayerPlanRequests(plan);
    expect(requests).toHaveLength(2);
    expect(requests[0]).toMatchObject({ title: "背景", removeFromBackground: false, extraction: { method: "generate" } });
    expect(requests[1].title).toBe("主体");
    expect(requests[1].extraction).toMatchObject({ method: "source-region", region: { bbox: [200, 100, 800, 900], shape: "rect" } });
    expect(requests[1].target).toContain("<bbox>200 100 800 900</bbox>");
    expect(requests[1].generation.prompt).toContain("本次仅输出一张独立图层");
    expect(() => resolveImageLayerPlanRequests(plan, { removeFromBackground: [false] })).toThrow("数量不一致");
    expect(() => resolveImageLayerPlanRequests(plan, { extractions: [{ method: "generate" }] })).toThrow("数量不一致");
});

test("输出尺寸尊重源图比例，型号不支持时明确返回空", () => {
    const size: ImageLayerSize = { width: 1000, height: 500 };
    const config = buildImageToolsConfig();
    expect(imageLayerOutputSize(config, LAYER_DEDICATED_MODEL, { width: 1024, height: 1024 })).toBe("1024x1024");
    expect(imageLayerOutputSize(config, LAYER_DEDICATED_MODEL, { width: 731, height: 412 })).toBe("731:412");
    expect(imageLayerOutputSize(config, LAYER_DEDICATED_MODEL)).toBe("");
    expect(imageLayerOutputSize(config, PLAIN_IMAGE_MODEL, size)).toBe("1000:500");
    const fixed = buildImageToolsConfig();
    const channel = fixed.publicChannels[0];
    const dedicatedCost = channel.modelCosts!.find((item) => item.model === LAYER_DEDICATED_MODEL)!;
    dedicatedCost.capabilityConfig = {
        version: 1,
        image: {
            references: { promptMaxChars: 32000, maxImages: 4, maxImageBytes: 1, maskSupported: true },
            size: { parameter: "size", values: ["1024x1024"], default: "1024x1024", allowCustom: false },
            resolution: { supported: false, values: [], default: "auto" },
            quality: { supported: false, values: [], default: "auto" },
            transparentBackground: { supported: false, default: false },
            responseFormat: { supported: false },
            outputFormat: { supported: false },
            maxOutputs: 1,
        },
    };
    expect(imageLayerOutputSize(fixed, LAYER_DEDICATED_MODEL, size)).toBe("");
});

test("图层分解入口校验来源与模型能力，空媒体/锁定/缺模型给出原因", () => {
    const config = buildImageToolsConfig();
    const node: CanvasNodeData = { id: "n", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: "https://cdn.example/a.png" } };
    expect(imageLayerDecompositionAvailability(node, config)).toEqual({ available: true, reason: "" });
    expect(imageLayerDecompositionSourceError({ ...node, type: CanvasNodeType.Video })).toContain("只有图片节点");
    expect(imageLayerDecompositionSourceError({ ...node, metadata: { locked: true, content: "x" } })).toContain("锁定");
    expect(imageLayerDecompositionSourceError({ ...node, metadata: { previewContent: "p" } })).toContain("没有可用原件");
    const noReferenceCost = config.publicChannels[0].modelCosts!.map((item) => {
        if (item.model !== PLAIN_IMAGE_MODEL) return item;
        const capability = item.capabilityConfig as { image?: { references?: Record<string, unknown> } };
        return { ...item, capabilityConfig: { ...item.capabilityConfig, image: { ...capability.image, references: { ...capability.image?.references, maxImages: 0, maskSupported: false } } } };
    });
    const noImage = buildImageToolsConfig({
        imageModels: [PLAIN_IMAGE_MODEL],
        publicChannels: [{ ...config.publicChannels[0], models: [VISION_TEXT_MODEL, PLAIN_IMAGE_MODEL], modelCosts: noReferenceCost.filter((item) => item.model !== LAYER_DEDICATED_MODEL && item.model !== LAYER_SEEDREAM_MODEL) }],
    });
    expect(imageLayerDecompositionAvailability(node, noImage).reason).toContain("图片模型");
    const noPlanner = buildImageToolsConfig({
        textModels: [PLAIN_TEXT_MODEL],
        publicChannels: [{ ...config.publicChannels[0], models: [PLAIN_TEXT_MODEL, LAYER_DEDICATED_MODEL], modelCosts: config.publicChannels[0].modelCosts!.filter((item) => item.model !== VISION_TEXT_MODEL) }],
    });
    expect(imageLayerDecompositionAvailability(node, noPlanner).reason).toContain("文本模型");
});

test("背景修补仅在全部移除对象有原图区域时把修补范围写入本层提示词", () => {
    const parsed = parseImageLayerPlan(
        JSON.stringify({
            canPlan: true,
            layout: "composition",
            layers: [
                { name: "背景", description: "底板", kind: "background", generation: { prompt: "移除对象并补全", background: "opaque" }, editUnit: "group", removeFromBackground: false },
                { name: "主体", description: "中央产品", kind: "object", generation: { prompt: "仅保留主体", background: "transparent" }, editUnit: "object", removeFromBackground: true, bbox: [200, 100, 800, 900], extraction: { method: "source-region", shape: "rect" } },
            ],
        }),
    );
    const requested = resolveImageLayerPlanRequests(parsed);
    expect(requested[0].generation.prompt).toContain("仅修补以下已移除对象占据的背景区域");
    expect(requested[0].generation.prompt).toContain("<bbox>200 100 800 900</bbox>");
    expect(requested[1].generation.prompt).not.toContain("仅修补以下已移除对象");
});
