import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import { buildVideoConfig, normalizeVideoCount } from "@/shared/lib/video-settings-pure";
import { planVideoInput, validateVideoInput, type VideoInputPlan, type VideoInputRefs } from "@/shared/lib/video-input-plan";

export type VideoRequestSnapshot = {
    text: string;
    model: string;
    config: AiConfig;
    references: ReferenceImage[];
    firstFrame?: ReferenceImage | null;
    lastFrame?: ReferenceImage | null;
    videoReferences: ReferenceVideo[];
    audioReferences: ReferenceAudio[];
    taskCount: number;
    workflow?: boolean;
    operation: string;
};

export type VideoSnapshotIssue = { level: "error" | "warning"; message: string };

type VideoSnapshotBuildInput = {
    promptText: string;
    negativePromptText?: string;
    configValue: AiConfig;
    modelValue: string;
    refs?: VideoInputRefs;
    taskCountValue?: number;
    /** 画布节点显式模式/处理操作；工作台留空按模型能力选择默认模式。 */
    operation?: string;
    /** 显式工作流渠道标记，避免画布与工作台各自判断协议。 */
    workflow?: boolean;
    /** 画布视频允许仅凭参考素材提交；工作台仍要求提示词非空。 */
    requirePrompt?: boolean;
};

/**
 * 视频提交/重试的唯一规范请求快照：所有输入先经过 planVideoInput，
 * 有效引用、去重、模式与模型交集限额、有效参考时长、报价计数与最终 HTTP 配置完全一致，不静默截断或丢弃引用。
 */
export function buildVideoRequestSnapshot(input: VideoSnapshotBuildInput): { snapshot: VideoRequestSnapshot | null; issues: VideoSnapshotIssue[]; plan: VideoInputPlan } {
    const { configValue, modelValue } = input;
    const plan = planVideoInput(configValue, modelValue, input.refs || {}, {
        ...(input.operation !== undefined ? { operation: input.operation } : {}),
        ...(input.workflow !== undefined ? { workflow: input.workflow } : {}),
    });
    const text = input.promptText.trim();
    const negativePrompt = (input.negativePromptText ?? configValue.videoNegativePrompt ?? "").trim();
    const issues: VideoSnapshotIssue[] = [];
    if (plan.unusedMessage) issues.push({ level: "warning", message: plan.unusedMessage });
    const taskCount = normalizeVideoCount(input.taskCountValue ?? 1);
    const operation = plan.quoteOperation || plan.selectedOperation;
    const keepDraft = configValue.videoMode === "draft";
    const effectiveConfig = keepDraft || !operation ? { ...configValue, videoNegativePrompt: negativePrompt } : { ...configValue, videoNegativePrompt: negativePrompt, videoMode: operation };
    const normalizedConfig = buildVideoConfig(effectiveConfig, modelValue);

    if (plan.workflowSelected) {
        const errors = validateVideoInput(plan);
        if (errors.length) return { snapshot: null, issues: [...issues, ...errors.map((message) => ({ level: "error" as const, message }))], plan };
        return {
            snapshot: {
                text,
                model: modelValue,
                config: normalizedConfig,
                references: plan.effective.references,
                firstFrame: plan.effective.firstFrame,
                lastFrame: plan.effective.lastFrame,
                videoReferences: plan.effective.videoReferences,
                audioReferences: plan.effective.audioReferences,
                taskCount,
                workflow: true,
                operation,
            },
            issues,
            plan,
        };
    }

    if (input.requirePrompt !== false && !text) {
        return { snapshot: null, issues: [...issues, { level: "error", message: "请输入视频提示词" }], plan };
    }
    const errors = validateVideoInput(plan);
    if (errors.length) {
        return { snapshot: null, issues: [...issues, ...errors.map((message) => ({ level: "error" as const, message }))], plan };
    }
    return {
        snapshot: {
            text,
            model: modelValue,
            config: normalizedConfig,
            references: plan.effective.references,
            firstFrame: plan.effective.firstFrame,
            lastFrame: plan.effective.lastFrame,
            videoReferences: plan.effective.videoReferences,
            audioReferences: plan.effective.audioReferences,
            taskCount,
            operation,
        },
        issues,
        plan,
    };
}
