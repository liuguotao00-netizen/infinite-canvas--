import axios from "axios";
import { isMimoChannel, mimoModels } from "@/lib/mimo-tts";
import { LOGIN_REQUIRED_MESSAGE, requireGenerationAuth, usesAccountProxy } from "@/lib/auth-gate";
import { geminiErrorMessage, normalizeGeminiBaseUrl } from "@/lib/gemini";
import { autoSyncImage, type UploadedImage } from "@/services/image-storage";
import { buildApiUrl, channelIdForActiveModel, isGeminiLikeChannel, localChannelForActiveModel, resolveChannelMode, withResolvedChannelMode, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import type { ReferenceImage } from "@/types/image";
import { nanoid } from "nanoid";

export type ChatCompletionMessage = {
    role: "system" | "user" | "assistant";
    content: string | Array<{ type: "text"; text: string } | { type: "image_url"; image_url: { url: string } }>;
};

type GeneratedImage = { id: string; dataUrl: string; seed?: number } & Partial<UploadedImage>;
export type CanvasImageTask = {
    id: string;
    parent_task_id?: string;
    object?: string;
    source?: string;
    source_id?: string;
    node_id?: string;
    channelId?: string;
    userChannelId?: string;
    channelName?: string;
    model?: string;
    prompt?: string;
    status: "queued" | "processing" | "completed" | "failed" | string;
    progress?: number;
    url?: string;
    image_url?: string;
    image_urls?: string[];
    imageStorage?: Array<UploadedImage | null>;
    storageKey?: string;
    width?: number;
    height?: number;
    mimeType?: string;
    bytes?: number;
    started_at?: string;
    startedAt?: string;
    created_at?: string;
    createdAt?: string;
    completed_at?: string;
    error?: { message?: string };
    error_detail?: string;
};
export type CanvasImageTaskOptions = { nodeId?: string; source?: "canvas" | "image-workbench" | "workflow"; sourceId?: string; clientTaskId?: string; signal?: AbortSignal; onServerTask?: () => void; mask?: ReferenceImage };

export class ImageRequestError extends Error {
    detail?: string;

    constructor(message: string, detail?: unknown) {
        super(message);
        this.name = "ImageRequestError";
        this.detail = formatErrorDetail(detail);
    }
}

type ImageRequestParams = {
    n: number;
    quality: string;
    size?: string;
    timeoutSeconds: number;
    streamPartialImages: number;
    signal?: AbortSignal;
};

const QUALITY_BASE: Record<string, number> = {
    low: 1024,
    medium: 2048,
    high: 2880,
    standard: 1024,
    hd: 2048,
};
const QUALITY_ALIASES: Record<string, string> = {
    "1k": "low",
    "2k": "medium",
    "4k": "high",
};
const IMAGE_REQUEST_TIMEOUT_SECONDS = 600;
function normalizeQuality(quality: string) {
    const value = quality.trim().toLowerCase();
    if (!value || value === "auto") return "auto";
    const normalized = QUALITY_ALIASES[value] || value;
    return QUALITY_BASE[normalized] ? normalized : "auto";
}

function normalizeBoundedInteger(value: string | number, fallback: number, min: number, max: number) {
    const number = Math.floor(Math.abs(Number(value)));
    if (!Number.isFinite(number) || number < min) return fallback;
    return Math.max(min, Math.min(max, number));
}

function greatestCommonDivisor(a: number, b: number) {
    a = Math.round(a);
    b = Math.round(b);
    while (b) {
        const remainder = a % b;
        a = b;
        b = remainder;
    }
    return a;
}

function resolveSize(quality: string, ratio: string): string | undefined {
    const basePixels = QUALITY_BASE[quality];
    if (!basePixels || ratio === "auto" || !ratio) return undefined;

    const parts = ratio.split(":");
    if (parts.length !== 2) return undefined;
    const w = Number(parts[0]);
    const h = Number(parts[1]);
    if (!w || !h) return undefined;

    const a = greatestCommonDivisor(w, h);

    const unit = Math.round(Math.sqrt((basePixels * basePixels) / ((w / a) * (h / a))) / 16) * 16;
    return `${(w / a) * unit}x${(h / a) * unit}`;
}

function resolveRequestSize(quality: string | undefined, size: string) {
    const value = size.trim();
    if (!value || value === "auto") return undefined;
    if (/^\d+x\d+$/.test(value)) return value;
    // 用户只选了宽高比时,即使 quality=auto 也要折算成具体像素尺寸,避免 "1:1" 这种非法值发到 API。
    return resolveSize(quality && QUALITY_BASE[quality] ? quality : "low", value);
}

function createImageRequestParams(config: AiConfig): ImageRequestParams {
    const normalizedQuality = normalizeQuality(config.quality);
    const zhipu = isZhipuImageModel(config.model);
    const quality = zhipu ? normalizeZhipuImageQuality(config.model, normalizedQuality) : normalizedQuality;
    return {
        n: normalizeBoundedInteger(config.count, 1, 1, 15),
        quality,
        size: resolveRequestSize(quality, config.size),
        timeoutSeconds: IMAGE_REQUEST_TIMEOUT_SECONDS,
        streamPartialImages: normalizeBoundedInteger(config.streamPartialImages, 1, 0, 3),
    };
}

function isZhipuImageModel(model: string) {
    const value = model.trim().toLowerCase();
    return value === "glm-image" || value.startsWith("cogview-");
}

function normalizeZhipuImageQuality(model: string, quality: string) {
    if (model.trim().toLowerCase() === "glm-image") return "hd";
    if (quality === "auto") return quality;
    return quality === "high" || quality === "hd" ? "hd" : "standard";
}

function assertImageReferencesSupported(model: string, references: ReferenceImage[]) {
    if (references.length && isZhipuImageModel(model)) throw new ImageRequestError("智谱 GLM-Image 和 CogView 仅支持文生图");
}

function readAxiosError(error: unknown, fallback: string) {
    if (axios.isAxiosError<{ error?: { message?: string }; msg?: string; code?: number }>(error)) {
        const responseData = error.response?.data;
        return responseData?.msg || responseData?.error?.message || (error.response?.status ? `${fallback}：${error.response.status}` : fallback);
    }
    return error instanceof Error ? error.message : fallback;
}

function formatErrorDetail(detail: unknown) {
    if (detail == null) return "";
    if (typeof detail === "string") return detail;
    try {
        return JSON.stringify(detail, null, 2);
    } catch {
        return String(detail);
    }
}

export function aiHeaders(config: AiConfig, contentType?: string) {
    const resolved = withResolvedChannelMode(config);
    requireGenerationAuth(resolved);
    const token = useUserStore.getState().token!;
    if (resolved.channelMode === "local") {
        const userChannelId = channelIdForActiveModel(resolved);
        return {
            Authorization: `Bearer ${token}`,
            ...(userChannelId ? { "X-User-Model-Channel-ID": userChannelId } : {}),
            ...(contentType ? { "Content-Type": contentType } : {}),
        };
    }
    return {
        Authorization: `Bearer ${token}`,
        ...(channelIdForActiveModel(resolved) ? { "X-Model-Channel-ID": channelIdForActiveModel(resolved) } : {}),
        ...(contentType ? { "Content-Type": contentType } : {}),
    };
}

export function refreshRemoteUser(config: AiConfig) {
    if (usesAccountProxy(config)) void useUserStore.getState().hydrateUser();
}

const IMAGE_TASK_DONE = new Set(["completed", "complete", "done", "succeeded", "success"]);
const IMAGE_TASK_FAILED = new Set(["failed", "fail", "error", "cancelled", "canceled"]);

function withSystemMessage(config: AiConfig, messages: ChatCompletionMessage[]) {
    const systemPrompt = (config.systemPrompts.text || config.systemPrompt).trim();
    return systemPrompt ? [{ role: "system" as const, content: systemPrompt }, ...messages] : messages;
}

function imagesFromCanvasTask(task: CanvasImageTask): GeneratedImage[] {
    const urls = [...new Set([...(task.image_urls || []), task.image_url || "", task.url || ""].map((url) => url.trim()).filter(Boolean))];
    if (!urls.length) throw new ImageRequestError("接口没有返回图片", task);
    return urls.map((dataUrl, index) => ({
        id: nanoid(),
        dataUrl,
        ...(index === 0 ? { storageKey: task.storageKey, mimeType: task.mimeType, width: task.width, height: task.height, bytes: task.bytes } : {}),
    }));
}

async function waitForCanvasImageTask(task: CanvasImageTask, signal?: AbortSignal) {
    let current = task;
    const started = Date.now();
    for (;;) {
        signal?.throwIfAborted();
        const status = (current.status || "").toLowerCase();
        if (IMAGE_TASK_FAILED.has(status)) throw new ImageRequestError(current.error?.message || current.error_detail || "图片生成失败", current);
        if (IMAGE_TASK_DONE.has(status)) return current;
        if (Date.now() - started > IMAGE_REQUEST_TIMEOUT_SECONDS * 1000) throw new ImageRequestError("图片任务超时", current);
        await new Promise((resolve) => setTimeout(resolve, 2000));
        current = await pollCanvasImageTaskStatus(current.id, signal);
    }
}

async function requestAccountImages(config: AiConfig & { seedIndex?: number; seedCount?: number }, prompt: string, references: ReferenceImage[], signal?: AbortSignal) {
    const task = await createCanvasImageTask(config, prompt, references, { signal });
    if (!task.id) throw new ImageRequestError("图片任务没有返回 ID", task);
    return imagesFromCanvasTask(await waitForCanvasImageTask(task, signal));
}

async function requestImages(config: AiConfig & { seedIndex?: number; seedCount?: number }, prompt: string, references: ReferenceImage[], signal?: AbortSignal): Promise<GeneratedImage[]> {
    if (!usesAccountProxy(config)) throw new ImageRequestError(LOGIN_REQUIRED_MESSAGE, null);
    assertImageReferencesSupported(config.model, references);
    if (config.imageOutputFormat === "gif" || config.imageOutputFormat === "svg") config = { ...config, streamImages: "" };
    const count = createImageRequestParams(config).n;
    if (count > 1) {
        const results = await Promise.allSettled(Array.from({ length: count }, () => requestImages({ ...config, count: "1" }, prompt, references, signal)));
        const images = results.flatMap((result) => (result.status === "fulfilled" ? result.value : []));
        if (images.length) return images;
        const firstError = results.find((result): result is PromiseRejectedResult => result.status === "rejected");
        throw firstError?.reason || new Error("所有并发请求均失败");
    }
    return requestAccountImages(config, prompt, references, signal);
}

async function syncGeneratedImages(images: GeneratedImage[]) {
    return Promise.all(images.map(async (image) => {
        const stored = await autoSyncImage(image.dataUrl, image.id, image.storageKey, image.mimeType);
        return stored ? { id: image.id, dataUrl: stored.url, seed: image.seed, storageKey: stored.storageKey, width: stored.width, height: stored.height, bytes: stored.bytes, mimeType: stored.mimeType } : image;
    }));
}

async function syncCanvasImageTask(task: CanvasImageTask, resultId = task.started_at): Promise<CanvasImageTask> {
    if (!["completed", "complete", "done", "succeeded", "success"].includes((task.status || "").toLowerCase())) return task;
    const urls = [...new Set([...(task.image_urls || []), task.image_url || task.url || ""].map((url) => url.trim()).filter(Boolean))];
    const imageStorage = await Promise.all(urls.map((url, index) => autoSyncImage(url, `${task.id}:${resultId}:${index}`, index === 0 ? task.storageKey : undefined, index === 0 ? task.mimeType : undefined)));
    if (!imageStorage.some(Boolean)) return task;
    const syncedUrls = urls.map((url, index) => imageStorage[index]?.url || url);
    const stored = imageStorage[0];
    return { ...task, ...(stored ? { storageKey: stored.storageKey, bytes: stored.bytes, mimeType: stored.mimeType } : {}), url: syncedUrls[0], image_url: syncedUrls[0], ...(task.image_urls?.length ? { image_urls: syncedUrls } : {}), imageStorage };
}

export async function requestGeneration(config: AiConfig & { seedIndex?: number; seedCount?: number }, prompt: string) {
    try {
        const images = await requestImages(config, prompt, []);
        refreshRemoteUser(config);
        return syncGeneratedImages(images);
    } catch (error) {
        if (error instanceof ImageRequestError) throw error;
        throw new Error(error instanceof Error ? error.message : "请求失败");
    }
}

export async function requestEdit(config: AiConfig & { seedIndex?: number; seedCount?: number }, prompt: string, references: ReferenceImage[]) {
    try {
        const images = await requestImages(config, prompt, references);
        refreshRemoteUser(config);
        return syncGeneratedImages(images);
    } catch (error) {
        if (error instanceof ImageRequestError) throw error;
        throw new Error(error instanceof Error ? error.message : "请求失败");
    }
}

export async function createCanvasImageTask(config: AiConfig & { seedIndex?: number; seedCount?: number }, prompt: string, references: ReferenceImage[], options: CanvasImageTaskOptions = {}): Promise<CanvasImageTask> {
    if (!usesAccountProxy(config)) throw new ImageRequestError(LOGIN_REQUIRED_MESSAGE, null);
    if (config.imageOutputFormat === "gif" || config.imageOutputFormat === "svg") config = { ...config, streamImages: "" };
    const resolved = withResolvedChannelMode({ ...config, count: "1" });
    const channelMode = resolveChannelMode(resolved);
    options.signal?.throwIfAborted();
    options.onServerTask?.();
    const { backendProviderConfig, createGenerationTask } = await import("@/services/api/generation-task");
    const token = useUserStore.getState().token || "";
    let maxChargeMicrocredits: number | undefined;
    if (channelMode !== "local") {
        const { fetchBillingQuoteMicrocredits } = await import("@/hooks/use-billing-quote");
        const channelId = channelIdForActiveModel(resolved);
        maxChargeMicrocredits = await fetchBillingQuoteMicrocredits(token, {
            channelMode,
            config: resolved,
            capability: "image",
            model: resolved.model,
            channelId,
            count: 1,
            size: resolved.size,
            quality: resolved.quality,
            imageResolution: resolved.imageResolution,
        });
        if (maxChargeMicrocredits == null || maxChargeMicrocredits < 0) throw new ImageRequestError("无法获取有效报价，请检查模型价档后重试", null);
    }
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
        ...(maxChargeMicrocredits != null ? { maxChargeMicrocredits } : {}),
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
    refreshRemoteUser(config);
    return syncCanvasImageTask(created.task as CanvasImageTask);
}

export async function pollCanvasImageTaskStatus(taskId: string, signal?: AbortSignal): Promise<CanvasImageTask> {
    const token = useUserStore.getState().token;
    if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
    try {
        const { fetchGenerationTask } = await import("@/services/api/generation-task");
        const result = await fetchGenerationTask(taskId, token, signal);
        return syncCanvasImageTask(result.task as CanvasImageTask);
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
        const { runCanvasTextTask } = await import("@/services/api/generation-task");
        let streamed = "";
        const task = await runCanvasTextTask({
            config: withResolvedChannelMode(config),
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
            // runCanvasTextTask 回调是累计全文。
            onTextDelta: (fullText) => {
                streamed = fullText || "";
                onDelta(streamed);
            },
        });
        const answer = String(task.text || streamed || "").trim();
        if (!answer) throw new Error("没有返回内容");
        if (answer !== streamed) onDelta(answer);
        refreshRemoteUser(config);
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

export async function fetchImageModels(config: AiConfig) {
    const resolved = withResolvedChannelMode(config);
    if (resolved.channelMode === "remote") return resolved.models;
    const channel = localChannelForActiveModel(resolved);
    if (channel && isGeminiLikeChannel(channel)) return fetchGeminiModels(channel.baseUrl, channel.apiKey);
    if (isMimoChannel(channel || { baseUrl: config.baseUrl })) return [...mimoModels];
    try {
        const response = await axios.get<{ data?: Array<{ id?: string }>; error?: { message?: string } }>(buildApiUrl(config.baseUrl, "/models"), {
            headers: {
                Authorization: `Bearer ${config.apiKey}`,
            },
            timeout: IMAGE_REQUEST_TIMEOUT_SECONDS * 1000,
        });
        return (response.data.data || [])
            .map((model) => model.id)
            .filter((id): id is string => Boolean(id))
            .sort((a, b) => a.localeCompare(b));
    } catch (error) {
        throw new Error(readAxiosError(error, "读取模型失败"));
    }
}

async function fetchGeminiModels(baseUrl: string, apiKey: string) {
    const result: string[] = [];
    let pageToken = "";
    do {
        const url = new URL(`${normalizeGeminiBaseUrl(baseUrl)}/v1beta/models`);
        if (pageToken) url.searchParams.set("pageToken", pageToken);
        const response = await fetch(url, { headers: { "x-goog-api-key": apiKey } });
        if (!response.ok) throw new Error(geminiErrorMessage(await response.json().catch(() => ({})), `读取模型失败（${response.status}）`));
        const payload = await response.json() as { models?: Array<{ name?: string; supportedGenerationMethods?: string[] }>; nextPageToken?: string };
        for (const item of payload.models || []) {
            const name = item.name?.replace(/^models\//, "") || "";
            const methods = item.supportedGenerationMethods || [];
            if (name && !/embed|embedding/i.test(name) && (methods.includes("generateContent") || methods.includes("predictLongRunning") || /^(veo-|imagen-)/i.test(name))) result.push(name);
        }
        pageToken = payload.nextPageToken || "";
    } while (pageToken);
    if (!result.length) throw new Error("Gemini 模型列表为空");
    return Array.from(new Set(result)).sort((a, b) => a.localeCompare(b));
}

export async function listCanvasImageTasks(config: AiConfig, sources: Array<"image-workbench" | "workflow" | "canvas"> = []) {
    if (!usesAccountProxy(config)) return [];
    try {
        const { listGenerationTasks } = await import("@/services/api/generation-task");
        const tasks = await listGenerationTasks({
            types: ["canvas_image"],
            ...(sources.length ? { sources } : {}),
            limit: 100,
        });
        return tasks as CanvasImageTask[];
    } catch (error) {
        throw new ImageRequestError(error instanceof Error ? error.message : "读取图片任务失败", error);
    }
}

export async function batchCanvasImageTaskStatus(config: AiConfig, ids: string[]) {
    const taskIds = Array.from(new Set(ids.map((id) => id.trim()).filter(Boolean)));
    if (!usesAccountProxy(config) || !taskIds.length) return [];
    try {
        const { batchGenerationTasks } = await import("@/services/api/generation-task");
        const tasks = await batchGenerationTasks(taskIds);
        return Promise.all(tasks.map((task) => syncCanvasImageTask(task as CanvasImageTask)));
    } catch (error) {
        throw new ImageRequestError(error instanceof Error ? error.message : "读取图片任务失败", error);
    }
}

export async function deleteCanvasImageTask(config: AiConfig, task?: CanvasImageTask | null) {
    if (!usesAccountProxy(config) || !task?.id) return;
    try {
        const { deleteGenerationTask } = await import("@/services/api/generation-task");
        await deleteGenerationTask(task.id);
    } catch (error) {
        throw new ImageRequestError(error instanceof Error ? error.message : "删除图片任务失败", error);
    }
}
