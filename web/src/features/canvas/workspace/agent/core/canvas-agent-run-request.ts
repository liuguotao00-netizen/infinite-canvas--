import type { AiConfig } from "@/shared/lib/model-config-pure";
import { catalogTextThinkingCapability } from "@/shared/lib/catalog-capability";
import {
    cloneRetryMediaSelection,
    sanitizeCanvasAgentRetryContext,
} from "@/features/canvas/lib/canvas-agent-session-storage";
import type { CreateCanvasAgentRunInput } from "@/features/canvas/services/api/agent-run";
import type { CanvasAgentRetryContext } from "@/shared/types/canvas";
import type { KnowledgeRunConfig } from "@/shared/types/knowledge";

export { cloneRetryMediaSelection, sanitizeCanvasAgentRetryContext };

/** 正常发送与重试共用的唯一请求构造：只根据已冻结的最小快照加上新的幂等键与画布版本生成 Run 输入。 */
export function buildCanvasAgentRunInputFromRetryContext(input: {
    conversationId: string;
    projectId: string;
    retry: CanvasAgentRetryContext;
    knowledge?: KnowledgeRunConfig;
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
        pinnedSkillIds: [...retry.pinnedSkillIds],
        ...(input.knowledge ? { knowledge: input.knowledge } : {}),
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
