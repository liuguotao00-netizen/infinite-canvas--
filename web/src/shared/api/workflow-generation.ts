
import { requestResponse } from "@/shared/api/client";
import { readFileAsDataUrl } from "@/shared/lib/image-utils";
import { createGenerationTask, getGenerationTask, mediaFromGenerationTask, withTaskProvider, type CreateTaskBody, type CreateTaskResult, type GenerationTask } from "@/shared/api/generation-task/generation-task";
import { logicalModelIDForConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus } from "@/shared/lib/generation-task-status";

type WorkflowCapability = "image" | "video" | "audio";

type WorkflowRunInput = {
    channelId: string;
    modelKey: string;
    /** 可选当前配置（仅用于解析系统渠道模型目录与 logicalModelId）。 */
    config?: AiConfig;
    expectedCapability: WorkflowCapability;
    prompt: string;
    /** 视频工作台用 CreateTask type "video"；画布用 canvas_video。 */
    surface?: "canvas" | "workbench";
    systemPrompt?: string;
    fieldValues?: Record<string, unknown>;
    referenceImages?: string[];
    referenceVideos?: string[];
    referenceAudios?: string[];
    mask?: string;
    size?: string;
    quality?: string;
    transparentBackground?: boolean;
    count?: number;
    videoSeconds?: string;
    vquality?: string;
    videoGenerateAudio?: boolean;
    videoWatermark?: boolean;
    audioVoice?: string;
    audioFormat?: string;
    audioSpeed?: number;
    audioInstructions?: string;
    source?: string;
    sourceId?: string;
    nodeId?: string;
    clientTaskId?: string;
    idempotencyKey?: string;
};

export type WorkflowGenerationTask = {
    id: string;
    status: "queued" | "running" | "succeeded" | "failed" | "cancelled";
    progress: number;
    urls?: string[];
    error?: string;
    /** 计费状态、上游取消状态与任务事实原样透传，供调用方展示“待核对/退款中”等真实结算语义。 */
    billing?: GenerationTask["billing"];
    providerCancelStatus?: GenerationTask["providerCancelStatus"];
    taskFacts?: GenerationTask["taskFacts"];
};

class WorkflowRequestError extends Error {
    status?: number;
    retryable: boolean;

    constructor(message: string, status?: number, retryable = false) {
        super(message);
        this.name = "WorkflowRequestError";
        this.status = status;
        this.retryable = retryable;
    }
}


function isRetryableWorkflowStatus(status?: number) {
    return status === undefined || status === 408 || status === 429 || status >= 500;
}

export function isRetryableWorkflowError(error: unknown) {
    if (error instanceof WorkflowRequestError) return error.retryable;
    if (error instanceof TypeError) return true;
    return error instanceof Error && /(?:失败|status|接口连接失败)[：:\s]*(408|429|5\d\d)\b|接口连接失败|网络请求失败/i.test(error.message);
}

export function isWorkflowTaskId(id?: string) {
    return Boolean(id && /^wf-(?:image|video|audio)-/i.test(id));
}

function throwIfAborted(signal?: AbortSignal) {
    if (signal?.aborted) {
        const reason = signal.reason;
        if (reason instanceof Error) throw reason;
        throw new DOMException("已停止等待", "AbortError");
    }
}

function asWorkflowError(error: unknown): never {
    if (error instanceof WorkflowRequestError) throw error;
    if (error instanceof DOMException && error.name === "AbortError") throw error;
    if (error instanceof Error && error.name === "AbortError") throw error;
    const message = error instanceof Error ? error.message : "工作流请求失败";
    const statusMatch = message.match(/\b(408|429|5\d\d)\b/);
    const status = statusMatch ? Number(statusMatch[1]) : undefined;
    throw new WorkflowRequestError(message, status, error instanceof TypeError || isRetryableWorkflowStatus(status) || /接口连接失败|网络/.test(message));
}

function taskTypeFor(input: WorkflowRunInput): CreateTaskBody["type"] {
    if (input.expectedCapability === "image") return "canvas_image";
    if (input.expectedCapability === "audio") return "canvas_audio";
    return input.surface === "workbench" ? "video" : "canvas_video";
}

function generationInput(input: WorkflowRunInput): Record<string, unknown> {
    const body: Record<string, unknown> = {};
    const assign = (key: string, value: unknown) => {
        if (value === undefined || value === "") return;
        body[key] = value;
    };
    assign("systemPrompt", input.systemPrompt);
    if (input.fieldValues && Object.keys(input.fieldValues).length) body.fieldValues = input.fieldValues;
    if (input.referenceImages?.length) body.referenceImages = input.referenceImages;
    if (input.referenceVideos?.length) body.referenceVideos = input.referenceVideos;
    if (input.referenceAudios?.length) body.referenceAudios = input.referenceAudios;
    assign("mask", input.mask);
    assign("size", input.size);
    assign("quality", input.quality);
    if (input.transparentBackground) body.transparentBackground = true;
    if (typeof input.count === "number") body.count = input.count;
    assign("videoSeconds", input.videoSeconds);
    assign("vquality", input.vquality);
    if (typeof input.videoGenerateAudio === "boolean") body.videoGenerateAudio = input.videoGenerateAudio;
    if (typeof input.videoWatermark === "boolean") body.videoWatermark = input.videoWatermark;
    assign("audioVoice", input.audioVoice);
    assign("audioFormat", input.audioFormat);
    if (typeof input.audioSpeed === "number") body.audioSpeed = input.audioSpeed;
    assign("audioInstructions", input.audioInstructions);
    return body;
}

function workflowConfigGeneration(generation: Record<string, unknown>) {
    const options = { ...generation };
    delete options.referenceImages;
    delete options.referenceVideos;
    delete options.referenceAudios;
    delete options.mask;
    delete options.fieldValues;
    return options;
}

function taskErrorMessage(value: unknown) {
    if (typeof value === "string") return value.trim();
    if (value && typeof value === "object" && "message" in value) return String((value as { message?: unknown }).message || "").trim();
    return "";
}

function workflowTaskFromCreateResult(result: CreateTaskResult): WorkflowGenerationTask {
    const task = result?.task;
    const raw = String(task?.status || "queued").trim().toLowerCase();
    const success = generationTaskCompletedStatus(raw);
    const cancelled = generationTaskStoppedStatus(raw);
    const failed = generationTaskFailedStatus(raw);
    const status: WorkflowGenerationTask["status"] = success ? "succeeded" : cancelled ? "cancelled" : failed ? "failed" : raw === "running" || raw === "processing" ? "running" : "queued";
    const urls = task ? mediaFromGenerationTask(task).urls : [];
    const error = taskErrorMessage(task?.error);
    const progress = Number(task?.progress);
    return {
        id: String(task?.id || ""),
        status,
        progress: Number.isFinite(progress) ? progress : status === "succeeded" ? 100 : 0,
        ...(urls.length ? { urls } : {}),
        ...(error ? { error } : status === "failed" ? { error: "工作流运行失败" } : {}),
        ...(task?.billing ? { billing: task.billing } : {}),
        ...(task?.providerCancelStatus ? { providerCancelStatus: task.providerCancelStatus } : {}),
        ...(task?.taskFacts ? { taskFacts: task.taskFacts } : {}),
    };
}

export async function submitWorkflowTask(input: WorkflowRunInput, signal?: AbortSignal) {
    throwIfAborted(signal);
    const modelKey = input.modelKey.trim();
    if (!modelKey) throw new WorkflowRequestError("请重新选择模型配置");
    const scoped = input.config
        ? {
            ...input.config,
            model: modelKey,
            ...(input.expectedCapability === "video" ? { videoModel: modelKey } : {}),
            ...(input.expectedCapability === "image" ? { imageModel: modelKey } : {}),
            ...(input.expectedCapability === "audio" ? { audioModel: modelKey } : {}),
            ...(input.channelId ? { activeChannelId: input.channelId } : {}),
        }
        : undefined;
    const logicalModelId = scoped ? logicalModelIDForConfig(scoped, modelKey, input.channelId) : "";
    if (!input.channelId.trim() && !logicalModelId) {
        throw new WorkflowRequestError("请重新选择模型配置");
    }
    try {
        const generation = generationInput(input);
        const providerGeneration = workflowConfigGeneration(generation);
        const config = scoped
            ? withTaskProvider(scoped, modelKey, providerGeneration)
            : { ...providerGeneration, channelId: input.channelId, model: modelKey };
        const created = await createGenerationTask({
            type: taskTypeFor(input),
            operation: input.expectedCapability,
            prompt: input.prompt,
            ...(logicalModelId ? { logicalModelId } : {}),
            source: input.source,
            sourceId: input.sourceId,
            nodeId: input.nodeId,
            clientTaskId: input.clientTaskId,
            ...(input.idempotencyKey ? { idempotencyKey: input.idempotencyKey } : {}),
            input: {
                ...generation,
                config,
            },
        });
        throwIfAborted(signal);
        return workflowTaskFromCreateResult(created);
    } catch (error) {
        asWorkflowError(error);
    }
}

export async function getWorkflowTask(id: string, signal?: AbortSignal) {
    throwIfAborted(signal);
    try {
        const current = await getGenerationTask(id, signal);
        throwIfAborted(signal);
        return workflowTaskFromCreateResult(current);
    } catch (error) {
        asWorkflowError(error);
    }
}

export { comfyOutputStorageKey } from "@/shared/lib/comfy-storage-key";

/** ComfyUI 本机 Bridge 地址：显式环境变量优先；仅本机 localhost 开发环境回退默认端口，生产不硬编码内网地址。 */
function comfyBridgeBaseUrl() {
    const configured = import.meta.env.VITE_COMFY_BRIDGE_URL?.trim();
    if (configured) return configured.replace(/\/+$/, "");
    if (typeof window !== "undefined" && ["localhost", "127.0.0.1", "[::1]"].includes(window.location.hostname)) return "http://127.0.0.1:8189";
    return "";
}

function isComfyLocalMediaUrl(url: string) {
    try {
        const parsed = new URL(url);
        return parsed.protocol === "http:" && parsed.hostname === "127.0.0.1" && (parsed.port === "8188" || parsed.port === "8189");
    } catch {
        return false;
    }
}



/** 运行工作流任务：使用 p-retry 固定间隔轮询，AbortSignal 立即取消。 */


export async function workflowMediaSource(url: string, provider?: "runninghub" | "comfyui"): Promise<string> {
    const comfy = provider === "comfyui" || isComfyLocalMediaUrl(url);
    if (/^https:\/\//i.test(url) || (!comfy && url.startsWith("data:"))) return url;
    if (!url) throw new Error("工作流素材地址为空");
    const response = await requestResponse(url);
    if (!response.ok) throw new Error(`读取工作流素材失败：${response.status}`);
    const blob = await response.blob();
    if (comfy && provider === "comfyui") {
        const baseUrl = comfyBridgeBaseUrl();
        if (!baseUrl) throw new Error("ComfyUI 本机 Bridge 地址未配置（VITE_COMFY_BRIDGE_URL），生产环境需显式配置桥接地址");
        const uploaded = await requestResponse(`${baseUrl}/upload`, { method: "POST", headers: { "Content-Type": blob.type || "video/mp4" }, body: blob });
        const filename = await uploaded.text();
        if (!uploaded.ok) throw new Error(filename || "ComfyUI 参考视频上传失败");
        return filename;
    }
    return readFileAsDataUrl(new File([blob], "workflow-media", { type: blob.type }), "读取素材失败：workflow-media");
}
