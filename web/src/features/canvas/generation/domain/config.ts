import { canonicalGenerationMetadata, readNodeGenerationSpec } from "@/features/canvas/lib/generation-contract";
import { GENERATION_OPTION_FIELDS } from "@/features/canvas/lib/generation-contract.generated";
import { normalizeCharacterCardData } from "@/shared/lib/anchor-cards";
import { parseImageParameters } from "@/shared/lib/image-parameters";
import { resolvedMediaConfig } from "@/shared/lib/media-settings";
import { resolveCompatibleModel, resolveModelGenerationDefaults } from "@/shared/lib/model-selection";
import { defaultConfig, resolveModelForCapability, type AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasGenerationMode, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { referenceImageSize, referenceRatio } from "./reference-image-size";

export const PANORAMA_IMAGE_SIZE = "2:1";

export function defaultMode(type: CanvasNodeType): CanvasGenerationMode {
    return type === CanvasNodeType.Text ? "text" : type === CanvasNodeType.Video ? "video" : type === CanvasNodeType.Audio ? "audio" : "image";
}

/** 只读合同显式选项，避免旧的扁平字段盖住模型默认值。 */
function generationMetadata(node: CanvasNodeData, mode: CanvasGenerationMode) {
    const metadata = canonicalGenerationMetadata(node, mode);
    const spec = readNodeGenerationSpec(node);
    if (spec?.mode === mode) {
        for (const field of GENERATION_OPTION_FIELDS) {
            if (!(field.modes as readonly string[]).includes(mode)) continue;
            if (!Object.hasOwn(spec.options, field.name)) delete (metadata as Record<string, unknown>)[field.node];
        }
    }
    return metadata;
}

/** 面板、报价、单图/批次提交和重试的共同解析入口。先选模并确定档位，再按有序输入匹配比例。 */
export function buildGenerationConfig(global: AiConfig, node: CanvasNodeData | undefined, mode: CanvasGenerationMode, inputs: readonly CanvasNodeData[] = []): AiConfig {
    const meta: CanvasNodeMetadata = node ? generationMetadata(node, mode) : {};
    const fallback = global[`${mode}Model`] || (mode === "text" ? global.model : "");
    const preferred = mode === "text" && node ? resolveModelForCapability(global, meta.model, "text") : meta.model || fallback;
    const channel = meta.channelId || global[`${mode}ChannelId`] || (mode === "audio" ? global.activeChannelId : "");
    const routing = { ...global, model: preferred, [`${mode}ChannelId`]: channel, activeChannelId: channel };
    const count = String(meta.count || (mode === "image" ? global.canvasImageCount : "") || global.count || defaultConfig.count);
    if (!node) {
        const merged = { ...routing, count, size: mode === "video" ? global.videoSize || global.size : global.size };
        return mode === "image" || mode === "video" ? resolvedMediaConfig(merged, mode) : merged;
    }
    const model = mode === "image" || mode === "video" ? resolveCompatibleModel(routing, preferred, {
        capability: mode,
        ...(mode === "image" && meta.size ? { imageSize: meta.size } : {}),
        ...(mode === "video" && meta.seconds ? { videoSeconds: meta.seconds } : {}),
    }) || preferred : preferred;
    const workflowFieldValues =
        meta.workflowFieldValues && typeof meta.workflowFieldValues === "object" && !Array.isArray(meta.workflowFieldValues)
            ? meta.workflowFieldValues
            : undefined;
    const config = { ...routing, model, count, ...(workflowFieldValues ? { workflowFieldValues } : {}) };
    if (mode === "text") return config;
    if (mode === "audio") {
        // P0-18：角色卡连入音频节点时，有绑定声音样本或显式参考音频则默认走 unified_edit，纯预设音色时自动继承角色卡 voiceId。
        let upstreamCharacterVoiceId = "";
        let upstreamHasVoiceSample = false;
        for (const upstream of inputs) {
            if (upstream.type !== CanvasNodeType.Character) continue;
            const card = normalizeCharacterCardData(upstream.metadata?.characterCard);
            if (!upstreamCharacterVoiceId && card.voiceId) upstreamCharacterVoiceId = card.voiceId;
            if (card.voiceSampleResourceKey || card.voiceSampleUrl) upstreamHasVoiceSample = true;
        }
        const hasAudioSampleRef = Boolean(meta.referenceAudioNodeId || upstreamHasVoiceSample);
        const resolvedAudioMode =
            meta.audioMode
            || (hasAudioSampleRef ? "unified_edit" : undefined)
            || global.audioMode
            || defaultConfig.audioMode;
        const resolvedAudioVoice =
            meta.audioVoice
            || (resolvedAudioMode !== "unified_edit" && upstreamCharacterVoiceId ? upstreamCharacterVoiceId : "")
            || global.audioVoice
            || defaultConfig.audioVoice;
        return {
            ...config,
            audioVoice: resolvedAudioVoice,
            audioFormat: meta.audioFormat || global.audioFormat || defaultConfig.audioFormat,
            audioSpeed: meta.audioSpeed || global.audioSpeed || defaultConfig.audioSpeed,
            audioInstructions: meta.audioInstructions || global.audioInstructions || defaultConfig.audioInstructions,
            audioMode: resolvedAudioMode,
        };
    }
    if (mode === "video") {
        const defaults = resolveModelGenerationDefaults(config, model, mode, {
            size: meta.size || global.videoSize || global.size,
            videoSeconds: meta.seconds || global.videoSeconds,
            vquality: meta.vquality || global.vquality,
            videoGenerateAudio: meta.generateAudio ?? global.videoGenerateAudio,
            videoWatermark: meta.watermark ?? global.videoWatermark,
        }, { size: defaultConfig.size, videoSeconds: defaultConfig.videoSeconds, vquality: defaultConfig.vquality,
            videoGenerateAudio: global.videoGenerateAudio || defaultConfig.videoGenerateAudio,
            videoWatermark: global.videoWatermark || defaultConfig.videoWatermark });
        const size = defaults.size ?? meta.size ?? global.videoSize ?? defaultConfig.videoSize;
        // 样片模式唯一权威优先级：显式 videoDraft=true 强制 draft；videoDraft=false 绝不继承全局 draft；未声明时回落节点 mode/全局配置。
        const videoMode =
            meta.videoDraft === true
                ? "draft"
                : meta.videoDraft === false
                  ? (meta.mode && meta.mode !== "draft"
                      ? meta.mode
                      : (global.videoMode === "draft" ? "" : (global.videoMode || defaultConfig.videoMode)))
                  : (meta.mode || global.videoMode || defaultConfig.videoMode);
        return resolvedMediaConfig({
            ...config, size, videoSize: size,
            videoSeconds: defaults.videoSeconds ?? meta.seconds ?? defaultConfig.videoSeconds,
            vquality: defaults.vquality ?? meta.vquality ?? defaultConfig.vquality,
            videoMode,
            videoNegativePrompt: meta.negativePrompt || global.videoNegativePrompt || defaultConfig.videoNegativePrompt,
            videoMultiShot: meta.multiShot || global.videoMultiShot || defaultConfig.videoMultiShot,
            videoShotType: meta.shotType || global.videoShotType || defaultConfig.videoShotType,
            videoGenerateAudio: defaults.videoGenerateAudio ?? meta.generateAudio ?? global.videoGenerateAudio ?? defaultConfig.videoGenerateAudio,
            videoCharacterOrientation: meta.characterOrientation || global.videoCharacterOrientation || defaultConfig.videoCharacterOrientation,
            videoWatermark: defaults.videoWatermark ?? meta.watermark ?? global.videoWatermark ?? defaultConfig.videoWatermark,
            videoPromptExtend: meta.videoPromptExtend ?? global.videoPromptExtend ?? defaultConfig.videoPromptExtend,
            videoOutputFormat: meta.videoOutputFormat ?? global.videoOutputFormat ?? defaultConfig.videoOutputFormat,
            videoCameraFixed: meta.videoCameraFixed ?? global.videoCameraFixed ?? defaultConfig.videoCameraFixed,
            videoReturnLastFrame: meta.videoReturnLastFrame ?? global.videoReturnLastFrame ?? defaultConfig.videoReturnLastFrame,
            fpsBand: meta.fpsBand || global.fpsBand,
        }, mode);
    }
    const panorama = node.type === CanvasNodeType.Panorama;
    const nodeImageParameters = parseImageParameters(meta.imageParameters);
    const hasNodeImageParameters = Object.keys(nodeImageParameters).length > 0;
    const globalImageParameters = parseImageParameters(global.imageParameters);
    const defaults = resolveModelGenerationDefaults(config, model, "image", {
        size: panorama ? PANORAMA_IMAGE_SIZE : meta.size,
        imageResolution: meta.imageResolution,
        ...(hasNodeImageParameters ? { imageParameters: nodeImageParameters } : {}),
        quality: meta.quality,
        transparentBackground: meta.transparentBackground,
        count,
    }, {
        size: panorama ? PANORAMA_IMAGE_SIZE : defaultConfig.size,
        imageResolution: defaultConfig.imageResolution,
        quality: defaultConfig.quality,
        imageParameters: globalImageParameters,
        transparentBackground:
            globalImageParameters.transparentBackground !== undefined
                ? String(globalImageParameters.transparentBackground)
                : undefined,
        count,
    });
    const parameters = parseImageParameters(
        defaults.imageParameters ?? (hasNodeImageParameters ? nodeImageParameters : globalImageParameters),
    );
    const result = {
        ...config,
        count: defaults.count ?? count,
        quality: defaults.quality ?? meta.quality ?? defaultConfig.quality,
        imageResolution: defaults.imageResolution ?? meta.imageResolution ?? defaultConfig.imageResolution ?? "",
        // 保持强类型 ImageParameterValue（string | number | boolean），禁止 String(value) 污染布尔与整数参数。
        imageParameters: parameters,
        size: panorama ? PANORAMA_IMAGE_SIZE : defaults.size ?? meta.size ?? defaultConfig.size,
    };
    const ratio = referenceRatio({ ...node, metadata: meta }, inputs);
    if (ratio) result.size = referenceImageSize(result, ratio) ?? result.size;
    return resolvedMediaConfig(result, "image");
}
