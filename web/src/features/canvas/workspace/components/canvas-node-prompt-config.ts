import { canonicalGenerationMetadata, readNodeGenerationSpec } from "@/features/canvas/lib/generation-contract";
import { GENERATION_OPTION_FIELDS } from "@/features/canvas/lib/generation-contract.generated";
import { parseImageParameters } from "@/shared/lib/image-parameters";
import { resolvedMediaConfig } from "@/shared/lib/media-settings";
import { resolveCompatibleModel, resolveModelGenerationDefaults, type ModelRequirements } from "@/shared/lib/model-selection";
import { defaultConfig, resolveModelForCapability, type AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasGenerationMode, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { PANORAMA_IMAGE_SIZE, isPanoramaNodeType } from "../utils/canvas-panorama";

export type CanvasNodeGenerationMode = CanvasGenerationMode;

function nodeImageParametersText(metadata?: CanvasNodeMetadata) {
    const raw = metadata?.imageParameters;
    if (raw === undefined || raw === null || raw === "") return undefined;
    return typeof raw === "string" ? raw : JSON.stringify(raw);
}

function imageParametersRecord(value: unknown): Record<string, string> {
    const parsed = parseImageParameters(value);
    const record: Record<string, string> = {};
    for (const [key, raw] of Object.entries(parsed)) record[key] = String(raw);
    return record;
}

function canvasImageConfigPatch(key: string, value: unknown): Partial<CanvasNodeMetadata> {
    if (key === "count") return { count: Number(value) || 1 };
    if (key === "imageParameters") {
        if (value && typeof value === "object" && !Array.isArray(value)) return { imageParameters: JSON.stringify(value) };
        return { imageParameters: String(value ?? "") };
    }
    return { [key]: value } as Partial<CanvasNodeMetadata>;
}

/** applyImageSizeSelection 会连发 size / quality / imageResolution，收成一次节点补丁。 */
export function coalesceCanvasImageConfigChange(onPatch: (patch: Partial<CanvasNodeMetadata>) => void) {
    let pending: Partial<CanvasNodeMetadata> | null = null;
    let scheduled = false;
    const flush = () => {
        scheduled = false;
        const patch = pending;
        pending = null;
        if (patch && Object.keys(patch).length) onPatch(patch);
    };
    return (key: string, value: unknown) => {
        const next = canvasImageConfigPatch(key, value);
        if (key === "size" || key === "quality" || key === "imageResolution") {
            pending = { ...(pending || {}), ...next };
            if (!scheduled) {
                scheduled = true;
                queueMicrotask(flush);
            }
            return;
        }
        if (pending) flush();
        onPatch(next);
    };
}

/** spec 没写的选项不沿用扁平 metadata，避免旧 size/quality 盖住合同。 */
function nodeForGenerationConfig(node: CanvasNodeData, mode: CanvasNodeGenerationMode): CanvasNodeData {
    const metadata: CanvasNodeMetadata = { ...canonicalGenerationMetadata(node, mode) };
    const spec = readNodeGenerationSpec({ ...node, metadata });
    if (!spec || spec.mode !== mode) return { ...node, metadata };
    const options = spec.options as Record<string, unknown>;
    for (const field of GENERATION_OPTION_FIELDS) {
        if (!(field.modes as readonly string[]).includes(spec.mode)) continue;
        if (!Object.prototype.hasOwnProperty.call(options, field.name)) delete (metadata as Record<string, unknown>)[field.node];
    }
    return { ...node, metadata };
}

export function buildNodeConfig(globalConfig: AiConfig, node: CanvasNodeData, mode: CanvasNodeGenerationMode): AiConfig {
    // 本仓库没有参考图尺寸助手，尺寸只取 generationSpec（全景仍固定 PANORAMA_IMAGE_SIZE）。
    node = nodeForGenerationConfig(node, mode);
    const defaultModel = mode === "image" ? globalConfig.imageModel : mode === "video" ? globalConfig.videoModel : mode === "audio" ? globalConfig.audioModel : globalConfig.textModel;
    const channelId = node.metadata?.channelId || "";
    const imageChannelId = mode === "image" ? channelId || globalConfig.imageChannelId : globalConfig.imageChannelId;
    const videoChannelId = mode === "video" ? channelId || globalConfig.videoChannelId : globalConfig.videoChannelId;
    const textChannelId = mode === "text" ? channelId || globalConfig.textChannelId : globalConfig.textChannelId;
    const audioChannelId = mode === "audio" ? channelId || globalConfig.audioChannelId : globalConfig.audioChannelId;
    const activeChannelId = mode === "image" ? imageChannelId : mode === "video" ? videoChannelId : mode === "text" ? textChannelId : mode === "audio" ? audioChannelId || globalConfig.activeChannelId : globalConfig.activeChannelId;
    const preferredModel = mode === "text" ? resolveModelForCapability(globalConfig, node.metadata?.model, "text") : node.metadata?.model || defaultModel || (mode === "audio" ? defaultConfig.audioModel : globalConfig.model || defaultConfig.model);
    const routingConfig = { ...globalConfig, model: preferredModel, imageChannelId, videoChannelId, activeChannelId };
    const requirements: ModelRequirements | undefined = mode === "image" || mode === "video"
        ? {
            capability: mode,
            ...(mode === "image" && node.metadata?.size ? { imageSize: String(node.metadata.size) } : {}),
            ...(mode === "video" && node.metadata?.seconds ? { videoSeconds: String(node.metadata.seconds) } : {}),
        }
        : undefined;
    const model = (mode === "image" || mode === "video" ? resolveCompatibleModel(routingConfig, preferredModel, requirements) : preferredModel) || preferredModel;
    const defaults = resolveModelGenerationDefaults(
        { ...routingConfig, model },
        model,
        mode === "image" ? "image" : mode === "video" ? "video" : undefined,
        mode === "image"
            ? {
                  size: isPanoramaNodeType(node.type) ? PANORAMA_IMAGE_SIZE : node.metadata?.size,
                  imageResolution: node.metadata?.imageResolution,
                  imageParameters: nodeImageParametersText(node.metadata),
                  quality: node.metadata?.quality,
                  transparentBackground: node.metadata?.transparentBackground,
                  count: String(node.metadata?.count || globalConfig.canvasImageCount || globalConfig.count || defaultConfig.count),
              }
            : {
                  size: node.metadata?.size || globalConfig.videoSize || globalConfig.size,
                  videoSeconds: node.metadata?.seconds || globalConfig.videoSeconds,
                  vquality: node.metadata?.vquality || globalConfig.vquality,
                  videoGenerateAudio: node.metadata?.generateAudio ?? globalConfig.videoGenerateAudio,
                  videoWatermark: node.metadata?.watermark ?? globalConfig.videoWatermark,
              },
        {
            size: isPanoramaNodeType(node.type) ? PANORAMA_IMAGE_SIZE : defaultConfig.size,
            imageResolution: defaultConfig.imageResolution,
            imageParameters: JSON.stringify(globalConfig.imageParameters || {}),
            quality: defaultConfig.quality,
            transparentBackground: globalConfig.imageParameters?.transparentBackground,
            count: String(globalConfig.canvasImageCount || globalConfig.count || defaultConfig.count),
            videoSeconds: defaultConfig.videoSeconds,
            vquality: defaultConfig.vquality,
            videoGenerateAudio: globalConfig.videoGenerateAudio || defaultConfig.videoGenerateAudio,
            videoWatermark: globalConfig.videoWatermark || defaultConfig.videoWatermark,
        },
    );
    const result: AiConfig = {
        ...globalConfig,
        model,
        activeChannelId,
        imageChannelId,
        videoChannelId,
        textChannelId,
        audioChannelId,
        quality: defaults.quality ?? node.metadata?.quality ?? defaultConfig.quality,
        imageResolution: defaults.imageResolution ?? node.metadata?.imageResolution ?? defaultConfig.imageResolution ?? "",
        imageParameters: imageParametersRecord(defaults.imageParameters ?? nodeImageParametersText(node.metadata) ?? globalConfig.imageParameters),
        size: isPanoramaNodeType(node.type) ? PANORAMA_IMAGE_SIZE : defaults.size ?? node.metadata?.size ?? (mode === "video" ? globalConfig.videoSize || defaultConfig.videoSize : defaultConfig.size),
        ...(mode === "video" ? { videoSize: defaults.size ?? node.metadata?.size ?? globalConfig.videoSize ?? defaultConfig.videoSize } : {}),
        videoSeconds: defaults.videoSeconds ?? node.metadata?.seconds ?? defaultConfig.videoSeconds,
        vquality: defaults.vquality ?? node.metadata?.vquality ?? defaultConfig.vquality,
        videoMode: node.metadata?.mode || globalConfig.videoMode || defaultConfig.videoMode,
        videoNegativePrompt: node.metadata?.negativePrompt || globalConfig.videoNegativePrompt || defaultConfig.videoNegativePrompt,
        videoMultiShot: node.metadata?.multiShot || globalConfig.videoMultiShot || defaultConfig.videoMultiShot,
        videoShotType: node.metadata?.shotType || globalConfig.videoShotType || defaultConfig.videoShotType,
        videoGenerateAudio: defaults.videoGenerateAudio ?? node.metadata?.generateAudio ?? globalConfig.videoGenerateAudio ?? defaultConfig.videoGenerateAudio,
        videoCharacterOrientation: node.metadata?.characterOrientation || globalConfig.videoCharacterOrientation || defaultConfig.videoCharacterOrientation,
        videoWatermark: defaults.videoWatermark ?? node.metadata?.watermark ?? globalConfig.videoWatermark ?? defaultConfig.videoWatermark,
        audioVoice: node.metadata?.audioVoice || globalConfig.audioVoice || defaultConfig.audioVoice,
        audioFormat: node.metadata?.audioFormat || globalConfig.audioFormat || defaultConfig.audioFormat,
        audioSpeed: node.metadata?.audioSpeed || globalConfig.audioSpeed || defaultConfig.audioSpeed,
        audioInstructions: node.metadata?.audioInstructions || globalConfig.audioInstructions || defaultConfig.audioInstructions,
        audioMode: node.metadata?.audioMode || globalConfig.audioMode || defaultConfig.audioMode,
        count: defaults.count ?? String(node.metadata?.count || (mode === "image" ? globalConfig.canvasImageCount || globalConfig.count : globalConfig.count) || defaultConfig.count),
    };
    if (mode === "image" || mode === "video") return resolvedMediaConfig(result, mode);
    return result;
}

export function defaultMode(type: CanvasNodeData["type"]): CanvasNodeGenerationMode {
    return type === CanvasNodeType.Text ? "text" : type === CanvasNodeType.Video ? "video" : type === CanvasNodeType.Audio ? "audio" : "image";
}
