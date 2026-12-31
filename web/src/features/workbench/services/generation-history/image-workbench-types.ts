import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasImageTask } from "@/shared/api/image";
import type { ReferenceImage } from "@/shared/types/image";
import type { CanvasDeliveryReceipt } from "@/shared/types/canvas";

export type GeneratedImage = {
    id: string;
    dataUrl: string;
    storageKey?: string;
    durationMs: number;
    width: number;
    height: number;
    bytes: number;
    mimeType?: string;
    deliveryReceipt?: CanvasDeliveryReceipt;
};

export type GenerationResult = {
    id: string;
    taskLogId?: string;
    status: "pending" | "success" | "failed";
    createdAt: number;
    prompt: string;
    model: string;
    config: GenerationLogConfig;
    references: ReferenceImage[];
    image?: GeneratedImage;
    error?: string;
    durationMs?: number;
    workflowId?: string;
    workflowName?: string;
    workflowInputs?: Record<string, unknown>;
    workflowTaskId?: string;
    taskBackend?: "account" | "workflow";
    task?: CanvasImageTask;
    progress?: number;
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
    durationMs: number;
    successCount: number;
    failCount: number;
    imageCount: number;
    size: string;
    quality: string;
    status: "生成中" | "成功" | "失败";
    images: GeneratedImage[];
    thumbnails: string[];
    errors: string[];
    errorDetails?: string[];
    categoryIds: string[];
    workflowId?: string;
    workflowName?: string;
    workflowInputs?: Record<string, unknown>;
    workflowTaskId?: string;
    taskBackend?: "account" | "workflow";
    task?: CanvasImageTask;
    lastPolledAt?: number;
};

export type GenerationLogConfig = Pick<
    AiConfig,
    "model" | "imageModel" | "activeChannelId" | "imageChannelId" | "quality" | "size" | "count"
> &
    Partial<Pick<AiConfig, "imageResolution" | "imageParameters" | "imageOutputFormat" | "workflowFieldValues">>;
export type RequestSnapshot = { text: string; requestConfig: AiConfig; displayConfig: GenerationLogConfig; references: ReferenceImage[]; workflow?: boolean };
export type GenerationCategory = { id: string; name: string; createdAt: number };
export type ResultViewMode = "all" | "category";
export type WorkflowPollContext = { token: string; signal: AbortSignal };

export type UpdateAiConfig = <K extends keyof AiConfig>(key: K, value: AiConfig[K]) => void;