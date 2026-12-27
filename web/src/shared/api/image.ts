import { currentAccountId } from "@/shared/auth/session-snapshot";
import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { usesAccountProxy } from "@/shared/auth/auth-gate";
import { buildAssetGenerationInfo, sanitizeAssetGenerationInfo, type AssetGenerationInfo } from "@/shared/lib/asset-generation";
import { type AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import type { UploadedImage } from "@/shared/media/image-storage";
import { backendProviderConfig, batchGenerationTasks, createGenerationTask, deleteGenerationTask, fetchGenerationTask, listGenerationTasks, mediaFromGenerationTask, runCanvasTextTask, type GenerationTask } from "@/shared/api/generation-task/generation-task";
import { prepareBackendImageReference, prepareBackendMediaReference } from "@/shared/api/generation-task/generation-task-input";
import type { BackendMediaRef } from "@/shared/api/generation-task/generation-task-types";
import { generationTaskErrorMessage } from "@/shared/lib/workbench-error";

export type ChatCompletionMessage = {
    role: "system" | "user" | "assistant";
    content: string | Array<{ type: "text"; text: string } | { type: "image_url"; image_url: { url: string; storageKey?: string } } | { type: "video_url"; video_url: { url: string; storageKey?: string } }>;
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
    const [preparedRefs, preparedMask] = await Promise.all([
        Promise.all(contentRefs.map((item) => prepareBackendImageReference(item))),
        maskItem ? prepareBackendImageReference(maskItem) : Promise.resolve(undefined),
    ]);
    options.signal?.throwIfAborted();
    const created = await createGenerationTask({
        type: "canvas_image",
        operation: preparedRefs.length ? "image_to_image" : "text_to_image",
        prompt,
        source: options.source || "canvas",
        sourceId: options.sourceId || "",
        nodeId: options.nodeId || "",
        clientTaskId: options.clientTaskId || "",
        ...(options.idempotencyKey ? { idempotencyKey: options.idempotencyKey } : {}),
        input: {
            mode: "image",
            prompt,
            referenceImages: preparedRefs.map((item) => {
                const storageKey = String(item.storageKey || "").trim();
                const url = String(item.url || "").trim();
                return storageKey
                    ? { storageKey, ...(url && !url.startsWith("data:") ? { url } : {}) }
                    : { url: item.url, dataUrl: item.dataUrl, storageKey: item.storageKey };
            }),
            ...(preparedMask
                ? {
                      mask: (() => {
                          const storageKey = String(preparedMask.storageKey || "").trim();
                          const url = String(preparedMask.url || "").trim();
                          return storageKey
                              ? { storageKey, ...(url && !url.startsWith("data:") ? { url } : {}) }
                              : { url: preparedMask.url, dataUrl: preparedMask.dataUrl, storageKey: preparedMask.storageKey };
                      })(),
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


type CanvasTextMediaRef = { url?: string; dataUrl?: string; storageKey?: string; name?: string; type?: string };
type CanvasTextTaskExtras = {
    referenceImages?: CanvasTextMediaRef[];
    referenceVideos?: CanvasTextMediaRef[];
    source?: string;
    sourceId?: string;
    nodeId?: string;
    clientTaskId?: string;
    idempotencyKey?: string;
};

type CanvasTextMediaPart =
    | { type: "image_url"; image_url: { url: string; storageKey?: string } }
    | { type: "video_url"; video_url: { url: string; storageKey?: string } };

function asBackendMediaRef(ref: CanvasTextMediaRef): BackendMediaRef {
    return { url: ref.url, dataUrl: ref.dataUrl, storageKey: ref.storageKey, name: ref.name, type: ref.type };
}

function mediaPartFromPrepared(kind: "image" | "video", ref: BackendMediaRef): CanvasTextMediaPart | null {
    const storageKey = String(ref.storageKey || "").trim();
    if (storageKey) {
        // 已持久化的资源只传引用，由服务端按实际协议决定 URL 或内联；绝不附带 Base64。
        return kind === "image"
            ? { type: "image_url", image_url: { url: "", storageKey } }
            : { type: "video_url", video_url: { url: "", storageKey } };
    }
    const url = String(ref.url || ref.dataUrl || "").trim();
    if (!url) return null;
    return kind === "image"
        ? { type: "image_url", image_url: { url } }
        : { type: "video_url", video_url: { url } };
}

function mediaPartIdentity(part: CanvasTextMediaPart) {
    const media = part.type === "image_url" ? part.image_url : part.video_url;
    return `${part.type}:${String(media.storageKey || "").trim() || String(media.url || "").trim()}`;
}

function messageMediaIdentities(messages: ChatCompletionMessage[]) {
    const identities = new Set<string>();
    for (const message of messages) {
        if (!Array.isArray(message.content)) continue;
        for (const part of message.content) {
            if (part.type === "image_url" || part.type === "video_url") {
                if (part.type === "image_url") identities.add(mediaPartIdentity({ type: "image_url", image_url: part.image_url }));
                else identities.add(mediaPartIdentity({ type: "video_url", video_url: part.video_url }));
            }
        }
    }
    return identities;
}

/** 文本消息参考媒体唯一组装入口：本地媒体先上传，已持久化引用交给服务端补全，逐资源去重。 */
async function prepareCanvasTextMediaParts(extras?: CanvasTextTaskExtras): Promise<CanvasTextMediaPart[]> {
    const [preparedImages, preparedVideos] = await Promise.all([
        Promise.all((extras?.referenceImages || []).map((ref) => prepareBackendImageReference(asBackendMediaRef(ref)))),
        Promise.all((extras?.referenceVideos || []).map((ref) => prepareBackendMediaReference(asBackendMediaRef(ref)))),
    ]);
    const parts: CanvasTextMediaPart[] = [];
    const seen = new Set<string>();
    const add = (part: CanvasTextMediaPart | null) => {
        if (!part) return;
        const identity = mediaPartIdentity(part);
        if (seen.has(identity)) return;
        seen.add(identity);
        parts.push(part);
    };
    preparedImages.forEach((ref) => add(mediaPartFromPrepared("image", ref)));
    preparedVideos.forEach((ref) => add(mediaPartFromPrepared("video", ref)));
    return parts;
}

function requestMessages(history: ChatCompletionMessage[], mediaParts: CanvasTextMediaPart[]) {
    const messages = history
        .filter((message) => message.role !== "system")
        .map((message) => ({ role: message.role, content: message.content }));
    const existing = messageMediaIdentities(messages);
    const extraParts = mediaParts.filter((part) => {
        const identity = mediaPartIdentity(part);
        if (existing.has(identity)) return false;
        existing.add(identity);
        return true;
    });
    if (!extraParts.length) return messages;
    for (let index = messages.length - 1; index >= 0; index -= 1) {
        if (messages[index].role !== "user") continue;
        const content = messages[index].content;
        const parts = typeof content === "string" ? [{ type: "text" as const, text: content }] : Array.isArray(content) ? content : [];
        messages[index] = { ...messages[index], content: [...parts, ...extraParts] as ChatCompletionMessage["content"] };
        return messages;
    }
    return [...messages, { role: "user", content: extraParts as ChatCompletionMessage["content"] }];
}

function preserveCanvasTextRequestError(error: unknown) {
    if (error instanceof DOMException && error.name === "AbortError") return error;
    const message = readAxiosError(error, "请求失败");
    const wrapped = new Error(message);
    if (error && typeof error === "object") {
        const source = error as Record<string, unknown>;
        const target = wrapped as unknown as Record<string, unknown>;
        for (const key of ["reason", "code", "retryClass", "retryable", "canRetry", "safeMessage", "status", "detail"]) {
            if (source[key] !== undefined) target[key] = source[key];
        }
    }
    return wrapped;
}

export async function requestImageQuestion(config: AiConfig, messages: ChatCompletionMessage[], onDelta: (text: string) => void, signal?: AbortSignal, extras?: CanvasTextTaskExtras) {
    signal?.throwIfAborted();
    const history = withSystemMessage(config, messages);
    const system = history.find((message) => message.role === "system");
    const systemPrompt = typeof system?.content === "string" ? system.content : "";
    const prompt = chatPromptText(history);
    try {
        const mediaParts = await prepareCanvasTextMediaParts(extras);
        signal?.throwIfAborted();
        let streamed = "";
        const task = await runCanvasTextTask({
            config,
            prompt,
            systemPrompt,
            messages: requestMessages(history, mediaParts),
            signal,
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
        throw preserveCanvasTextRequestError(error);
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
