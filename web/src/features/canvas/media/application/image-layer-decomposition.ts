import type { AssetGenerationInfo } from "@/shared/lib/asset-generation";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { imageExecutionCapabilities } from "@/features/canvas/lib/model-capability-resolution";
import {
    applyImageLayerPlanningPurpose,
    buildImageLayerDecompositionPrompt,
    buildImageLayerTaskPrompt,
    defaultImageLayerBackgroundRemovalModel,
    imageLayerDecompositionSourceError,
    imageLayerOutputSize,
    imageLayerPlannerError,
    normalizeImageLayerDecompositionPayload,
    parseImageLayerPlan,
    resolveImageLayerPlanRequests,
    type ImageLayerDecompositionPayload,
    type ImageLayerPlanRequest,
    type NormalizedImageLayerDecompositionPayload,
} from "../domain/image-layer-plan";
import {
    buildImageLayerResultGroup,
    imageLayerDecompositionSourceIdentity,
    type ImageLayerResultEntry,
    type ImageLayerResultImage,
} from "../domain/image-layer-result";
import {
    imageLayerLayeredGenerationConfig,
    imageLayerLayeredGenerationError,
    imageLayerModelStrategy,
    imageLayerRemovalPrompt,
    layerDecompositionConfig,
} from "../domain/image-layer-strategy";
import type { CanvasImageLayerTaskStage } from "../domain/image-layer-task";

export type ImageLayerTaskProgress = { stage?: CanvasImageLayerTaskStage; percent?: number; detail?: string };
type ImageLayerTaskStatus = "succeeded" | "failed" | "stopped";

type ImageLayerTaskOutput = {
    outputIndex?: number;
    mediaType?: string;
    providerArtifactRef?: string;
    storageKey?: string;
    url?: string;
    mimeType?: string;
    bytes?: number;
    width?: number;
    height?: number;
};

export type ImageLayerTaskRawResult = {
    status: ImageLayerTaskStatus;
    taskId?: string;
    resultJson?: string;
    outputs?: ImageLayerTaskOutput[];
    generation?: AssetGenerationInfo;
    detail?: string;
};

export type ImageLayerMaterializedImage = ImageLayerResultImage;

export type ImageLayerPlanInput = {
    source: CanvasNodeData;
    config: AiConfig;
    plannerModel: string;
    plannerChannelId?: string;
    prompt: string;
    canvas: { width: number; height: number };
    clientTaskId?: string;
    signal: AbortSignal;
    onTaskCreated?: (taskId: string) => void;
};

export type ImageLayerSubmitInput = {
    source: CanvasNodeData;
    /** 去背景后处理等后续步骤使用的上游已生成图层引用；缺省使用原图。 */
    reference?: { url: string; storageKey?: string; mimeType?: string; title?: string };
    config: AiConfig;
    prompt: string;
    taskPrompt: string;
    layerCount: number;
    canvas: { width: number; height: number };
    plannerModel: string;
    /** 稳定幂等客户端任务 ID，由底层任务 API 持久化映射为唯一幂等键，防刷新/连点重发。 */
    clientTaskId: string;
    signal: AbortSignal;
    onProgress?: (progress: ImageLayerTaskProgress) => void;
    onTaskCreated?: (taskId: string) => void;
};

export type ImageLayerMaterializeInput = {
    taskId?: string;
    resultJson?: string;
    prompt: string;
    outputs?: ImageLayerTaskOutput[];
    generation?: AssetGenerationInfo;
    signal: AbortSignal;
};

export type ImageLayerLocalMaterializeInput = {
    source: CanvasNodeData;
    extraction: NonNullable<ImageLayerPlanRequest["extraction"]>;
    canvas: { width: number; height: number };
    signal: AbortSignal;
};

/**
 * 图层分解端口（极简两阶段直达）：
 * - plan 提交普通 canvas_text 识图规划任务，返回原始规划文本由领域层解析；
 * - submitTask 携带稳定幂等 clientTaskId 直接提交普通 canvas_image 任务；
 * - materialize 注入资产物化端口，把任务结果转成可写入画布的图层资源；
 * - materializeLocal 注入前端零成本原像素提取端口（source / source-region 不产生模型请求或费用）；
 * - commitDerived 通过唯一文档事务原子写入根节点、子层与连边。
 */
export type ImageLayerDecompositionPorts = {
    readCurrentNode(nodeId: string): CanvasNodeData | undefined;
    inspectSource(source: CanvasNodeData, signal: AbortSignal): Promise<{ width: number; height: number }>;
    plan(input: ImageLayerPlanInput): Promise<{ text: string; taskId?: string; model?: string }>;
    submitTask(input: ImageLayerSubmitInput): Promise<ImageLayerTaskRawResult>;
    materialize(input: ImageLayerMaterializeInput): Promise<ImageLayerMaterializedImage[]>;
    materializeLocal(input: ImageLayerLocalMaterializeInput): Promise<ImageLayerMaterializedImage>;
    commitDerived(source: CanvasNodeData, children: CanvasNodeData[], edges: Array<{ fromId: string; toId: string }>): boolean;
    newTaskId(): string;
};

type ImageLayerDecompositionRunOptions = {
    signal: AbortSignal;
    onProgress?: (progress: ImageLayerTaskProgress) => void;
    onPlanningTaskCreated?: (taskId: string) => void;
    onTaskCreated?: (taskId: string) => void;
    onNodeCreated?: (rootId: string) => void;
};

function isAbortError(error: unknown, signal: AbortSignal) {
    return (
        signal.aborted
        || (error instanceof Error && error.name === "AbortError")
        || (typeof DOMException !== "undefined" && error instanceof DOMException && error.name === "AbortError")
    );
}

function errorMessage(error: unknown, fallback: string) {
    return error instanceof Error && error.message ? error.message : fallback;
}

/** 通用参考图模型缺少透明背景输出时，解析可用于去背景的图片模型配置。 */
function resolveBackgroundRemovalConfig(
    config: AiConfig,
    selectedModel: string,
    normalized: NormalizedImageLayerDecompositionPayload,
    requests: readonly ImageLayerPlanRequest[],
    outputSize: string,
): AiConfig | undefined {
    const needsTransparent = requests.some((request) => request.extraction.method === "generate" && request.generation.background === "transparent");
    if (!needsTransparent) return undefined;
    const channelId = normalized.generationConfig.channelId;
    const capabilities = imageExecutionCapabilities(config, selectedModel, channelId);
    if (!capabilities.available || capabilities.supportsTransparentOutput) return undefined;
    const removalModel = normalized.backgroundRemovalModel?.trim() || defaultImageLayerBackgroundRemovalModel(config, selectedModel);
    if (!removalModel) {
        throw new Error("所选图片模型不支持透明背景输出，请更换支持透明输出的模型");
    }
    const removalConfig = imageLayerLayeredGenerationConfig(config, removalModel, {
        ...(outputSize ? { size: outputSize } : {}),
        ...(normalized.generationConfig.quality ? { quality: normalized.generationConfig.quality } : {}),
    });
    const removalCapabilities = imageExecutionCapabilities(config, removalModel, removalConfig.imageChannelId || removalConfig.activeChannelId);
    if (!removalCapabilities.available || !removalCapabilities.acceptsReferenceImages || !removalCapabilities.supportsTransparentOutput) {
        throw new Error("所选图片模型不支持透明背景输出，请更换支持透明输出的模型");
    }
    return { ...removalConfig, transparentBackground: "true" };
}

/**
 * 图层分解应用服务（对齐影策极简一键直达）：
 * - 阶段一：提交普通 canvas_text 识图规划任务，解析规划层与提取方式；
 * - 阶段二：自动分流执行：
 *   1) 原生拆层模型：提交单个普通 canvas_image 任务（走 image_usage 多退少补）；
 *   2) 通用参考图模型：source / source-region 在前端零成本裁切，generate 携带稳定幂等 clientTaskId 提交普通 canvas_image 任务；
 * - 阶段三：验收结果并一次原子写入画布图层组，支持单次撤销；并发与源图变化全程校验。
 */
export function createImageLayerDecompositionService(ports: ImageLayerDecompositionPorts) {
    const inFlight = new Map<string, symbol>();

    async function run(
        source: CanvasNodeData,
        payload: ImageLayerDecompositionPayload,
        config: AiConfig,
        options: ImageLayerDecompositionRunOptions,
    ) {
        options.signal.throwIfAborted();
        const normalized = normalizeImageLayerDecompositionPayload(payload);
        const instructions = buildImageLayerDecompositionPrompt(normalized.prompt, normalized.regions);
        const sourceKey = imageLayerDecompositionSourceIdentity(source.metadata);
        const report = (progress: ImageLayerTaskProgress) => {
            if (options.signal.aborted) return;
            options.onProgress?.(progress);
        };

        const assertLiveSource = () => {
            const live = ports.readCurrentNode(source.id);
            if (!live) throw new Error("原图已删除，无法写入图层结果");
            const error = imageLayerDecompositionSourceError(live);
            if (error) throw new Error(error);
            if (imageLayerDecompositionSourceIdentity(live.metadata) !== sourceKey) throw new Error("原图已变化，请重新打开图层拆分");
            return live;
        };

        const initial = assertLiveSource();
        const plannerError = imageLayerPlannerError(config, normalized.plannerModel, normalized.plannerChannelId);
        if (plannerError) throw new Error(plannerError);
        const selectedModel = normalized.generationConfig.model || normalized.generationConfig.imageModel || "";
        if (!selectedModel) throw new Error("请选择支持图层拆分的图片模型");
        const selectedLayerChannelId = normalized.layerChannelId || normalized.generationConfig.channelId;
        const strategy = imageLayerModelStrategy(config, selectedModel, selectedLayerChannelId);
        if (!strategy) throw new Error("请选择支持图层拆分的图片模型");
        if (inFlight.has(initial.id)) throw new Error("已有图层拆分任务正在执行，请等待完成或取消");

        const token = Symbol(initial.id);
        inFlight.set(initial.id, token);
        try {
            const inspected = await ports.inspectSource(initial, options.signal);
            options.signal.throwIfAborted();
            if (!Number.isSafeInteger(inspected.width) || !Number.isSafeInteger(inspected.height) || inspected.width <= 0 || inspected.height <= 0) {
                throw new Error("无法读取源图尺寸，请重新打开图片");
            }
            const canvas = { width: inspected.width, height: inspected.height };
            const baseConfig = strategy === "native"
                ? layerDecompositionConfig(config, selectedModel, {
                    channelId: selectedLayerChannelId,
                    quality: normalized.generationConfig.quality,
                })
                : imageLayerLayeredGenerationConfig(config, selectedModel, {
                    channelId: selectedLayerChannelId,
                    quality: normalized.generationConfig.quality,
                });
            const outputSize = imageLayerOutputSize(baseConfig, selectedModel, canvas, selectedLayerChannelId);
            if (!outputSize) throw new Error("所选模型没有支持原图比例的尺寸，请更换模型或重新打开图片");

            const rootId = ports.newTaskId();
            report({ stage: "planning", percent: 10, detail: "正在分析图片结构..." });
            assertLiveSource();

            const planning = await ports.plan({
                source: initial,
                config,
                plannerModel: normalized.plannerModel,
                ...(normalized.plannerChannelId ? { plannerChannelId: normalized.plannerChannelId } : {}),
                prompt: instructions,
                canvas,
                clientTaskId: `layer-plan-${rootId}`,
                signal: options.signal,
                onTaskCreated: options.onPlanningTaskCreated,
            });
            options.signal.throwIfAborted();
            assertLiveSource();

            const parsedPlan = applyImageLayerPlanningPurpose(parseImageLayerPlan(planning.text, canvas), "recompose");
            const requests = resolveImageLayerPlanRequests(parsedPlan, normalized);
            const planningTaskId = planning.taskId;
            const planningModel = planning.model?.trim() || normalized.plannerModel;
            const planningKey = planningTaskId?.trim() || rootId;
            const taskPrompt = buildImageLayerTaskPrompt(parsedPlan, instructions);
            const generationConfig = strategy === "native"
                ? layerDecompositionConfig(config, selectedModel, {
                    channelId: selectedLayerChannelId,
                    size: outputSize,
                    quality: normalized.generationConfig.quality,
                    maxImages: requests.length,
                })
                : imageLayerLayeredGenerationConfig(config, selectedModel, {
                    channelId: selectedLayerChannelId,
                    size: outputSize,
                    quality: normalized.generationConfig.quality,
                });

            let entries: ImageLayerResultEntry[] = [];
            let resultTaskId: string | undefined;

            if (strategy === "native") {
                report({ stage: "extract", percent: 35, detail: "正在拆分图层..." });
                const result = await ports.submitTask({
                    source: initial,
                    config: generationConfig,
                    prompt: instructions,
                    taskPrompt,
                    layerCount: requests.length,
                    canvas,
                    plannerModel: planningModel,
                    clientTaskId: `layer-native-${planningKey}`,
                    signal: options.signal,
                    onProgress: report,
                    onTaskCreated: options.onTaskCreated,
                });
                options.signal.throwIfAborted();
                if (result.status === "stopped") throw new DOMException(result.detail || "图层拆分已取消", "AbortError");
                if (result.status === "failed") throw new Error(result.detail || "图层拆分失败");
                report({ stage: "extract", percent: 90, detail: "正在验收图层结果..." });
                const images = await ports.materialize({
                    taskId: result.taskId,
                    resultJson: result.resultJson,
                    prompt: taskPrompt,
                    outputs: result.outputs,
                    generation: result.generation,
                    signal: options.signal,
                });
                options.signal.throwIfAborted();
                if (!images.length) throw new Error("图层拆分任务没有返回图片");
                resultTaskId = result.taskId;
                entries = images.map((image, index) => ({
                    index,
                    target: requests[index]?.target,
                    status: "success" as const,
                    image,
                    ...(result.taskId ? { taskId: result.taskId } : {}),
                }));
            } else {
                const generateRequests = requests.filter((request) => request.extraction.method === "generate");
                const removalConfig = generateRequests.length
                    ? resolveBackgroundRemovalConfig(config, selectedModel, normalized, requests, outputSize)
                    : undefined;
                if (generateRequests.length) {
                    const needsTransparent = generateRequests.some((request) => request.generation.background === "transparent");
                    const layeredError = imageLayerLayeredGenerationError(config, selectedModel, normalized.generationConfig.channelId, {
                        requiresTransparentOutput: needsTransparent && !removalConfig,
                    });
                    if (layeredError) throw new Error(layeredError);
                }

                for (let index = 0; index < requests.length; index++) {
                    options.signal.throwIfAborted();
                    assertLiveSource();
                    const request = requests[index];
                    report({
                        stage: "extract",
                        percent: 30 + Math.floor((index / requests.length) * 55),
                        detail: `正在处理第 ${index + 1}/${requests.length} 层...`,
                    });

                    // source / source-region 在前端零成本原像素提取，不产生任何模型调用或费用。
                    if (request.extraction.method !== "generate") {
                        try {
                            const image = await ports.materializeLocal({
                                source: initial,
                                extraction: request.extraction,
                                canvas,
                                signal: options.signal,
                            });
                            options.signal.throwIfAborted();
                            entries.push({ index, target: request.target, status: "success", image });
                        } catch (error) {
                            if (isAbortError(error, options.signal)) throw error;
                            entries.push({ index, target: request.target, status: "error", error: errorMessage(error, "本地图层提取失败") });
                        }
                        continue;
                    }

                    const needsRemoval = Boolean(removalConfig && request.generation.background === "transparent");
                    const layerConfig: AiConfig = {
                        ...generationConfig,
                        transparentBackground: !needsRemoval && request.generation.background === "transparent" ? "true" : "false",
                    };

                    try {
                        const result = await ports.submitTask({
                            source: initial,
                            config: layerConfig,
                            prompt: instructions,
                            taskPrompt: request.generation.prompt,
                            layerCount: 1,
                            canvas,
                            plannerModel: planningModel,
                            clientTaskId: `layer-gen-${planningKey}-${index}`,
                            signal: options.signal,
                            onProgress: report,
                            onTaskCreated: options.onTaskCreated,
                        });
                        options.signal.throwIfAborted();
                        if (result.status === "stopped") throw new DOMException(result.detail || "图层拆分已取消", "AbortError");
                        if (result.status === "failed") {
                            entries.push({ index, target: request.target, status: "error", error: result.detail || "图层生成失败", ...(result.taskId ? { taskId: result.taskId } : {}) });
                            continue;
                        }
                        const images = await ports.materialize({
                            taskId: result.taskId,
                            resultJson: result.resultJson,
                            prompt: request.generation.prompt,
                            outputs: result.outputs,
                            generation: result.generation,
                            signal: options.signal,
                        });
                        options.signal.throwIfAborted();
                        if (!images.length) {
                            entries.push({ index, target: request.target, status: "error", error: "图层生成任务没有返回图片", ...(result.taskId ? { taskId: result.taskId } : {}) });
                            continue;
                        }
                        const foreground = images[0];
                        if (!needsRemoval || !removalConfig) {
                            entries.push({ index, target: request.target, status: "success", image: foreground, ...(result.taskId ? { taskId: result.taskId } : {}) });
                            continue;
                        }

                        // 需要透明背景但生成模型不支持直出时，自动追加去背景任务，失败保留已生成前景图。
                        const removalPrompt = imageLayerRemovalPrompt(request.target);
                        const removalResult = await ports.submitTask({
                            source: initial,
                            reference: {
                                url: foreground.url,
                                ...(foreground.storageKey ? { storageKey: foreground.storageKey } : {}),
                                ...(foreground.mimeType ? { mimeType: foreground.mimeType } : {}),
                                title: `${request.title} 前景`,
                            },
                            config: removalConfig,
                            prompt: instructions,
                            taskPrompt: removalPrompt,
                            layerCount: 1,
                            canvas,
                            plannerModel: planningModel,
                            clientTaskId: `layer-rmbg-${planningKey}-${index}`,
                            signal: options.signal,
                            onProgress: report,
                            onTaskCreated: options.onTaskCreated,
                        });
                        options.signal.throwIfAborted();
                        if (removalResult.status === "stopped") throw new DOMException(removalResult.detail || "图层拆分已取消", "AbortError");
                        if (removalResult.status === "failed") {
                            entries.push({
                                index,
                                target: request.target,
                                status: "error",
                                error: removalResult.detail || "图层去背景失败",
                                ...(removalResult.taskId ? { taskId: removalResult.taskId } : {}),
                                fallbackImage: foreground,
                            });
                            continue;
                        }
                        const removedImages = await ports.materialize({
                            taskId: removalResult.taskId,
                            resultJson: removalResult.resultJson,
                            prompt: removalPrompt,
                            outputs: removalResult.outputs,
                            generation: removalResult.generation,
                            signal: options.signal,
                        });
                        options.signal.throwIfAborted();
                        if (!removedImages.length) {
                            entries.push({
                                index,
                                target: request.target,
                                status: "error",
                                error: "图层去背景任务没有返回图片",
                                ...(removalResult.taskId ? { taskId: removalResult.taskId } : {}),
                                fallbackImage: foreground,
                            });
                            continue;
                        }
                        entries.push({
                            index,
                            target: request.target,
                            status: "success",
                            image: removedImages[0],
                            ...(removalResult.taskId ? { taskId: removalResult.taskId } : {}),
                        });
                    } catch (error) {
                        if (isAbortError(error, options.signal)) throw error;
                        entries.push({ index, target: request.target, status: "error", error: errorMessage(error, "图层生成失败") });
                    }
                }
            }

            report({ stage: "extract", percent: 90, detail: "正在验收图层结果..." });
            const live = assertLiveSource();
            if (inFlight.get(initial.id) !== token) throw new DOMException("图层拆分已被新任务替换", "AbortError");

            const generated = buildImageLayerResultGroup({
                source: live,
                rootId,
                ...(resultTaskId ? { taskId: resultTaskId } : {}),
                prompt: taskPrompt,
                config: generationConfig,
                canvas,
                plan: parsedPlan,
                plannerModel: planningModel,
                planningTaskId,
                startedAt: Date.now(),
                entries,
            });
            if (!ports.commitDerived(live, [generated.root, ...generated.children], generated.edges)) {
                throw new Error("原图已变化或已锁定，无法写入图层结果");
            }
            options.onNodeCreated?.(rootId);
            report({ stage: "extract", percent: 100, detail: "图层拆分完成" });

            const layerIdSet = new Set(generated.layerIds);
            return {
                rootId,
                layerIds: generated.layerIds,
                incomplete: generated.incomplete,
                images: generated.children
                    .filter((child) => layerIdSet.has(child.id))
                    .map((child) => ({ nodeId: child.id, title: child.title, url: child.metadata?.content || "" })),
            };
        } finally {
            if (inFlight.get(initial.id) === token) inFlight.delete(initial.id);
        }
    }

    return { run };
}
