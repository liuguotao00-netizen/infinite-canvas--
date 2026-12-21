import { currentAccountId } from "@/shared/auth/session-snapshot";
import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { usesAccountProxy } from "@/shared/auth/auth-gate";
import { buildAssetGenerationInfo, sanitizeAssetGenerationInfo, type AssetGenerationInfo } from "@/shared/lib/asset-generation";
import { type AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import type { UploadedImage } from "@/shared/media/image-storage";
import { backendProviderConfig, batchGenerationTasks, createGenerationTask, deleteGenerationTask, fetchGenerationTask, listGenerationTasks, mediaFromGenerationTask, runCanvasTextTask, type GenerationTask } from "@/shared/api/generation-task/generation-task";
import { generationTaskErrorMessage } from "@/shared/lib/workbench-error";

export type ChatCompletionMessage = {
    role: "system" | "user" | "assistant";
    content: string | Array<{ type: "text"; text: string } | { type: "image_url"; image_url: { url: string } }>;
};

export type CanvasImageTask = {
    id: string;
    object?: string;
    source?: string;
    sourceId?: string;
    nodeId?: string;
    channelId?: string;
    userChannelId?: string;
    channelName?: string;
    model?: string;
    prompt?: string;
    status: "queued" | "processing" | "completed" | "failed" | string;
    progress?: number;
    url?: string;
    imageStorage?: Array<(UploadedImage & { assetId?: string }) | null>;
    storageKey?: string;
    width?: number;
    height?: number;
    mimeType?: string;
    bytes?: number;
    outputs?: GenerationTask["outputs"];
    resultJson?: string;
    startedAt?: string;
    createdAt?: string;
    completedAt?: string;
    error?: { message?: string } | string;
    generation?: AssetGenerationInfo;
};

export { generationTaskErrorMessage as canvasImageTaskErrorMessage };

function canvasImageTaskError(record: Record<string, unknown>): CanvasImageTask["error"] | undefined {
    const raw = record.error;
    if (typeof raw === "string" && raw.trim()) return { message: raw.trim() };
    if (raw && typeof raw === "object") return raw as CanvasImageTask["error"];
    return undefined;
}

function normalizeCanvasImageTask(task: CanvasImageTask): CanvasImageTask {
    const record = task as unknown as Record<string, unknown>;
    const error = canvasImageTaskError(record);
    if (!error) return task;
    return { ...task, error };
}
export type CanvasImageTaskOptions = { nodeId?: string; source?: "canvas" | "image-workbench" | "workflow"; sourceId?: string; clientTaskId?: string; idempotencyKey?: string; signal?: AbortSignal; onServerTask?: () => void; mask?: ReferenceImage; generation?: AssetGenerationInfo };

import {
    ImageRequestError,
    readAxiosError,
} from "./image-request";





function withSystemMessage(config: AiConfig, messages: ChatCompletionMessage[]) {
    const systemPrompt = (config.systemPrompts.text || config.systemPrompt).trim();
    return systemPrompt ? [{ role: "system" as const, content: systemPrompt }, ...messages] : messages;
}

/** 图片地址只认 resultJson.media[]。 */
export function imageTaskMediaURLs(task: Pick<CanvasImageTask, "outputs" | "resultJson">) {
    return mediaFromGenerationTask(task, "image").urls;
}

function canvasImageTaskFromGeneration(task: GenerationTask, generation?: AssetGenerationInfo): CanvasImageTask {
    const media = mediaFromGenerationTask(task, "image");
    const normalized = sanitizeAssetGenerationInfo(generation);
    return {
        id: task.id,
        source: task.source,
        sourceId: task.sourceId,
        nodeId: task.clientContext?.nodeId,
        model: task.model,
        prompt: task.prompt,
        status: task.status,
        progress: task.progress,
        url: media.urls[0] || "",
        storageKey: media.storageKey,
        mimeType: media.mimeType,
        bytes: media.bytes,
        width: media.width,
        height: media.height,
        outputs: task.outputs,
        resultJson: task.resultJson,
        startedAt: task.startedAt,
        createdAt: task.createdAt,
        completedAt: task.completedAt,
        error: task.error,
        ...(normalized ? { generation: normalized } : {}),
    };
}



function attachCanvasImageGeneration(task: CanvasImageTask, fallbackGeneration?: AssetGenerationInfo): CanvasImageTask {
    task = normalizeCanvasImageTask(task);
    const generation = sanitizeAssetGenerationInfo(task.generation) ?? sanitizeAssetGenerationInfo(fallbackGeneration);
    return generation ? { ...task, generation } : task;
}

export async function createCanvasImageTask(config: AiConfig & { seedIndex?: number; seedCount?: number }, prompt: string, references: ReferenceImage[], options: CanvasImageTaskOptions): Promise<CanvasImageTask> {
    if (!usesAccountProxy(config)) throw new ImageRequestError(LOGIN_REQUIRED_MESSAGE, null);
    const resolved = { ...config, count: "1" };
    options.signal?.throwIfAborted();
    options.onServerTask?.();
    const contentRefs = references.filter((item) => item.role !== "mask");
    const maskItem = options.mask || references.find((item) => item.role === "mask");
    const created = await createGenerationTask({
        type: "canvas_image",
        operation: contentRefs.length ? "image_to_image" : "text_to_image",
        prompt,
        source: options.source || "canvas",
        sourceId: options.sourceId || "",
        nodeId: options.nodeId || "",
        clientTaskId: options.clientTaskId || "",
        ...(options.idempotencyKey ? { idempotencyKey: options.idempotencyKey } : {}),
        input: {
            mode: "image",
            prompt,
            referenceImages: contentRefs.map((item) => ({
                url: item.url,
                dataUrl: item.dataUrl,
                storageKey: item.storageKey,
            })),
            ...(maskItem
                ? {
                      mask: { url: maskItem.url, dataUrl: maskItem.dataUrl, storageKey: maskItem.storageKey },
                  }
                : {}),
            config: backendProviderConfig({ ...resolved, count: "1" }, "image"),
        },
    });
    const generation = sanitizeAssetGenerationInfo(options.generation) ?? buildAssetGenerationInfo({ ...resolved, model: resolved.model });
    return attachCanvasImageGeneration(canvasImageTaskFromGeneration(created.task, generation), generation);
}

export async function pollCanvasImageTaskStatus(taskId: string, signal: AbortSignal | undefined, fallbackGeneration: AssetGenerationInfo | undefined): Promise<CanvasImageTask> {
    const token = currentAccountId();
    if (!token) throw new ImageRequestError(LOGIN_REQUIRED_MESSAGE, null);
    try {
        const result = await fetchGenerationTask(taskId, signal);
        const generation = sanitizeAssetGenerationInfo(fallbackGeneration);
        return attachCanvasImageGeneration(canvasImageTaskFromGeneration(result.task, generation), generation);
    } catch (error) {
        if (error instanceof DOMException && error.name === "AbortError") throw error;
        throw new ImageRequestError(error instanceof Error ? error.message : "读取图片任务失败", error);
    }
}


type CanvasTextTaskExtras = {
    referenceImages?: Array<{ url?: string; dataUrl?: string; storageKey?: string }>;
    referenceVideos?: Array<{ url?: string; dataUrl?: string; storageKey?: string }>;
    source?: string;
    sourceId?: string;
    nodeId?: string;
    clientTaskId?: string;
    idempotencyKey?: string;
};

function taskMediaReferencePayload(ref: { url?: string; dataUrl?: string; storageKey?: string }) {
    return { url: ref.url, dataUrl: ref.dataUrl, storageKey: ref.storageKey };
}

export async function requestImageQuestion(config: AiConfig, messages: ChatCompletionMessage[], onDelta: (text: string) => void, signal?: AbortSignal, extras?: CanvasTextTaskExtras) {
    signal?.throwIfAborted();
    const history = withSystemMessage(config, messages);
    const system = history.find((message) => message.role === "system");
    const systemPrompt = typeof system?.content === "string" ? system.content : "";
    const prompt = chatPromptText(history);
    try {
        let streamed = "";
        const task = await runCanvasTextTask({
            config,
            prompt,
            systemPrompt,
            textHistory: history,
            signal,
            ...(extras?.referenceImages?.length ? { referenceImages: extras.referenceImages.map(taskMediaReferencePayload) } : {}),
            ...(extras?.referenceVideos?.length ? { referenceVideos: extras.referenceVideos.map(taskMediaReferencePayload) } : {}),
            ...(extras?.source ? { source: extras.source } : {}),
            ...(extras?.sourceId ? { sourceId: extras.sourceId } : {}),
            ...(extras?.nodeId ? { nodeId: extras.nodeId } : {}),
            ...(extras?.clientTaskId ? { clientTaskId: extras.clientTaskId } : {}),
            ...(extras?.idempotencyKey ? { idempotencyKey: extras.idempotencyKey } : {}),
            // runCanvasTextTask 回调是累计全文。
            onTextDelta: (fullText) => {
                streamed = fullText || "";
                onDelta(streamed);
            },
        });
        const answer = String(task.text || mediaFromGenerationTask(task).text || streamed || "").trim();
        if (!answer) throw new Error("没有返回内容");
        if (answer !== streamed) onDelta(answer);
        return answer;
    } catch (error) {
        if (error instanceof DOMException && error.name === "AbortError") throw error;
        throw new Error(readAxiosError(error, "请求失败"));
    }
}

function chatPromptText(messages: ChatCompletionMessage[]) {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
        const message = messages[index];
        if (message.role === "system") continue;
        if (typeof message.content === "string" && message.content.trim()) return message.content.trim();
        if (Array.isArray(message.content)) {
            const text = message.content.flatMap((part) => part.type === "text" ? [part.text] : []).join("").trim();
            if (text) return text;
        }
    }
    return "文本生成";
}



export async function listCanvasImageTasks(config: AiConfig, sources: Array<"image-workbench" | "workflow" | "canvas"> = []) {
    if (!usesAccountProxy(config)) return [];
    try {
        const tasks = await listGenerationTasks({
            types: ["canvas_image"],
            ...(sources.length ? { sources } : {}),
            limit: 100,
        });
        return tasks.map((task) => canvasImageTaskFromGeneration(task));
    } catch (error) {
        throw new ImageRequestError(error instanceof Error ? error.message : "读取图片任务失败", error);
    }
}

export async function batchCanvasImageTaskStatus(config: AiConfig, ids: string[], generation: AssetGenerationInfo | ((taskId: string) => AssetGenerationInfo | undefined) | undefined) {
    const taskIds = Array.from(new Set(ids.map((id) => id.trim()).filter(Boolean)));
    if (!usesAccountProxy(config) || !taskIds.length) return [];
    try {
        const tasks = await batchGenerationTasks(taskIds);
        return tasks.map((task) => {
            const fallback = typeof generation === "function" ? generation(task.id) : generation;
            const normalized = sanitizeAssetGenerationInfo(fallback);
            return attachCanvasImageGeneration(canvasImageTaskFromGeneration(task, normalized), normalized);
        });
    } catch (error) {
        throw new ImageRequestError(error instanceof Error ? error.message : "读取图片任务失败", error);
    }
}

export async function deleteCanvasImageTask(config: AiConfig, task?: CanvasImageTask | null) {
    if (!usesAccountProxy(config) || !task?.id) return;
    try {
        await deleteGenerationTask(task.id);
    } catch (error) {
        throw new ImageRequestError(error instanceof Error ? error.message : "删除图片任务失败", error);
    }
}
