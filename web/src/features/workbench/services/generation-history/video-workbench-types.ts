import type { VideoResponse } from "@/shared/api/video";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import type { CanvasDeliveryReceipt } from "@/shared/types/canvas";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";

export type GeneratedVideo = {
    id: string;
    url: string;
    storageKey: string;
    durationMs: number;
    width: number;
    height: number;
    bytes: number;
    mimeType: string;
    deliveryReceipt?: CanvasDeliveryReceipt;
};

export type GenerationResult = {
    id: string;
    status: "pending" | "stopping" | "stopped" | "success" | "failed";
    taskLogId?: string;
    createdAt: number;
    prompt: string;
    negativePrompt?: string;
    model: string;
    config: GenerationLogConfig;
    references: ReferenceImage[];
    firstFrame?: ReferenceImage | null;
    lastFrame?: ReferenceImage | null;
    videoReferences: ReferenceVideo[];
    audioReferences: ReferenceAudio[];
    taskCount?: number;
    durationMs?: number;
    progress?: number;
    task?: VideoResponse;
    video?: GeneratedVideo;
    requestBody?: string;
    error?: string;
    errorDiagnostics?: string;
    lastPolledAt?: number;
};

export type GenerationLog = {
    id: string;
    createdAt: number;
    title: string;
    prompt: string;
    time: string;
    model: string;
    config: GenerationLogConfig;
    references: ReferenceImage[];
    firstFrame?: ReferenceImage | null;
    lastFrame?: ReferenceImage | null;
    videoReferences: ReferenceVideo[];
    audioReferences: ReferenceAudio[];
    taskCount?: number;
    durationMs: number;
    status: "生成中" | "停止中" | "已停止" | "成功" | "失败";
    taskBackend?: "account" | "workflow";
    task?: VideoResponse;
    video?: GeneratedVideo;
    requestBody?: string;
    error?: string;
    errorDiagnostics?: string;
    lastPolledAt?: number;
};

export type GenerationLogConfig = Pick<
    AiConfig,
    | "activeChannelId"
    | "videoChannelId"
    | "model"
    | "videoModel"
    | "size"
    | "vquality"
    | "videoSeconds"
    | "videoMode"
    | "videoNegativePrompt"
    | "videoMultiShot"
    | "videoShotType"
    | "videoMultiPrompt"
    | "videoElementList"
    | "videoGenerateAudio"
    | "videoWatermark"
    | "videoPromptExtend"
    | "videoOutputFormat"
    | "videoCameraFixed"
    | "videoReturnLastFrame"
    | "videoCharacterOrientation"
>;

export type UpdateAiConfig = <K extends keyof AiConfig>(key: K, value: AiConfig[K]) => void;
export type AssetPickerTarget = "general" | "image" | "video" | "audio" | "firstFrame" | "lastFrame" | "element";
export type WorkflowPollContext = { token: string; signal: AbortSignal };
export type VideoTaskRun = { id: string; controller: AbortController; backend?: GenerationLog["taskBackend"]; submission?: Promise<GenerationLog>; poll?: Promise<void>; settledLog?: GenerationLog; stopping?: boolean };
