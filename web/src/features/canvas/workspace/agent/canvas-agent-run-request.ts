import type { AiConfig } from "@/shared/lib/model-config-pure";
import { catalogTextThinkingCapability } from "@/shared/lib/catalog-capability";
import type { CreateCanvasAgentRunInput } from "@/features/canvas/services/api/agent-run";
import type { CanvasAgentRetryContext, CanvasAgentRetryMediaSelection, CanvasAgentSkillSelection } from "@/shared/types/canvas";

/** 最小媒体选择字段白名单：重试只保存这些非敏感配置，不复制 Base64、凭据或授权。 */
const MEDIA_STRING_KEYS = ["logicalModelId", "channelId", "modelKey", "size", "quality", "vquality", "voice", "instructions", "audioFormat", "audioSpeed"] as const;

export function cloneRetryMediaSelection(raw: unknown): CanvasAgentRetryMediaSelection {
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
    const source = raw as Record<string, unknown>;
    const result: CanvasAgentRetryMediaSelection = {};
    for (const key of MEDIA_STRING_KEYS) {
        if (typeof source[key] === "string") result[key] = source[key] as string;
    }
    if (typeof source.seconds === "number" && Number.isFinite(source.seconds)) result.seconds = source.seconds;
    if (typeof source.generateAudio === "boolean") result.generateAudio = source.generateAudio;
    return result;
}

/** 正常发送与重试共用的唯一请求构造：只根据已冻结的最小快照加上新的幂等键与画布版本生成 Run 输入。 */
export function buildCanvasAgentRunInputFromRetryContext(input: {
    conversationId: string;
    projectId: string;
    retry: CanvasAgentRetryContext;
    expectedRevision?: number;
    idempotencyKey: string;
}): CreateCanvasAgentRunInput {
    const { retry } = input;
    return {
        conversationId: input.conversationId,
        projectId: input.projectId,
        prompt: retry.prompt,
        references: retry.references.map((reference) => ({
            id: reference.id,
            type: reference.type,
            ...(reference.title !== undefined ? { title: reference.title } : {}),
            ...(reference.label !== undefined ? { label: reference.label } : {}),
        })),
        selectedNodeIds: [...retry.selectedNodeIds],
        selectedSkillIds: retry.skills.map((skill) => ({ id: skill.id, name: skill.name, source: skill.source })),
        modelSelection: {
            ...(retry.logicalModelId ? { logicalModelId: retry.logicalModelId } : {}),
            ...(retry.channelId ? { channelId: retry.channelId } : {}),
            ...(retry.modelKey ? { modelKey: retry.modelKey } : {}),
            ...(retry.textModel ? { textModel: retry.textModel } : {}),
            ...(retry.textChannelId ? { textChannelId: retry.textChannelId } : {}),
            media: {
                image: cloneRetryMediaSelection(retry.media.image),
                video: cloneRetryMediaSelection(retry.media.video),
                audio: cloneRetryMediaSelection(retry.media.audio),
            },
        },
        ...(retry.textModel ? { textModel: retry.textModel } : {}),
        ...(retry.textChannelId ? { textChannelId: retry.textChannelId } : {}),
        ...(retry.textThinkingLevel ? { textThinkingLevel: retry.textThinkingLevel } : {}),
        ...(retry.maxCredits !== undefined ? { maxCredits: retry.maxCredits } : {}),
        ...(retry.maxSteps !== undefined ? { maxSteps: retry.maxSteps } : {}),
        ...(retry.maxGenerationTasks !== undefined ? { maxGenerationTasks: retry.maxGenerationTasks } : {}),
        ...(retry.maxVideoSeconds !== undefined ? { maxVideoSeconds: retry.maxVideoSeconds } : {}),
        ...(retry.enableVideoAnalysis !== undefined ? { enableVideoAnalysis: retry.enableVideoAnalysis } : {}),
        ...(input.expectedRevision !== undefined && input.expectedRevision > 0 ? { expectedRevision: input.expectedRevision } : {}),
        idempotencyKey: input.idempotencyKey,
    };
}

function sanitizeSkill(raw: unknown): CanvasAgentSkillSelection | null {
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
    const source = raw as Record<string, unknown>;
    if (typeof source.id !== "string" || !source.id.trim() || typeof source.name !== "string") return null;
    if (source.source !== "system" && source.source !== "user") return null;
    return { id: source.id, name: source.name, source: source.source };
}

/** 校验并重整持久化/远端返回的重试快照，丢弃未知字段与损坏条目。 */
export function sanitizeCanvasAgentRetryContext(raw: unknown): CanvasAgentRetryContext | null {
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
    const source = raw as Record<string, unknown>;
    if (typeof source.prompt !== "string" || typeof source.textModel !== "string" || typeof source.textChannelId !== "string") return null;
    const references = Array.isArray(source.references)
        ? source.references.flatMap((item) => {
            if (!item || typeof item !== "object" || Array.isArray(item)) return [];
            const reference = item as Record<string, unknown>;
            if (typeof reference.id !== "string" || !reference.id || typeof reference.type !== "string" || !reference.type) return [];
            return [{
                id: reference.id,
                type: reference.type,
                ...(typeof reference.title === "string" ? { title: reference.title } : {}),
                ...(typeof reference.label === "string" ? { label: reference.label } : {}),
            }];
        })
        : [];
    const skills = Array.isArray(source.skills) ? source.skills.map(sanitizeSkill).filter((skill): skill is CanvasAgentSkillSelection => Boolean(skill)) : [];
    const media = source.media && typeof source.media === "object" && !Array.isArray(source.media) ? source.media as Record<string, unknown> : {};
    const optionalString = (key: string) => (typeof source[key] === "string" && (source[key] as string).length ? { [key]: source[key] as string } : {});
    const optionalNumber = (key: string) => (typeof source[key] === "number" && Number.isFinite(source[key] as number) ? { [key]: source[key] as number } : {});
    return {
        prompt: source.prompt,
        references,
        selectedNodeIds: Array.isArray(source.selectedNodeIds) ? source.selectedNodeIds.filter((item): item is string => typeof item === "string") : [],
        skills,
        skillsSelected: source.skillsSelected === true,
        textModel: source.textModel,
        textChannelId: source.textChannelId,
        ...optionalString("textThinkingLevel"),
        ...optionalString("logicalModelId"),
        ...optionalString("channelId"),
        ...optionalString("modelKey"),
        media: {
            image: cloneRetryMediaSelection(media.image),
            video: cloneRetryMediaSelection(media.video),
            audio: cloneRetryMediaSelection(media.audio),
        },
        ...optionalNumber("maxCredits"),
        ...optionalNumber("maxSteps"),
        ...optionalNumber("maxGenerationTasks"),
        ...optionalNumber("maxVideoSeconds"),
        ...(typeof source.enableVideoAnalysis === "boolean" ? { enableVideoAnalysis: source.enableVideoAnalysis } : {}),
    };
}

function hasModel(channels: AiConfig["publicChannels"], model: string, channelId?: string) {
    const matches = (channel: AiConfig["publicChannels"][number]) => Boolean(
        channel.models?.includes(model) || channel.modelCosts?.some((cost) => cost.model === model && cost.available !== false),
    );
    if (channelId) {
        const channel = channels.find((item) => item.id === channelId);
        return Boolean(channel && matches(channel));
    }
    return channels.some(matches);
}

function hasLogicalModel(channels: AiConfig["publicChannels"], logicalModelId: string) {
    return channels.some((channel) => channel.id === logicalModelId || channel.modelCosts?.some((cost) => cost.logicalModelId === logicalModelId && cost.available !== false));
}

/** 重试前依据当前可用模型/渠道/思考能力复核快照；失效时明确返回原因，绝不回落到当前默认值。 */
export function validateCanvasAgentRetryModels(retry: CanvasAgentRetryContext, config: AiConfig): string | null {
    const channels = config.publicChannels || [];
    if (!retry.textModel.trim()) return "原消息缺少文本模型选择，无法重新生成";
    if (channels.length && !hasModel(channels, retry.textModel, retry.textChannelId || retry.channelId || undefined)) {
        return `原文本模型「${retry.textModel}」已不可用，请重新发送`;
    }
    const capability = catalogTextThinkingCapability(config, retry.textModel, retry.textChannelId || retry.channelId || undefined);
    const savedLevel = (retry.textThinkingLevel || "").trim().toLowerCase();
    if (savedLevel && savedLevel !== "off" && !capability.levels.includes(savedLevel)) {
        return "原思考档位已不受当前模型支持，请重新发送";
    }
    if (channels.length) {
        const mediaLabels: Array<[keyof CanvasAgentRetryContext["media"], string]> = [["image", "图片"], ["video", "视频"], ["audio", "音频"]];
        for (const [kind, label] of mediaLabels) {
            const selection = retry.media[kind];
            if (selection.channelId && !channels.some((channel) => channel.id === selection.channelId)) {
                return `原${label}渠道已不可用，请重新发送`;
            }
            if (selection.modelKey && !hasModel(channels, selection.modelKey, selection.channelId || undefined)) {
                return `原${label}模型「${selection.modelKey}」已不可用，请重新发送`;
            }
            if (selection.logicalModelId && !hasLogicalModel(channels, selection.logicalModelId)) {
                return `原${label}模型已不可用，请重新发送`;
            }
        }
    }
    return null;
}
