import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeData } from "@/shared/types/canvas";
import type { ReferenceImage } from "@/shared/types/image";
import { buildVideoRequestSnapshot, type VideoRequestSnapshot, type VideoSnapshotIssue } from "@/shared/lib/video-request-snapshot";
import { planVideoInput, type VideoInputPlan, type VideoInputRefs } from "@/shared/lib/video-input-plan";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import type { NodeGenerationContext } from "./components/canvas-node-generation";
import { canvasVideoOperation } from "./utils/canvas-video-reference-mode";

type CanvasVideoSnapshotResult = {
    snapshot: VideoRequestSnapshot | null;
    issues: VideoSnapshotIssue[];
    plan: VideoInputPlan;
    rawOperation: string;
    operation: string;
};

function canvasVideoInputRefs(context: NodeGenerationContext | null, referenceImages?: ReferenceImage[]): VideoInputRefs {
    return {
        references: referenceImages ?? context?.referenceImages ?? [],
        firstFrame: context?.firstFrame || null,
        lastFrame: context?.lastFrame || null,
        videoReferences: context?.referenceVideos || [],
        audioReferences: context?.referenceAudios || [],
    };
}

/**
 * 画布视频唯一规范快照入口：首次提交、草稿升级与失败重试都从这里进入共享 buildVideoRequestSnapshot，
 * 与工作台共用同一模式支持/限额/去重/顺序/有效时长/未参与引用提示与最终 HTTP 配置。
 */
export function buildCanvasVideoSnapshot(input: {
    config: AiConfig;
    node?: CanvasNodeData;
    context: NodeGenerationContext | null;
    workflow: boolean;
    prompt: string;
    operationOverride?: string;
    referenceImages?: ReferenceImage[];
    requirePrompt?: boolean;
}): CanvasVideoSnapshotResult {
    const refs = canvasVideoInputRefs(input.context, input.referenceImages);
    const references = refs.references || [];
    const rawOperation =
        input.operationOverride ||
        canvasVideoOperation(input.node, {
            textCount: 0,
            imageCount: input.context?.imageCount ?? references.length,
            referenceImageCount: references.length,
            videoCount: input.context?.videoCount ?? 0,
            audioCount: input.context?.audioCount ?? 0,
            characterCount: 0,
        }) ||
        "";
    const result = buildVideoRequestSnapshot({
        promptText: input.prompt,
        configValue: input.config,
        modelValue: input.config.model,
        refs,
        taskCountValue: 1,
        operation: rawOperation,
        workflow: input.workflow,
        requirePrompt: input.requirePrompt ?? false,
    });
    return {
        ...result,
        rawOperation,
        operation: result.snapshot?.operation || result.plan.quoteOperation || result.plan.selectedOperation,
    };
}

/** 画布面板视频输入计划：直接使用面板的原始有效候选，保留切模式后可找回的草稿并提示未参与引用。 */
export function planCanvasVideoPanelInput(
    config: AiConfig,
    model: string,
    node: CanvasNodeData | undefined,
    base: {
        references: Array<{
            kind: string;
            role?: string;
            nodeId?: string;
            bindingId?: string;
            title?: string;
            storageKey?: string;
            url?: string;
            dataUrl?: string;
            durationMs?: number;
        }>;
    },
    operation: string,
): VideoInputPlan {
    const imageRef = (item: (typeof base.references)[number], role?: "reference"): ReferenceImage => ({
        id: item.nodeId || item.bindingId || item.storageKey || item.title || "image",
        name: item.title || item.nodeId || "image",
        type: "image/*",
        dataUrl: item.dataUrl || "",
        ...(item.url ? { url: item.url } : {}),
        ...(item.storageKey ? { storageKey: item.storageKey } : {}),
        ...(role ? { role } : {}),
    });
    const refs: VideoInputRefs = {
        references: base.references.filter((item) => item.kind === "image" && item.role === "reference").map((item) => imageRef(item, "reference")),
        firstFrame: (() => {
            const item = base.references.find((candidate) => candidate.kind === "image" && candidate.role === "first-frame");
            return item ? imageRef(item) : null;
        })(),
        lastFrame: (() => {
            const item = base.references.find((candidate) => candidate.kind === "image" && candidate.role === "last-frame");
            return item ? imageRef(item) : null;
        })(),
        videoReferences: base.references
            .filter((item) => item.kind === "video")
            .map(
                (item): ReferenceVideo => ({
                    id: item.nodeId || item.bindingId || item.storageKey || "video",
                    name: item.title || item.nodeId || "video",
                    type: "video/mp4",
                    url: item.url || "",
                    ...(item.storageKey ? { storageKey: item.storageKey } : {}),
                    ...(item.durationMs !== undefined ? { durationMs: item.durationMs } : {}),
                }),
            ),
        audioReferences: base.references
            .filter((item) => item.kind === "audio")
            .map(
                (item): ReferenceAudio => ({
                    id: item.nodeId || item.bindingId || item.storageKey || "audio",
                    name: item.title || item.nodeId || "audio",
                    type: "audio/mpeg",
                    url: item.url || "",
                    ...(item.storageKey ? { storageKey: item.storageKey } : {}),
                    ...(item.durationMs !== undefined ? { durationMs: item.durationMs } : {}),
                }),
            ),
    };
    const selectedOperation = operation || canvasVideoOperation(node, {
        textCount: 0,
        imageCount: base.references.filter((item) => item.kind === "image").length,
        referenceImageCount: refs.references?.length || 0,
        videoCount: refs.videoReferences?.length || 0,
        audioCount: refs.audioReferences?.length || 0,
        characterCount: 0,
    }) || "";
    return planVideoInput(config, model, refs, { operation: selectedOperation });
}
