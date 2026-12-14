import { readFileAsDataUrl } from "@/lib/image-utils";
import { createGenerationTask, getGenerationTask, logicalModelIdForConfig, withTaskProvider, type CreateTaskBody, type CreateTaskResult } from "@/services/api/generation-task";
import { resolveChannelMode, withResolvedChannelMode, type AiConfig } from "@/stores/use-config-store";

export type WorkflowCapability = "image" | "video" | "audio";

export type WorkflowRunInput = {
    channelId: string;
    modelKey: string;
    /** 传入后按渠道判断系统 / 本地直连，本地不报价、config 不带 channelId。 */
    config?: AiConfig;
    channelMode?: "remote" | "local";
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
    videoQuality?: string;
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
};

export type WorkflowGenerationTask = {
    id: string;
    status: "queued" | "running" | "succeeded" | "failed";
    progress: number;
    urls?: string[];
    error?: string;
};

export class WorkflowRequestError extends Error {
    status?: number;
    retryable: boolean;

    constructor(message: string, status?: number, retryable = false) {
        super(message);
        this.name = "WorkflowRequestError";
        this.status = status;
        this.retryable = retryable;
    }
}

const workflowSuccessStatuses = new Set(["succeeded", "completed", "success", "complete", "done"]);
const workflowFailureStatuses = new Set(["failed", "fail", "error", "cancelled", "canceled"]);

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
    assign("seconds", input.videoSeconds);
    assign("videoQuality", input.videoQuality);
    assign("vquality", input.videoQuality);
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

export function workflowTaskFromCreateResult(result: CreateTaskResult): WorkflowGenerationTask {
    const task = result?.task && typeof result.task === "object" ? result.task : {};
    const raw = String(task.status || "queued").trim().toLowerCase();
    const success = workflowSuccessStatuses.has(raw);
    const failed = workflowFailureStatuses.has(raw);
    const status: WorkflowGenerationTask["status"] = success ? "succeeded" : failed ? "failed" : raw === "running" || raw === "processing" ? "running" : "queued";
    const urls = Array.isArray(task.urls) ? task.urls.map((item) => String(item || "").trim()).filter(Boolean) : [];
    const error = taskErrorMessage(task.error);
    const progress = Number(task.progress);
    return {
        id: String(task.id || ""),
        status,
        progress: Number.isFinite(progress) ? progress : status === "succeeded" ? 100 : 0,
        ...(urls.length ? { urls } : {}),
        ...(error ? { error } : status === "failed" ? { error: "工作流运行失败" } : {}),
    };
}

export async function submitWorkflowTask(token: string, input: WorkflowRunInput, signal?: AbortSignal) {
    throwIfAborted(signal);
    const modelKey = input.modelKey.trim();
    if (!modelKey) throw new WorkflowRequestError("请重新选择模型配置");
    const scoped = input.config
        ? withResolvedChannelMode({
            ...input.config,
            model: modelKey,
            ...(input.expectedCapability === "video" ? { videoModel: modelKey } : {}),
            ...(input.expectedCapability === "image" ? { imageModel: modelKey } : {}),
            ...(input.expectedCapability === "audio" ? { audioModel: modelKey } : {}),
            ...(input.channelId ? { activeChannelId: input.channelId } : {}),
        })
        : undefined;
    const channelMode = scoped ? resolveChannelMode(scoped) : input.channelMode === "local" ? "local" : "remote";
    const logicalModelId = scoped ? logicalModelIdForConfig(scoped, modelKey) : "";
    if (channelMode !== "local" && !input.channelId.trim() && !logicalModelId) {
        throw new WorkflowRequestError("请重新选择模型配置");
    }
    try {
        const generation = generationInput(input);
        const providerGeneration = workflowConfigGeneration(generation);
        let maxChargeMicrocredits: number | undefined;
        if (channelMode !== "local") {
            const { fetchBillingQuoteMicrocredits } = await import("@/hooks/use-billing-quote");
            maxChargeMicrocredits = await fetchBillingQuoteMicrocredits(token, {
                channelMode,
                config: scoped,
                capability: input.expectedCapability,
                model: modelKey,
                channelId: input.channelId,
                count: input.count ?? 1,
                seconds: input.videoSeconds,
                size: input.size,
                quality: input.quality,
                vquality: input.videoQuality,
                resolution: input.videoQuality,
                videoGenerateAudio: input.videoGenerateAudio == null ? undefined : String(input.videoGenerateAudio),
                referenceVideoCount: input.referenceVideos?.length || undefined,
            });
            if (maxChargeMicrocredits == null || maxChargeMicrocredits < 0) throw new WorkflowRequestError("无法获取有效报价，请检查模型价档后重试");
        }
        const config = scoped
            ? withTaskProvider(scoped, modelKey, providerGeneration)
            : { ...providerGeneration, ...(channelMode === "local" ? {} : { channelId: input.channelId }), model: modelKey };
        const created = await createGenerationTask({
            type: taskTypeFor(input),
            operation: input.expectedCapability,
            ...(logicalModelId ? { logicalModelId } : {}),
            prompt: input.prompt,
            source: input.source,
            sourceId: input.sourceId,
            nodeId: input.nodeId,
            clientTaskId: input.clientTaskId,
            ...(maxChargeMicrocredits != null ? { maxChargeMicrocredits } : {}),
            input: {
                ...generation,
                config,
            },
        }, token);
        throwIfAborted(signal);
        return workflowTaskFromCreateResult(created);
    } catch (error) {
        asWorkflowError(error);
    }
}

export async function getWorkflowTask(token: string, id: string, signal?: AbortSignal) {
    throwIfAborted(signal);
    try {
        const current = await getGenerationTask(id, token);
        throwIfAborted(signal);
        return workflowTaskFromCreateResult(current);
    } catch (error) {
        asWorkflowError(error);
    }
}

export function comfyOutputStorageKey(url: string) {
    try {
        const parsed = new URL(url);
        const match = parsed.pathname.match(/^\/outputs\/([a-f\d]{16,64})$/i);
        if (parsed.protocol !== "http:" || parsed.hostname !== "127.0.0.1" || parsed.port !== "8189" || !match) return "";
        return `comfy:${match[1]}`;
    } catch {
        return "";
    }
}

function isComfyLocalMediaUrl(url: string) {
    try {
        const parsed = new URL(url);
        return parsed.protocol === "http:" && parsed.hostname === "127.0.0.1" && (parsed.port === "8188" || parsed.port === "8189");
    } catch {
        return false;
    }
}

export async function runWorkflowTask(token: string, input: WorkflowRunInput, signal?: AbortSignal, onUpdate?: (task: WorkflowGenerationTask) => void) {
    let task = await submitWorkflowTask(token, input, signal);
    onUpdate?.(task);
    while (task.status === "queued" || task.status === "running") {
        await new Promise<void>((resolve, reject) => {
            let timer: ReturnType<typeof setTimeout>;
            const onAbort = () => { clearTimeout(timer); reject(new DOMException("已停止等待", "AbortError")); };
            timer = setTimeout(() => { signal?.removeEventListener("abort", onAbort); resolve(); }, 5000);
            if (signal?.aborted) onAbort();
            else signal?.addEventListener("abort", onAbort, { once: true });
        });
        task = await getWorkflowTask(token, task.id, signal);
        onUpdate?.(task);
    }
    if (task.status === "failed") throw new WorkflowRequestError(task.error || "工作流运行失败");
    return task;
}

export async function workflowMediaSource(url: string, provider?: "runninghub" | "comfyui"): Promise<string> {
    const comfy = provider === "comfyui" || isComfyLocalMediaUrl(url);
    if (/^https:\/\//i.test(url) || (!comfy && url.startsWith("data:"))) return url;
    if (!url) throw new Error("工作流素材地址为空");
    const response = await fetch(url);
    if (!response.ok) throw new Error(`读取工作流素材失败：${response.status}`);
    const blob = await response.blob();
    if (comfy && provider === "comfyui") {
        const uploaded = await fetch("http://127.0.0.1:8189/upload", { method: "POST", headers: { "Content-Type": blob.type || "video/mp4" }, body: blob });
        const filename = await uploaded.text();
        if (!uploaded.ok) throw new Error(filename || "ComfyUI 参考视频上传失败");
        return filename;
    }
    return readFileAsDataUrl(new File([blob], "workflow-media", { type: blob.type }), "读取素材失败：workflow-media");
}
