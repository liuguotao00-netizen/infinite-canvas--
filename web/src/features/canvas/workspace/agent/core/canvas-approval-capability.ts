import {
    catalogCapabilityConfigForModel,
    resolveVideoOperation,
    videoProfileForOperation,
} from "@/shared/lib/catalog-capability";
import { imageSettingsFromAiConfig, withPreservedImageConfig } from "@/shared/lib/image-config-preserve";
import { parseImageParameters } from "@/shared/lib/image-parameters";
import { preserveVideoBoolean, preserveVideoSettings } from "@/shared/lib/media-settings";
import {
    catalogModelProtocol,
    PUBLIC_LOGICAL_CHANNEL_ID,
    type AiConfig,
    type ModelCapability,
} from "@/shared/lib/model-config-pure";
import { mergedImageCapabilityConfig } from "@/shared/lib/model-image-selection";
import type { CanvasAgentRequoteInput } from "@/features/canvas/types/canvas-agent-work";

export type ApprovalMediaCapability = Exclude<ModelCapability, "text">;

export type ApprovalModelSelection = {
    logicalModelId?: string;
    channelId?: string;
    modelKey?: string;
};

export type ApprovalDraftSettings = {
    size: string;
    imageResolution: string;
    quality: string;
    count: string;
    imageParameters: Record<string, string>;
    imageOutputFormat: string;
    vquality: string;
    seconds: string;
    generateAudio: boolean;
    watermark: boolean;
    fpsBand: string;
    voice: string;
    audioFormat: string;
    audioSpeed: string;
    instructions: string;
    audioMode: string;
};

/** 解析可选正数参数；空串或非有限数返回 undefined，确保绝不向服务端提交 NaN。 */
function parsePositiveFiniteNumber(raw: string): number | undefined {
    const trimmed = raw.trim();
    if (!trimmed) return undefined;
    const parsed = Number(trimmed);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
}

/** 将审批命令中的 selection 解析为 ModelPicker 所需的 `(model, channelId)` 身份。 */
export function resolveApprovalModelIdentity(
    selection: ApprovalModelSelection | undefined,
    fallbackModel: string | undefined,
    frontendModelsEnabled: boolean,
): { model: string; channelId?: string } {
    const logical = selection?.logicalModelId?.trim() || "";
    if (logical) {
        return { model: logical, channelId: PUBLIC_LOGICAL_CHANNEL_ID };
    }
    const modelKey = selection?.modelKey?.trim() || "";
    const channelId = selection?.channelId?.trim() || undefined;
    if (modelKey) {
        return { model: modelKey, channelId };
    }
    const fallback = fallbackModel?.trim() || "";
    if (fallback) {
        return {
            model: fallback,
            channelId: frontendModelsEnabled ? PUBLIC_LOGICAL_CHANNEL_ID : channelId,
        };
    }
    return { model: "", channelId: frontendModelsEnabled ? PUBLIC_LOGICAL_CHANNEL_ID : channelId };
}

/** 将 ModelPicker 选中的 `(model, channelId)` 转为后端审批协议的 `selection`（逻辑模型绝不掺入脏 `modelKey`）。 */
export function toApprovalModelSelection(
    model: string,
    channelId: string | undefined,
    frontendModelsEnabled: boolean,
): ApprovalModelSelection {
    const trimmedModel = model.trim();
    const trimmedChannel = channelId?.trim() || "";
    if (!trimmedModel) return {};
    if (trimmedChannel === PUBLIC_LOGICAL_CHANNEL_ID || (frontendModelsEnabled && !trimmedChannel)) {
        return { logicalModelId: trimmedModel };
    }
    return {
        ...(trimmedChannel ? { channelId: trimmedChannel } : {}),
        modelKey: trimmedModel,
    };
}

/** 根据审批关联参考源数量与提案参数推导视频能力操作（供 ContractVideoSettingsPanel 精确裁剪规格）。 */
export function deriveApprovalVideoOperation(
    sourceCounts: { imageCount: number; videoCount: number; audioCount: number },
    rawArgs: Record<string, unknown>,
): string {
    const explicit = typeof rawArgs.videoEditOperation === "string" ? rawArgs.videoEditOperation.trim() : "";
    if (explicit) return explicit;
    const mode = typeof rawArgs.mode === "string" ? rawArgs.mode.trim() : undefined;
    return resolveVideoOperation(sourceCounts, mode);
}

/** 从审批提案参数提取扩展 imageParameters 字符串映射。 */
export function parseApprovalImageParameters(raw: unknown): Record<string, string> {
    if (!raw) return {};
    if (typeof raw === "string") {
        const parsed = parseImageParameters(raw);
        return Object.fromEntries(Object.entries(parsed).map(([k, v]) => [k, String(v)]));
    }
    if (typeof raw === "object" && !Array.isArray(raw)) {
        const result: Record<string, string> = {};
        for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
            if (v !== undefined && v !== null && v !== "") result[k] = String(v);
        }
        return result;
    }
    return {};
}

/** 构造供共享权威面板（Image / Video / Audio）消费的临时 AiConfig 视图（保证模型键恒为 string，杜绝 undefined）。 */
export function buildApprovalPanelAiConfig(
    baseConfig: AiConfig,
    capability: ApprovalMediaCapability,
    model: string,
    channelId: string | undefined,
    draft: ApprovalDraftSettings,
): AiConfig {
    const resolvedModel = model || baseConfig.model || "";
    const next: AiConfig = {
        ...baseConfig,
        model: resolvedModel,
        activeChannelId: channelId || baseConfig.activeChannelId,
    };
    if (capability === "image") {
        return {
            ...next,
            imageModel: model || baseConfig.imageModel || "",
            imageChannelId: channelId || baseConfig.imageChannelId,
            size: draft.size || baseConfig.size,
            quality: draft.quality || baseConfig.quality,
            imageResolution: draft.imageResolution,
            count: draft.count || "1",
            imageParameters: draft.imageParameters,
            imageOutputFormat: draft.imageOutputFormat || baseConfig.imageOutputFormat,
        };
    }
    if (capability === "video") {
        return {
            ...next,
            videoModel: model || baseConfig.videoModel || "",
            videoChannelId: channelId || baseConfig.videoChannelId,
            size: draft.size || baseConfig.size,
            vquality: draft.vquality || baseConfig.vquality,
            videoSeconds: draft.seconds || baseConfig.videoSeconds,
            videoGenerateAudio: String(draft.generateAudio),
            videoWatermark: String(draft.watermark),
            fpsBand: draft.fpsBand || baseConfig.fpsBand,
        };
    }
    return {
        ...next,
        audioModel: model || baseConfig.audioModel || "",
        audioChannelId: channelId || baseConfig.audioChannelId,
        audioVoice: draft.voice || baseConfig.audioVoice,
        audioFormat: draft.audioFormat || baseConfig.audioFormat,
        audioSpeed: draft.audioSpeed || baseConfig.audioSpeed,
        audioInstructions: draft.instructions,
        audioMode: draft.audioMode === "unified_edit" ? "unified_edit" : "tts",
    };
}

/** 切换图片模型时按目录能力合同自动归一化画幅/分辨率/画质/张数与扩展参数。 */
export function normalizeImageApprovalForModel(
    baseConfig: AiConfig,
    model: string,
    channelId: string | undefined,
    current: ApprovalDraftSettings,
): ApprovalDraftSettings {
    const panelConfig = buildApprovalPanelAiConfig(baseConfig, "image", model, channelId, current);
    const profile = mergedImageCapabilityConfig(panelConfig, model);
    if (!profile) return current;
    const preserved = withPreservedImageConfig(panelConfig);
    const normalizedSettings = imageSettingsFromAiConfig(preserved);
    return {
        ...current,
        size: preserved.size || normalizedSettings.size || current.size,
        quality: preserved.quality || normalizedSettings.quality || current.quality,
        imageResolution: preserved.imageResolution ?? "",
        count: preserved.count || current.count || "1",
        imageParameters: preserved.imageParameters || {},
    };
}

/** 切换视频模型时按目录能力合同自动归一化画幅/清晰度/时长/音频/水印。 */
export function normalizeVideoApprovalForModel(
    baseConfig: AiConfig,
    model: string,
    channelId: string | undefined,
    operation: string,
    current: ApprovalDraftSettings,
): ApprovalDraftSettings {
    const raw = catalogCapabilityConfigForModel(baseConfig, model, channelId)?.video;
    const contract = raw ? videoProfileForOperation(raw, operation) || raw : null;
    if (!contract) return current;
    const protocol = catalogModelProtocol(baseConfig, model, channelId) || undefined;
    const preserved = preserveVideoSettings(
        contract,
        {
            seconds: current.seconds,
            ratio: current.size,
            resolution: current.vquality,
        },
        protocol,
    );
    const nextAudio = preserveVideoBoolean(contract.generateAudio?.supported, contract.generateAudio?.default, String(current.generateAudio));
    const nextWatermark = preserveVideoBoolean(contract.watermark?.supported, contract.watermark?.default, String(current.watermark));
    return {
        ...current,
        size: preserved.ratio || current.size,
        vquality: preserved.resolution || current.vquality,
        seconds: preserved.seconds || current.seconds,
        generateAudio: nextAudio === "true",
        watermark: nextWatermark === "true",
    };
}

/**
 * 组装发送给 `onRequote` 的规范请求体（单一权威契约）：
 * - 单张审批允许修改提示词与参考源；批量审批仅覆盖有改动项，并用 `clearKeys` 显式清除被清空的全局覆盖；
 * - 音频语速严格数值校验（0.25~4）并按 number 提交。
 */
export function buildApprovalRequotePayload(input: {
    approvalId: string;
    version: number;
    digest: string;
    capability: ApprovalMediaCapability;
    isBatch: boolean;
    nodeId?: string;
    proposalArgs: Record<string, unknown>;
    prompt: string;
    sources: string[];
    selection: ApprovalModelSelection;
    draft: ApprovalDraftSettings;
    clearedBatchKeys: ReadonlySet<string>;
}): CanvasAgentRequoteInput {
    const { approvalId, version, digest, capability, isBatch, nodeId, proposalArgs, prompt, sources, selection, draft, clearedBatchKeys } = input;
    const args: Record<string, unknown> = { ...proposalArgs };
    delete args.clearKeys;
    const clearKeys = new Set<string>(isBatch ? clearedBatchKeys : []);

    const setOrClear = (key: string, nextValue: unknown) => {
        if (isBatch && clearKeys.has(key)) {
            delete args[key];
            return;
        }
        if (nextValue !== undefined) {
            args[key] = nextValue;
            return;
        }
        delete args[key];
        if (isBatch) clearKeys.add(key);
    };

    if (!isBatch) args.sourceNodeIds = sources;
    if (!isBatch || prompt.trim()) args.prompt = prompt;
    if (nodeId) args.nodeId = nodeId;

    if (capability === "video") {
        setOrClear("size", draft.size.trim() || undefined);
        setOrClear("vquality", draft.vquality.trim() || undefined);
        setOrClear("seconds", parsePositiveFiniteNumber(draft.seconds));
        if (isBatch && clearKeys.has("generateAudio")) delete args.generateAudio;
        else args.generateAudio = draft.generateAudio;
        if (draft.watermark) args.watermark = true;
        else delete args.watermark;
        if (draft.fpsBand.trim()) args.fpsBand = draft.fpsBand.trim();
        else delete args.fpsBand;
    } else if (capability === "audio") {
        setOrClear("voice", draft.voice.trim() || undefined);
        setOrClear("instructions", draft.instructions.trim() || undefined);
        setOrClear("audioFormat", draft.audioFormat.trim() || undefined);
        if (draft.audioMode === "unified_edit" || draft.audioMode === "tts") {
            args.audioMode = draft.audioMode;
        }
        const trimmedSpeed = draft.audioSpeed.trim();
        if (trimmedSpeed && !(isBatch && clearKeys.has("audioSpeed"))) {
            const parsedSpeed = Number(trimmedSpeed);
            if (!Number.isFinite(parsedSpeed) || parsedSpeed < 0.25 || parsedSpeed > 4) {
                throw new Error("语速须为 0.25 到 4 之间的有效数字");
            }
            args.audioSpeed = parsedSpeed;
        } else {
            setOrClear("audioSpeed", undefined);
        }
    } else {
        setOrClear("size", draft.size.trim() || undefined);
        setOrClear("quality", draft.quality.trim() || undefined);
        setOrClear("imageResolution", draft.imageResolution.trim() || undefined);
        if (Object.keys(draft.imageParameters).length) {
            args.imageParameters = draft.imageParameters;
        } else {
            delete args.imageParameters;
        }
        if (draft.imageOutputFormat.trim()) args.imageOutputFormat = draft.imageOutputFormat.trim();
        else delete args.imageOutputFormat;
        const parsedCount = parsePositiveFiniteNumber(draft.count);
        if (!isBatch && parsedCount !== undefined) args.count = Math.floor(parsedCount);
        else delete args.count;
    }

    if (isBatch && clearKeys.size > 0) {
        args.clearKeys = Array.from(clearKeys);
    }

    return {
        approvalId,
        version,
        digest,
        args,
        selection,
    };
}
