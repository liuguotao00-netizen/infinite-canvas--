import { canonicalize } from "json-canonicalize";

import { AUDIO_WAVEFORM_BARS } from "../media/domain/audio-waveform";
import { normalizeSubtitleEntries, normalizeSubtitleStyle } from "../media/domain/video-subtitle";
import { normalizeVideoDepth, normalizeVideoEditOperation, normalizeVideoEnhance } from "../media/domain/video-metadata";
import type {
    CanvasExperimentalLayerPlan,
    CanvasDeliveryReceipt,
    CanvasGenerationFailure,
    CanvasGenerationInputSnapshot,
    CanvasImageLayerWorkflow,
    CanvasLayerDecomposition,
    CanvasNodeData,
    CanvasNodeMetadata,
    CanvasProject,
} from "@/shared/types/canvas";

type LayerGeneration = NonNullable<NonNullable<CanvasNodeMetadata["experimentalLayerPlan"]>["requests"][number]["generation"]>;

const LAYER_STAGES = new Set<string>(["planning", "extract"]);

function isRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

function nonEmptyString(value: unknown): string | undefined {
    return typeof value === "string" && value.trim() ? value.trim() : undefined;
}

function finiteNumber(value: unknown): number | undefined {
    return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

/** 波形缓存只接受当前柱数与 [0,1] 范围；非法数组整体丢弃，等待播放器重新抽样。 */
function normalizeWaveform(value: unknown): number[] | undefined {
    if (!Array.isArray(value) || value.length !== AUDIO_WAVEFORM_BARS) return undefined;
    const peaks: number[] = [];
    for (const item of value) {
        const number = finiteNumber(item);
        if (number === undefined || number < 0 || number > 1) return undefined;
        peaks.push(number);
    }
    return peaks;
}

function positiveNumber(value: unknown): number | undefined {
    const number = finiteNumber(value);
    return number !== undefined && number > 0 ? number : undefined;
}

function nonNegativeInteger(value: unknown): number | undefined {
    const number = finiteNumber(value);
    return number !== undefined && number >= 0 && Number.isSafeInteger(number) ? number : undefined;
}

function positiveInteger(value: unknown): number | undefined {
    const number = nonNegativeInteger(value);
    return number !== undefined && number > 0 ? number : undefined;
}

const INPUT_SNAPSHOT_ROLES = new Set(["reference", "source-text", "first-frame", "last-frame", "mask"]);
const INPUT_SNAPSHOT_KINDS = new Set(["image", "video", "audio", "text"]);
const INPUT_SNAPSHOT_RESOLUTIONS = new Set(["latest", "snapshot"]);

function normalizeInputSnapshot(value: unknown): CanvasGenerationInputSnapshot | undefined {
    if (!isRecord(value)) return undefined;
    const fingerprint = nonEmptyString(value.fingerprint);
    if (!fingerprint || !Array.isArray(value.entries) || value.entries.length > 128) return undefined;
    const entries: CanvasGenerationInputSnapshot["entries"] = [];
    for (const item of value.entries) {
        if (!isRecord(item)) return undefined;
        const role = nonEmptyString(item.role);
        const kind = nonEmptyString(item.kind);
        const resolution = nonEmptyString(item.resolution);
        const order = nonNegativeInteger(item.order);
        if (!role || !INPUT_SNAPSHOT_ROLES.has(role) || !kind || !INPUT_SNAPSHOT_KINDS.has(kind) || !resolution || !INPUT_SNAPSHOT_RESOLUTIONS.has(resolution) || order === undefined) return undefined;
        const nodeId = nonEmptyString(item.nodeId);
        const resourceId = nonEmptyString(item.resourceId);
        const text = typeof item.text === "string" ? item.text : undefined;
        if (!nodeId && !resourceId && !text) return undefined;
        entries.push({
            role: role as CanvasGenerationInputSnapshot["entries"][number]["role"],
            order,
            kind: kind as CanvasGenerationInputSnapshot["entries"][number]["kind"],
            ...(nodeId ? { nodeId } : {}),
            ...(resourceId ? { resourceId } : {}),
            resolution: resolution as CanvasGenerationInputSnapshot["entries"][number]["resolution"],
            ...(text ? { text } : {}),
        });
    }
    const prompt = typeof value.prompt === "string" ? value.prompt : undefined;
    if (prompt === undefined) return undefined;
    const model = nonEmptyString(value.model);
    const parameters = nonEmptyString(value.parameters);
    return { fingerprint, entries, prompt, ...(model ? { model } : {}), ...(parameters ? { parameters } : {}) };
}

const DELIVERY_INTENTS = new Set(["replace", "append-node", "append-version", "layer-group", "sidecar", "asset-only", "message"]);
const DELIVERY_SOURCES = new Set(["task", "local-step", "media-tool"]);

function normalizeDeliveryReceipt(value: unknown): CanvasDeliveryReceipt | undefined {
    if (!isRecord(value)) return undefined;
    const receiptKey = nonEmptyString(value.receiptKey);
    const sourceKind = nonEmptyString(value.sourceKind);
    const targetNodeId = nonEmptyString(value.targetNodeId);
    const intent = nonEmptyString(value.intent);
    const createdAt = nonEmptyString(value.createdAt);
    const outputIndex = nonNegativeInteger(value.outputIndex);
    if (!receiptKey || !sourceKind || !DELIVERY_SOURCES.has(sourceKind) || !targetNodeId || !intent || !DELIVERY_INTENTS.has(intent) || !createdAt || outputIndex === undefined) return undefined;
    const taskId = nonEmptyString(value.taskId);
    const stepId = nonEmptyString(value.stepId);
    const resourceKey = nonEmptyString(value.resourceKey);
    const versionId = nonEmptyString(value.versionId);
    return {
        receiptKey,
        sourceKind: sourceKind as CanvasDeliveryReceipt["sourceKind"],
        outputIndex,
        targetNodeId,
        intent: intent as CanvasDeliveryReceipt["intent"],
        createdAt,
        ...(taskId ? { taskId } : {}),
        ...(stepId ? { stepId } : {}),
        ...(resourceKey ? { resourceKey } : {}),
        ...(versionId ? { versionId } : {}),
    };
}

function normalizeGenerationFailure(value: unknown): CanvasGenerationFailure | undefined {
    if (!isRecord(value)) return undefined;
    const code = nonEmptyString(value.code);
    const retryable = typeof value.retryable === "boolean" ? value.retryable : undefined;
    const promptFingerprint = nonEmptyString(value.promptFingerprint);
    if (!code && retryable === undefined && !promptFingerprint) return undefined;
    return {
        ...(code ? { code } : {}),
        ...(retryable !== undefined ? { retryable } : {}),
        ...(promptFingerprint ? { promptFingerprint } : {}),
    };
}

function normalizeLayerDecomposition(value: unknown): CanvasLayerDecomposition | undefined {
    if (!isRecord(value)) return undefined;
    const sourceNodeId = nonEmptyString(value.sourceNodeId);
    if (!sourceNodeId) return undefined;
    const canvasRecord = isRecord(value.canvas) ? value.canvas : undefined;
    const width = positiveNumber(canvasRecord?.width);
    const height = positiveNumber(canvasRecord?.height);
    return { sourceNodeId, ...(width !== undefined && height !== undefined ? { canvas: { width, height } } : {}) };
}

function normalizeImageLayerWorkflow(value: unknown): CanvasImageLayerWorkflow | undefined {
    if (!isRecord(value)) return undefined;
    const sourceNodeId = nonEmptyString(value.sourceNodeId);
    const startedAt = nonEmptyString(value.startedAt);
    const stage = typeof value.stage === "string" && LAYER_STAGES.has(value.stage)
        ? (value.stage as CanvasImageLayerWorkflow["stage"])
        : undefined;
    const plannerModel = nonEmptyString(value.plannerModel);
    if (!sourceNodeId || !startedAt || !stage || !plannerModel) return undefined;
    const total = positiveInteger(value.total);
    const planningTaskId = nonEmptyString(value.planningTaskId);
    return {
        sourceNodeId,
        startedAt,
        stage,
        plannerModel,
        ...(total !== undefined ? { total } : {}),
        ...(planningTaskId ? { planningTaskId } : {}),
    };
}

function normalizeLayerGeneration(value: unknown): LayerGeneration | undefined {
    if (!isRecord(value)) return undefined;
    const prompt = nonEmptyString(value.prompt);
    const background = value.background === "opaque" || value.background === "transparent" ? value.background : undefined;
    return prompt && background ? { prompt, background } : undefined;
}

function normalizeExperimentalLayerPlan(value: unknown): CanvasExperimentalLayerPlan | undefined {
    if (!isRecord(value)) return undefined;
    const sourceNodeId = nonEmptyString(value.sourceNodeId);
    if (!sourceNodeId || !Array.isArray(value.requests)) return undefined;
    const requests: CanvasExperimentalLayerPlan["requests"] = [];
    for (const item of value.requests) {
        if (!isRecord(item)) continue;
        const nodeId = nonEmptyString(item.nodeId);
        const target = nonEmptyString(item.target);
        if (!nodeId || !target) continue;
        const generation = normalizeLayerGeneration(item.generation);
        const extraction = isRecord(item.extraction) ? (JSON.parse(JSON.stringify(item.extraction)) as Record<string, unknown>) : undefined;
        requests.push({
            nodeId,
            target,
            ...(typeof item.removeFromBackground === "boolean" ? { removeFromBackground: item.removeFromBackground } : {}),
            ...(generation ? { generation } : {}),
            ...(extraction ? { extraction } : {}),
        });
    }
    if (!requests.length) return undefined;
    const errorSignature = nonEmptyString(value.errorSignature);
    const composedSignature = nonEmptyString(value.composedSignature);
    const plannerModel = nonEmptyString(value.plannerModel);
    const planningTaskId = nonEmptyString(value.planningTaskId);
    const progress = nonEmptyString(value.progress);
    return {
        sourceNodeId,
        requests,
        ...(errorSignature ? { errorSignature } : {}),
        ...(composedSignature ? { composedSignature } : {}),
        ...(plannerModel ? { plannerModel } : {}),
        ...(planningTaskId ? { planningTaskId } : {}),
        ...(progress ? { progress } : {}),
    };
}

/**
 * 画布媒体元数据唯一规范化入口：
 * - 只收敛字段形状与空值，保留未知字段与业务身份；
 * - 幂等且不改动原始对象；未变化时返回入参引用，避免无意义重渲染/历史。
 */
export function normalizeCanvasNodeMetadata(metadata: CanvasNodeMetadata): CanvasNodeMetadata;
export function normalizeCanvasNodeMetadata(metadata: CanvasNodeMetadata | undefined): CanvasNodeMetadata | undefined;
export function normalizeCanvasNodeMetadata(metadata: CanvasNodeMetadata | undefined): CanvasNodeMetadata | undefined {
    if (!metadata || typeof metadata !== "object" || Array.isArray(metadata)) return metadata;
    const next: Record<string, unknown> = { ...metadata };
    let changed = false;
    const setField = (key: keyof CanvasNodeMetadata, value: unknown) => {
        if (value === undefined) {
            if (Object.prototype.hasOwnProperty.call(next, key)) {
                delete next[key];
                changed = true;
            }
            return;
        }
        if (Object.prototype.hasOwnProperty.call(next, key) && next[key] !== undefined && canonicalize(next[key]) === canonicalize(value)) return;
        next[key] = value;
        changed = true;
    };

    setField("previewContent", nonEmptyString(metadata.previewContent));
    const waveformVersion = finiteNumber(metadata.waveformVersion);
    setField("waveformVersion", waveformVersion !== undefined && waveformVersion >= 0 ? Math.trunc(waveformVersion) : undefined);
    setField("waveform", normalizeWaveform(metadata.waveform));
    setField("imageSizeSource", metadata.imageSizeSource === "user" || metadata.imageSizeSource === "default" || metadata.imageSizeSource === "reference" ? metadata.imageSizeSource : undefined);
    setField("panoramaProjection", metadata.panoramaProjection === "equirectangular" || metadata.panoramaProjection === "cylinder" ? metadata.panoramaProjection : undefined);
    setField("generationFailure", normalizeGenerationFailure(metadata.generationFailure));
    setField("inputSnapshot", normalizeInputSnapshot(metadata.inputSnapshot));
    setField("deliveryReceipt", normalizeDeliveryReceipt(metadata.deliveryReceipt));
    setField("subtitleEntries", normalizeSubtitleEntries(metadata.subtitleEntries));
    setField("subtitleStyle", normalizeSubtitleStyle(metadata.subtitleStyle));
    setField("videoEnhance", normalizeVideoEnhance(metadata.videoEnhance));
    setField("videoDepth", normalizeVideoDepth(metadata.videoDepth));
    setField("videoEditOperation", normalizeVideoEditOperation(metadata.videoEditOperation));
    setField("videoFrameSourceNodeId", nonEmptyString(metadata.videoFrameSourceNodeId));
    setField("videoFrameTimeMs", nonNegativeInteger(metadata.videoFrameTimeMs));
    setField("layerDecomposition", normalizeLayerDecomposition(metadata.layerDecomposition));
    setField("imageLayerWorkflow", normalizeImageLayerWorkflow(metadata.imageLayerWorkflow));
    setField("experimentalLayerPlan", normalizeExperimentalLayerPlan(metadata.experimentalLayerPlan));

    return changed ? (next as CanvasNodeMetadata) : metadata;
}

function normalizeCanvasNode(node: CanvasNodeData): CanvasNodeData {
    if (!node?.metadata) return node;
    const metadata = normalizeCanvasNodeMetadata(node.metadata);
    return metadata === node.metadata ? node : { ...node, metadata };
}

export function normalizeCanvasNodes(nodes: CanvasNodeData[]): CanvasNodeData[] {
    let changed = false;
    const normalized = nodes.map((node) => {
        const next = normalizeCanvasNode(node);
        if (next !== node) changed = true;
        return next;
    });
    return changed ? normalized : nodes;
}

export function normalizeCanvasProject(project: CanvasProject): CanvasProject {
    if (!project?.nodes?.length) return project;
    const nodes = normalizeCanvasNodes(project.nodes);
    return nodes === project.nodes ? project : { ...project, nodes };
}
