import { readAccessToken } from "@/lib/auth-token";
import { refreshCurrentUser } from "@/lib/auth-session";
import axios from "axios";
import { isMimoChannel, mimoModels } from "@/lib/mimo-tts";
import { LOGIN_REQUIRED_MESSAGE, requireGenerationAuth, usesAccountProxy } from "@/lib/auth-gate";
import { materializeImageOutputs } from "@/services/generation-task-assets";
import { buildAssetGenerationInfo, sanitizeAssetGenerationInfo, type AssetGenerationInfo } from "@/lib/asset-generation";
import type { UploadedImage } from "@/services/image-storage";
import { channelModelsAuthErrorMessage, fetchChannelModelsViaBackend } from "@/services/api/channel-models-user";
import { buildApiUrl, catalogModelProtocol, channelIdForActiveModel, isGeminiLikeChannel, localChannelForActiveModel, withResolvedChannelMode, type AiConfig, type LocalModelChannel } from "@/lib/model-config-pure";
import type { ReferenceImage } from "@/types/image";
import { nanoid } from "nanoid";
import { mediaFromGenerationTask, type GenerationTask } from "@/services/api/generation-task";
import { generationTaskErrorMessage } from "@/lib/workbench-error";

export type ChatCompletionMessage = {
    role: "system" | "user" | "assistant";
    content: string | Array<{ type: "text"; text: string } | { type: "image_url"; image_url: { url: string } }>;
};

type GeneratedImage = { id: string; dataUrl: string; seed?: number } & Partial<UploadedImage>;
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
    imageStorage?: Array<UploadedImage | null>;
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
export type CanvasImageTaskOptions = { nodeId?: string; source?: "canvas" | "image-workbench" | "workflow"; sourceId?: string; clientTaskId?: string; signal?: AbortSignal; onServerTask?: () => void; mask?: ReferenceImage; generation?: AssetGenerationInfo };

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

const QUALITY_NAMES = new Set(["low", "medium", "high", "standard", "hd"]);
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
    return QUALITY_NAMES.has(normalized) ? normalized : "";
}

function normalizeBoundedInteger(value: string | number, fallback: number, min: number, max: number) {
    const number = Math.floor(Math.abs(Number(value)));
    if (!Number.isFinite(number) || number < min) return fallback;
    return Math.max(min, Math.min(max, number));
}

function contractImageSize(size: string | undefined) {
    const value = size?.trim() || "";
    if (!value || value === "auto") return undefined;
    return value;
}

function createImageRequestParams(config: AiConfig): ImageRequestParams {
    const normalizedQuality = normalizeQuality(config.quality);
    const zhipu = isZhipuImageModel(config.model);
    const quality = zhipu ? normalizeZhipuImageQuality(config.model, normalizedQuality) : normalizedQuality;
    return {
        n: normalizeBoundedInteger(config.count, 1, 1, 15),
        quality,
        size: contractImageSize(config.size),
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
    const token = readAccessToken()!;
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
    if (usesAccountProxy(config)) void refreshCurrentUser();
}

const IMAGE_TASK_DONE = new Set(["completed", "complete", "done", "succeeded", "success"]);
const IMAGE_TASK_FAILED = new Set(["failed", "fail", "error", "cancelled", "canceled"]);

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

function imagesFromCanvasTask(task: CanvasImageTask): GeneratedImage[] {
    const media = mediaFromGenerationTask(task, "image");
    if (!media.urls.length) throw new ImageRequestError("接口没有返回图片", task);
    return media.urls.map((dataUrl, index) => {
        const item = media.media[index];
        const stored = task.imageStorage?.[index];
        return {
            id: nanoid(),
            dataUrl: stored?.url || dataUrl,
            storageKey: stored?.storageKey || item?.storageKey || (index === 0 ? task.storageKey : undefined),
            mimeType: stored?.mimeType || item?.mimeType || (index === 0 ? task.mimeType : undefined),
            width: stored?.width || item?.width || (index === 0 ? task.width : undefined),
            height: stored?.height || item?.height || (index === 0 ? task.height : undefined),
            bytes: stored?.bytes || item?.bytes || (index === 0 ? task.bytes : undefined),
        };
    });
}

async function waitForCanvasImageTask(task: CanvasImageTask, signal?: AbortSignal) {
    let current = task;
    const started = Date.now();
    for (;;) {
        signal?.throwIfAborted();
        const status = (current.status || "").toLowerCase();
        if (IMAGE_TASK_FAILED.has(status)) throw new ImageRequestError(generationTaskErrorMessage(current) || "图片生成失败", current);
        if (IMAGE_TASK_DONE.has(status)) return current;
        if (Date.now() - started > IMAGE_REQUEST_TIMEOUT_SECONDS * 1000) throw new ImageRequestError("图片任务超时", current);
        await new Promise((resolve) => setTimeout(resolve, 2000));
        const generation = current.generation;
        const next = await pollCanvasImageTaskStatus(current.id, signal);
        current = generation ? { ...next, generation } : next;
    }
}

async function requestAccountImages(config: AiConfig & { seedIndex?: number; seedCount?: number }, prompt: string, references: ReferenceImage[], signal?: AbortSignal) {
    const task = await createCanvasImageTask(config, prompt, references, { signal, generation: buildAssetGenerationInfo(config) });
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

function assertStoredGeneratedImage(image: GeneratedImage) {
    const url = image.dataUrl || "";
    if (!image.storageKey && (url.startsWith("data:") || url.startsWith("blob:"))) throw new Error("生成图片没有可保存的引用");
    return image;
}

async function syncGeneratedImages(images: GeneratedImage[]) {
    return images.map(assertStoredGeneratedImage);
}

export function canvasImageGenerationTask(task: CanvasImageTask) {
    const media = mediaFromGenerationTask(task, "image");
    const completed = ["completed", "complete", "done", "succeeded", "success"].includes((task.status || "").toLowerCase());
    const outputs = task.outputs?.length
        ? task.outputs
        : media.media.map((item, outputIndex) => ({
              outputIndex,
              mediaType: "image" as const,
              providerArtifactRef: item.storageKey,
          }));
    const generation = sanitizeAssetGenerationInfo(task.generation);
    return {
        id: task.id,
        status: completed ? "succeeded" : task.status,
        type: "canvas_image",
        prompt: task.prompt,
        outputs,
        resultJson: task.resultJson,
        ...(generation ? { generation } : {}),
        clientContext: task.nodeId ? { nodeId: task.nodeId } : undefined,
    };
}

async function syncCanvasImageTask(task: CanvasImageTask, fallbackGeneration?: AssetGenerationInfo): Promise<CanvasImageTask> {
    task = normalizeCanvasImageTask(task);
    const generation = sanitizeAssetGenerationInfo(task.generation) ?? sanitizeAssetGenerationInfo(fallbackGeneration);
    if (!["completed", "complete", "done", "succeeded", "success"].includes((task.status || "").toLowerCase())) return generation ? { ...task, generation } : task;
    const media = mediaFromGenerationTask(task, "image");
    if (!media.urls.length || !task.id) return generation ? { ...task, generation } : task;
    const imageStorage = await materializeImageOutputs({
        taskId: task.id,
        prompt: task.prompt,
        token: readAccessToken() || undefined,
        resultJson: task.resultJson,
        ...(generation ? { generation } : {}),
        outputs: media.media.map((item, index) => {
            const output = task.outputs?.find((candidate) => candidate.outputIndex === index) || task.outputs?.[index];
            return {
                outputIndex: index,
                providerArtifactRef: output?.providerArtifactRef || item.storageKey,
                storageKey: item.storageKey,
                materializedAssetId: output?.materializedAssetId,
                mimeType: item.mimeType,
                bytes: item.bytes,
                width: item.width,
                height: item.height,
                url: media.urls[index],
            };
        }),
    });
    const syncedUrls = imageStorage.map((image) => image.url);
    const stored = imageStorage[0];
    const outputs = imageStorage.map((image, outputIndex) => ({
        outputIndex,
        mediaType: "image" as const,
        providerArtifactRef: image.storageKey,
        materializedAssetId: image.assetId,
    }));
    return { ...task, ...(generation ? { generation } : {}), ...(stored ? { storageKey: stored.storageKey, bytes: stored.bytes, mimeType: stored.mimeType, width: stored.width, height: stored.height } : {}), url: syncedUrls[0] || "", imageStorage, outputs };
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
    options.signal?.throwIfAborted();
    options.onServerTask?.();
    const { backendProviderConfig, createGenerationTask } = await import("@/services/api/generation-task");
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
    const generation = sanitizeAssetGenerationInfo(options.generation) ?? buildAssetGenerationInfo({ ...resolved, model: resolved.model });
    return syncCanvasImageTask(canvasImageTaskFromGeneration(created.task, generation), generation);
}

export async function pollCanvasImageTaskStatus(taskId: string, signal?: AbortSignal, fallbackGeneration?: AssetGenerationInfo): Promise<CanvasImageTask> {
    const token = readAccessToken();
    if (!token) throw new ImageRequestError(LOGIN_REQUIRED_MESSAGE, null);
    try {
        const { fetchGenerationTask } = await import("@/services/api/generation-task");
        const result = await fetchGenerationTask(taskId, token, signal);
        const generation = sanitizeAssetGenerationInfo(fallbackGeneration);
        return syncCanvasImageTask(canvasImageTaskFromGeneration(result.task, generation), generation);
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
        const answer = String(task.text || mediaFromGenerationTask(task).text || streamed || "").trim();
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

export type { ChannelModelFetchResult } from "@/services/api/channel-models-user";

export async function fetchChannelModels(channel: Pick<LocalModelChannel, "baseUrl" | "apiKey" | "apiFormat">) {
    if (isMimoChannel(channel)) {
        const models = [...mimoModels];
        return { models, catalog: models.map((id) => ({ id })) };
    }
    const token = readAccessToken();
    try {
        return await fetchChannelModelsViaBackend(channel, token || "");
    } catch (error) {
        throw new Error(channelModelsAuthErrorMessage(error));
    }
}

export async function fetchImageModels(config: AiConfig) {
    const resolved = withResolvedChannelMode(config);
    if (resolved.channelMode === "remote") return resolved.models;
    const channel = localChannelForActiveModel(resolved);
    if (!channel) {
        const protocol = catalogModelProtocol(resolved, config.imageModel || config.model);
        return fetchChannelModels({ baseUrl: config.baseUrl, apiKey: config.apiKey, apiFormat: isGeminiLikeChannel({ protocol }) ? "gemini" : "openai" }).then((r) => r.models);
    }
    return fetchChannelModels(channel).then((r) => r.models);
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
        return tasks.map((task) => canvasImageTaskFromGeneration(task));
    } catch (error) {
        throw new ImageRequestError(error instanceof Error ? error.message : "读取图片任务失败", error);
    }
}

export async function batchCanvasImageTaskStatus(config: AiConfig, ids: string[], generation?: AssetGenerationInfo | ((taskId: string) => AssetGenerationInfo | undefined)) {
    const taskIds = Array.from(new Set(ids.map((id) => id.trim()).filter(Boolean)));
    if (!usesAccountProxy(config) || !taskIds.length) return [];
    try {
        const { batchGenerationTasks } = await import("@/services/api/generation-task");
        const tasks = await batchGenerationTasks(taskIds);
        return Promise.all(
            tasks.map((task) => {
                const fallback = typeof generation === "function" ? generation(task.id) : generation;
                const normalized = sanitizeAssetGenerationInfo(fallback);
                return syncCanvasImageTask(canvasImageTaskFromGeneration(task, normalized), normalized);
            }),
        );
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
