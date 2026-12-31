import { z } from "zod";

import { parseImageParameters } from "@/shared/lib/image-parameters";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import type { ImageParameterValue } from "@/shared/types/image-capability";

/**
 * 生成配置持久化 schema（zod 硬切校验）：
 * - 只接受当前有效字段，zod 默认剔除未知字段（不存在本地渠道兼容字段）；
 * - 不做旧值换算/回填；
 * - 缺失或类型非法的字段回退 defaultConfig 默认值，保证 UI 始终拿到完整配置。
 */

const publicChannelSchema = z.object({ id: z.string().optional() }).catchall(z.unknown());
const imageParameterValueSchema = z.union([z.string(), z.number().finite(), z.boolean()]);
/** 强类型图片扩展参数字典；兼容读取历史已序列化的 JSON 字符串并保留原生 boolean/number/string。 */
const imageParametersSchema = z.preprocess((raw) => {
    if (typeof raw === "string") return parseImageParameters(raw);
    return raw;
}, z.record(z.string(), imageParameterValueSchema));

const aiConfigSchema = z
    .object({
        model: z.string(),
        imageModel: z.string(),
        videoModel: z.string(),
        textModel: z.string(),
        audioModel: z.string(),
        audioVoice: z.string(),
        audioFormat: z.string(),
        audioSpeed: z.string(),
        audioInstructions: z.string(),
        audioMode: z.string().optional(),
        audioLanguage: z.string().optional(),
        audioDialect: z.string().optional(),
        transparentBackground: z.string().optional(),
        videoSeconds: z.string(),
        videoMode: z.string(),
        videoNegativePrompt: z.string(),
        videoMultiShot: z.string(),
        videoShotType: z.string(),
        videoMultiPrompt: z.array(z.object({ prompt: z.string(), duration: z.string() })),
        videoElementList: z.array(z.unknown()),
        vquality: z.string(),
        videoGenerateAudio: z.string(),
        videoWatermark: z.string(),
        videoPromptExtend: z.string().optional(),
        videoOutputFormat: z.string().optional(),
        videoCameraFixed: z.string().optional(),
        videoReturnLastFrame: z.string().optional(),
        fpsBand: z.string().optional(),
        videoCharacterOrientation: z.string(),
        systemPrompt: z.string(),
        models: z.array(z.string()),
        imageModels: z.array(z.string()),
        videoModels: z.array(z.string()),
        textModels: z.array(z.string()),
        audioModels: z.array(z.string()),
        quality: z.string(),
        imageResolution: z.string().optional(),
        imageParameters: imageParametersSchema,
        imageOutputFormat: z.string().optional(),
        size: z.string(),
        videoSize: z.string(),
        count: z.string(),
        canvasImageCount: z.string(),
        systemPrompts: z.object({
            image: z.string(),
            video: z.string(),
            text: z.string(),
            workflow: z.string(),
            workflowAgent: z.string(),
        }),
        publicChannels: z.array(publicChannelSchema),
        activeChannelId: z.string(),
        imageChannelId: z.string(),
        videoChannelId: z.string(),
        textChannelId: z.string(),
        audioChannelId: z.string(),
    })
    .partial();

const persistedConfigSchema = z
    .object({
        state: z.object({ config: aiConfigSchema.optional() }).optional(),
    })
    .passthrough();

/** 解析持久化配置（仅接受 zustand persist 的 { state: { config } } 包装）；zod schema 只保留当前字段。 */
export function parsePersistedAiConfig(raw: unknown): AiConfig {
    const parsed = persistedConfigSchema.safeParse(raw);
    const candidate = parsed.success ? (parsed.data.state?.config ?? {}) : {};
    const config = { ...defaultConfig, ...candidate } as AiConfig;
    config.systemPrompts = { ...defaultConfig.systemPrompts, ...(candidate.systemPrompts || {}) };
    config.imageParameters = { ...(candidate.imageParameters || {}) } as Record<string, ImageParameterValue>;
    config.videoMultiPrompt = candidate.videoMultiPrompt?.length ? candidate.videoMultiPrompt : defaultConfig.videoMultiPrompt;
    config.videoElementList = candidate.videoElementList?.length ? (candidate.videoElementList as AiConfig["videoElementList"]) : defaultConfig.videoElementList;
    return config;
}

/** 仅序列化当前有效配置字段；zod schema 会剔除任何未知/旧字段。 */
export function serializePersistedAiConfig(config: AiConfig): Record<string, unknown> {
    return aiConfigSchema.parse(config) as Record<string, unknown>;
}

/** 远端/表单配置 patch 按当前 schema 过滤未知字段（不做旧字段映射）。 */
export function sanitizeModelConfigPatch(raw: unknown): Partial<AiConfig> {
    const parsed = aiConfigSchema.safeParse(raw);
    return parsed.success ? (parsed.data as Partial<AiConfig>) : {};
}
