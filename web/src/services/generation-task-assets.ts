import { canvasNodeToAsset, declaredCanvasNodeAssetCategory, findCanvasNodeAsset, requiresMaterializedCanvasAsset, type CanvasAssetSource } from "@/lib/canvas/canvas-node-asset";
import { canvasVideoAssetPreviewUrl } from "@/lib/canvas/canvas-media-preview";
import { sanitizeAssetGenerationInfo, type AssetGenerationInfo } from "@/lib/asset-generation";
import { readImageMeta } from "@/lib/image-utils";
import { parseAssetStorageDocumentRecovering } from "@/lib/asset-storage-revision";
import { parseBackendGenerationResult, stringifyGenerationResultJson, type BackendGenerationResult, type GenerationMediaRef } from "@/services/api/generation-task";
import { ApiError } from "@/services/api/request";
import { getMediaBlob, resolveMediaUrl, setMediaBlob } from "@/services/file-storage";
import {
    createGenerationTaskMaterializer,
    createIdempotentMaterializeOutput,
    materializeEffectKey,
    type MaterializeGenerationTaskOutput,
    type MaterializeOutput,
    type MaterializeTask,
    type MaterializedImage,
} from "@/services/generation-task-materializer";
import { withGenerationArtifactCommitLock } from "@/services/generation-asset-repository";
import { uploadGeneratedAssetToConfiguredSources } from "@/services/external-asset-sources";
import { getImageBlob, resolveImageUrl, setImageBlob } from "@/services/image-storage";
import { generationArtifactStorageKey, loadOrStoreGenerationArtifact } from "@/services/generation-artifact-sink";
import { createProviderNeutralGenerationTaskEffectStore } from "@/services/provider-neutral-generation-effects";
import { getCachedResourceBlob } from "@/services/resource-blob-cache";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { hasRemoteUserDataSyncSession, loadAssetsForUse, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { getActiveUserScope } from "@/lib/user-scope";
import { generationAssetTitle } from "@/lib/generation-asset-title";
import { runGenerationConsumer } from "@/services/generation-consumer-lifecycle";
import { ASSET_STORE_KEY, flushAssetStorePersistence, generationAssetId, useAssetStore, type NewAsset } from "@/stores/use-asset-store";
import type { CanvasNodeData } from "@/app/(user)/canvas/types";

function throwIfAborted(signal?: AbortSignal) {
    if (signal?.aborted) throw new DOMException("The operation was aborted", "AbortError");
}

type EnsureCanvasNodeAssetOptions = {
    canvasId: string;
    node: CanvasNodeData;
    source: CanvasAssetSource;
    taskId?: string;
    category?: NewAsset["category"];
    folderId?: string;
    signal?: AbortSignal;
};

export type CanvasNodeAssetResult = {
    assetId: string;
    created: boolean;
    syncPending: boolean;
};

const pendingAssetSyncs = new Map<string, Promise<CanvasNodeAssetResult>>();
const DEFAULT_RATE_LIMIT_RETRY_MS = 60_000;
const MAX_RATE_LIMIT_RETRY_MS = 5 * 60_000;

type CanvasAssetSyncRetryOptions = {
    signal?: AbortSignal;
    maxRetries?: number;
    wait?: (delayMs: number, signal?: AbortSignal) => Promise<void>;
};

function waitForCanvasAssetSyncRetry(delayMs: number, signal?: AbortSignal) {
    return new Promise<void>((resolve, reject) => {
        if (signal?.aborted) {
            reject(new DOMException("The operation was aborted", "AbortError"));
            return;
        }
        const timer = globalThis.setTimeout(() => {
            signal?.removeEventListener("abort", onAbort);
            resolve();
        }, delayMs);
        const onAbort = () => {
            globalThis.clearTimeout(timer);
            reject(new DOMException("The operation was aborted", "AbortError"));
        };
        signal?.addEventListener("abort", onAbort, { once: true });
    });
}

export async function retryCanvasAssetSyncAfterRateLimit<T>(operation: () => Promise<T>, options: CanvasAssetSyncRetryOptions = {}): Promise<T> {
    const maxRetries = Math.max(0, options.maxRetries ?? 2);
    const wait = options.wait ?? waitForCanvasAssetSyncRetry;
    for (let attempt = 0; ; attempt += 1) {
        throwIfAborted(options.signal);
        try {
            return await operation();
        } catch (error) {
            if (!(error instanceof ApiError) || error.status !== 429 || attempt >= maxRetries) throw error;
            const delayMs = Math.min(MAX_RATE_LIMIT_RETRY_MS, DEFAULT_RATE_LIMIT_RETRY_MS);
            await wait(delayMs, options.signal);
        }
    }
}

export function ensureCanvasNodeAsset(options: EnsureCanvasNodeAssetOptions) {
    const scope = getActiveUserScope();
    const taskIdentity = options.taskId || options.node.metadata?.taskId || options.node.metadata?.storageKey || options.node.id;
    const identity = options.node.metadata?.imageLayerGroup || options.node.metadata?.layerExtraction || options.node.metadata?.emotionEdit?.editRegion ? `${taskIdentity}:${options.node.metadata.storageKey || ""}` : taskIdentity;
    const key = [scope, "personal", options.canvasId, options.node.id, identity].join(":");
    const pending = pendingAssetSyncs.get(key);
    if (pending) return pending;
    const request = runGenerationConsumer(options.signal, (signal) => persistCanvasNodeAsset({ ...options, signal })).finally(() => pendingAssetSyncs.delete(key));
    pendingAssetSyncs.set(key, request);
    return request;
}

async function persistCanvasNodeAsset(options: EnsureCanvasNodeAssetOptions): Promise<CanvasNodeAssetResult> {
    throwIfAborted(options.signal);
    const store = useAssetStore.getState();
    let asset = findCanvasNodeAsset(store.assets, options.node, options.canvasId, options.taskId);
    if (!asset && options.node.metadata?.assetId) {
        await loadAssetsForUse([options.node.metadata.assetId]).catch(() => undefined);
        throwIfAborted(options.signal);
        asset = findCanvasNodeAsset(useAssetStore.getState().assets, options.node, options.canvasId, options.taskId);
    }
    const declaredCategory = options.category || declaredCanvasNodeAssetCategory(options.node);
    let created = false;
    if (!asset) {
        if (requiresMaterializedCanvasAsset(options.node, options.taskId)) throw new Error("生成素材尚未加载，请重新读取生成结果");
        const input = canvasNodeToAsset(options.node, { canvasId: options.canvasId, source: options.source, taskId: options.taskId });
        if (!input) throw new Error("当前节点没有可保存的素材内容");
        const assetId = store.addAsset(options.category ? { ...input, category: options.category } : input);
        asset = useAssetStore.getState().assets.find((item) => item.id === assetId);
        created = true;
    }
    if (!asset) throw new Error("素材写入本地失败");
    if (declaredCategory && asset.category !== declaredCategory) {
        store.updateAsset(asset.id, { category: declaredCategory });
        asset = useAssetStore.getState().assets.find((item) => item.id === asset?.id) || asset;
    }
    if (!hasRemoteUserDataSyncSession()) return { assetId: asset.id, created, syncPending: false };
    try {
        await saveRemoteUserDataNow([]);
        throwIfAborted(options.signal);
        return { assetId: asset.id, created, syncPending: false };
    } catch (error) {
        if (!isRetryableCanvasAssetSyncError(error)) throw error;
        return { assetId: asset.id, created, syncPending: true };
    }
}

function isRetryableCanvasAssetSyncError(error: unknown) {
    if (error instanceof DOMException && error.name === "AbortError") return false;
    if (error instanceof ApiError) return !error.status || error.status >= 500 || error.status === 429;
    if (typeof error === "object" && error !== null && "permanent" in error) return (error as { permanent?: unknown }).permanent !== true;
    return true;
}

function mediaKind(item: GenerationMediaRef | MaterializeOutput) {
    return ("mediaType" in item ? item.mediaType : "") || "";
}

function generationTaskMedia(task: MaterializeTask): GenerationMediaRef[] {
    const parsed = parseBackendGenerationResult({ resultJson: task.resultJson, text: undefined });
    if (parsed.media?.length) return parsed.media;
    return (task.outputs || [])
        .map((output) => ({
            mediaType: mediaKind(output) || "image",
            dataUrl: output.url,
            storageKey: output.storageKey || output.providerArtifactRef,
            width: output.width,
            height: output.height,
            bytes: output.bytes,
            mimeType: output.mimeType,
            durationMs: output.durationMs,
        }))
        .filter((item) => item.dataUrl || item.storageKey);
}

function mediaItemForOutput(media: GenerationMediaRef[], output: MaterializeOutput) {
    const kind = output.mediaType || "image";
    const byIndex = media[output.outputIndex];
    if (byIndex && (!byIndex.mediaType || byIndex.mediaType === kind || (kind === "image" && !byIndex.mediaType))) return byIndex;
    return media.find((item) => (item.mediaType || "image") === kind) || media[0];
}

export function projectGenerationTaskResult(task: MaterializeTask, result?: BackendGenerationResult): MaterializeTask {
    const media = result?.media?.length ? result.media : generationTaskMedia(task);
    const outputs: MaterializeOutput[] = media.length
        ? media.map((item, outputIndex) => ({
              outputIndex,
              mediaType: item.mediaType || "image",
              ...(item.storageKey ? { providerArtifactRef: item.storageKey, storageKey: item.storageKey } : {}),
              url: item.dataUrl,
              mimeType: item.mimeType,
              bytes: item.bytes,
              width: item.width,
              height: item.height,
              durationMs: item.durationMs,
          }))
        : (task.outputs?.map((output) => ({ ...output })) ?? []);

    return {
        ...task,
        ...(result ? { resultJson: stringifyGenerationResultJson({ mode: result.mode, text: result.text, media }) } : {}),
        outputs,
        ...(outputs.length && !outputs.every((output) => output.materializedAssetId) ? { resultState: "PENDING_MATERIALIZATION" } : {}),
    };
}

async function storedGenerationImage(result: GenerationMediaRef, effectKey: string, scope: string, signal?: AbortSignal) {
    throwIfAborted(signal);
    if (result.storageKey) {
        void getCachedResourceBlob(result.storageKey).catch(() => undefined);
        const url = await resolveImageUrl(result.storageKey, result.dataUrl);
        if (!url) throw new Error("图片结果资源不可用");
        const meta = result.width && result.height ? undefined : await readImageMeta(url);
        throwIfAborted(signal);
        return {
            url,
            storageKey: result.storageKey,
            width: result.width || meta?.width || 1024,
            height: result.height || meta?.height || 1024,
            bytes: result.bytes || 0,
            mimeType: result.mimeType || "image/png",
        };
    }
    if (!result.dataUrl) throw new Error("生成任务缺少图片输出");
    const storageKey = generationArtifactStorageKey(effectKey, "image", scope);
    const blob = await loadOrStoreGenerationArtifact({
        effectKey: storageKey,
        read: (key) => getImageBlob(key),
        materialize: async () => (await fetch(result.dataUrl!, { signal })).blob(),
        write: async (key, artifact) => {
            await setImageBlob(key, artifact);
        },
    });
    throwIfAborted(signal);
    const url = await resolveImageUrl(storageKey);
    throwIfAborted(signal);
    if (!url) throw new Error("图片结果资源不可用");
    const meta = result.width && result.height ? undefined : await readImageMeta(url);
    throwIfAborted(signal);
    return {
        url,
        storageKey,
        width: result.width || meta?.width || 1024,
        height: result.height || meta?.height || 1024,
        bytes: result.bytes || blob.size,
        mimeType: result.mimeType || blob.type || "image/png",
    };
}

async function storedGenerationMedia(
    dataUrl: string,
    effectKey: string,
    mediaType: "video" | "audio",
    metadata: { width?: number; height?: number; durationMs?: number; bytes?: number; mimeType: string },
    scope: string,
    signal?: AbortSignal,
) {
    throwIfAborted(signal);
    const storageKey = generationArtifactStorageKey(effectKey, mediaType, scope);
    const blob = await loadOrStoreGenerationArtifact({
        effectKey: storageKey,
        read: (key) => getMediaBlob(key),
        materialize: async () => (await fetch(dataUrl, { signal })).blob(),
        write: async (key, artifact) => {
            await setMediaBlob(key, artifact);
        },
    });
    throwIfAborted(signal);
    const url = await resolveMediaUrl(storageKey);
    throwIfAborted(signal);
    if (!url) throw new Error(`${mediaType === "video" ? "视频" : "音频"}结果资源不可用`);
    return {
        url,
        storageKey,
        width: metadata.width,
        height: metadata.height,
        durationMs: metadata.durationMs,
        bytes: metadata.bytes || blob.size,
        mimeType: metadata.mimeType || blob.type,
    };
}

async function cachedRemoteGenerationVideo(video: GenerationMediaRef, signal?: AbortSignal) {
    if (!video.storageKey) throw new Error("生成视频缺少云端资源标识");
    throwIfAborted(signal);
    void getCachedResourceBlob(video.storageKey).catch(() => undefined);
    const url = await resolveMediaUrl(video.storageKey, video.dataUrl);
    throwIfAborted(signal);
    if (!url) throw new Error("生成视频资源地址为空，未标记为成功");
    return {
        url,
        storageKey: video.storageKey,
        width: video.width || 0,
        height: video.height || 0,
        durationMs: video.durationMs,
        bytes: video.bytes || 0,
        mimeType: video.mimeType || "video/mp4",
    };
}

async function generationOutputAsset(input: Parameters<MaterializeGenerationTaskOutput>[0], scope: string): Promise<NewAsset> {
    throwIfAborted(input.signal);
    const media = generationTaskMedia(input.task);
    const item = mediaItemForOutput(media, input.output);
    const title = generationAssetTitle(input.task, input.output.mediaType === "video" ? "video" : input.output.mediaType === "audio" ? "audio" : "image", input.output.outputIndex, input.task.outputs?.length || media.length || 1);
    const metadata = {
        source: "generation-task",
        generationEffectKey: input.effectKey,
        taskId: input.task.id,
        outputIndex: input.output.outputIndex,
        prompt: input.task.prompt,
        conversationId: input.task.clientContext?.conversationId,
        messageId: input.task.clientContext?.messageId,
        batchIndex: input.task.clientContext?.batchIndex,
    };
    const generation = sanitizeAssetGenerationInfo(input.task.generation);

    if (input.output.mediaType === "image" || !input.output.mediaType) {
        if (!item) throw new Error("生成任务缺少图片输出");
        const stored = await storedGenerationImage(item, input.effectKey, scope, input.signal);
        return {
            kind: "image",
            title,
            category: "material",
            coverUrl: stored.url,
            tags: ["生成"],
            status: "confirmed",
            source: "生成任务",
            ...(generation ? { generation } : {}),
            metadata,
            data: {
                dataUrl: stored.url,
                storageKey: stored.storageKey,
                width: stored.width,
                height: stored.height,
                bytes: stored.bytes,
                mimeType: stored.mimeType,
            },
        };
    }

    if (input.output.mediaType === "video") {
        if (!item) throw new Error("生成任务缺少视频输出");
        const stored = item.storageKey
            ? await cachedRemoteGenerationVideo(item, input.signal)
            : await storedGenerationMedia(
                  item.dataUrl || "",
                  input.effectKey,
                  "video",
                  {
                      width: item.width,
                      height: item.height,
                      durationMs: item.durationMs,
                      bytes: item.bytes,
                      mimeType: item.mimeType || "video/mp4",
                  },
                  scope,
                  input.signal,
              );
        if (!stored.url) throw new Error("视频结果资源不可用");
        return {
            kind: "video",
            title,
            category: "material",
            coverUrl: canvasVideoAssetPreviewUrl(stored.url),
            tags: ["生成"],
            status: "confirmed",
            source: "生成任务",
            ...(generation ? { generation } : {}),
            metadata,
            data: {
                url: stored.url,
                storageKey: stored.storageKey,
                width: stored.width || 0,
                height: stored.height || 0,
                durationMs: stored.durationMs,
                bytes: stored.bytes,
                mimeType: stored.mimeType || "video/mp4",
            },
        };
    }

    if (!item) throw new Error("生成任务缺少音频输出");
    const stored = item.storageKey
        ? {
              url: await resolveMediaUrl(item.storageKey, item.dataUrl),
              storageKey: item.storageKey,
              durationMs: item.durationMs,
              bytes: item.bytes || 0,
              mimeType: item.mimeType || "audio/mpeg",
          }
        : await storedGenerationMedia(
              item.dataUrl || "",
              input.effectKey,
              "audio",
              {
                  durationMs: item.durationMs,
                  bytes: item.bytes,
                  mimeType: item.mimeType || "audio/mpeg",
              },
              scope,
              input.signal,
          );
    if (!stored.url) throw new Error("音频结果资源不可用");
    return {
        kind: "audio",
        title,
        category: "material",
        coverUrl: "",
        tags: ["生成"],
        status: "confirmed",
        source: "生成任务",
        ...(generation ? { generation } : {}),
        metadata,
        data: {
            url: stored.url,
            storageKey: stored.storageKey,
            durationMs: stored.durationMs,
            bytes: stored.bytes,
            mimeType: stored.mimeType || "audio/mpeg",
        },
    };
}

const materializeGenerationOutput: MaterializeGenerationTaskOutput = createIdempotentMaterializeOutput({
    async insertOrReturnAsset(input) {
        const scope = getActiveUserScope();
        const assetId = await withGenerationArtifactCommitLock(scope, async () => {
            throwIfAborted(input.signal);
            const asset = await generationOutputAsset(input, scope);
            throwIfAborted(input.signal);
            const createdAssetId = await useAssetStore.getState().addGenerationAsset(input.effectKey, asset, input.signal);
            throwIfAborted(input.signal);
            return createdAssetId;
        });
        const storedAsset = useAssetStore.getState().assets.find((candidate) => candidate.id === assetId);
        if (storedAsset) {
            const syncResult = await uploadGeneratedAssetToConfiguredSources(storedAsset, input.signal);
            throwIfAborted(input.signal);
            if (syncResult.records.length) {
                const currentAsset = useAssetStore.getState().assets.find((candidate) => candidate.id === assetId) || storedAsset;
                useAssetStore.getState().updateAsset(assetId, {
                    metadata: { ...currentAsset.metadata, externalSync: syncResult.records },
                });
            }
        }
        return assetId;
    },
});

function generationTaskMaterializer() {
    return createGenerationTaskMaterializer({
        effects: createProviderNeutralGenerationTaskEffectStore({ requireCrossRealmLock: true }),
        materializeOutput: materializeGenerationOutput,
    });
}

export class GenerationOutputAssetDeletedError extends Error {
    constructor() {
        super("生成任务输出素材已被用户删除");
        this.name = "GenerationOutputAssetDeletedError";
    }
}

export function isGenerationOutputAssetDeletedError(error: unknown): boolean {
    for (let current = error, depth = 0; current && depth < 5; current = (current as { cause?: unknown }).cause, depth += 1) {
        if (current instanceof GenerationOutputAssetDeletedError) return true;
        if (current instanceof Error && (current.message === "生成任务输出素材已被用户删除" || current.message === "生成素材已被用户删除")) return true;
    }
    return false;
}

export async function materializeGenerationTaskAssets(task: MaterializeTask, signal?: AbortSignal): Promise<MaterializeTask> {
    const scope = getActiveUserScope();
    const ensureCurrentScope = () => {
        throwIfAborted(signal);
        if (scope !== getActiveUserScope()) throw new DOMException("账号已切换，无法恢复生成素材", "AbortError");
    };
    const projected = projectGenerationTaskResult(task);
    const materialized = await generationTaskMaterializer().materialize(projected, signal);
    ensureCurrentScope();
    const assetIds = [...new Set((materialized.outputs || []).map((output) => output.materializedAssetId).filter((id): id is string => Boolean(id)))];
    if (!assetIds.length) return materialized;
    const readTombstones = async () => {
        await flushAssetStorePersistence();
        ensureCurrentScope();
        const document = parseAssetStorageDocumentRecovering(await localForageStorageForScope(scope).getItem(ASSET_STORE_KEY)).document;
        ensureCurrentScope();
        return document.tombstones.assets;
    };

    const initialTombstones = await readTombstones();
    if (assetIds.some((id) => Boolean(initialTombstones[id]))) throw new GenerationOutputAssetDeletedError();

    const loadedIds = new Set(useAssetStore.getState().assets.map((asset) => asset.id));
    const missingIds = assetIds.filter((id) => !loadedIds.has(id));
    if (missingIds.length) {
        try {
            await loadAssetsForUse(missingIds);
        } catch (error) {
            if (error instanceof Error && error.name === "AbortError") throw error;
        }
    }
    ensureCurrentScope();
    const tombstones = await readTombstones();
    if (assetIds.some((id) => Boolean(tombstones[id]))) throw new GenerationOutputAssetDeletedError();

    const availableIds = new Set(useAssetStore.getState().assets.map((asset) => asset.id));
    for (const output of materialized.outputs || []) {
        if (!output.materializedAssetId || availableIds.has(output.materializedAssetId)) continue;
        const effectKey = materializeEffectKey(task.id, output.outputIndex);
        if ((await generationAssetId(effectKey)) !== output.materializedAssetId) throw new Error("生成任务输出素材不存在");
        const result = await materializeGenerationOutput({ task: projected, output, effectKey, signal });
        ensureCurrentScope();
        if (result.materializedAssetId !== output.materializedAssetId) throw new Error("生成任务输出素材不存在");
        availableIds.add(result.materializedAssetId);
    }
    const unavailableId = assetIds.find((id) => !new Set(useAssetStore.getState().assets.map((asset) => asset.id)).has(id));
    if (unavailableId) throw new Error("生成任务输出素材不存在");
    return materialized;
}

export function materializeGenerationTask(task: MaterializeTask, signal?: AbortSignal) {
    return materializeGenerationTaskAssets(task, signal);
}

export function attachGenerationTaskNode(task: MaterializeTask, nodeId: string, outputIndex: number, consumer: Parameters<ReturnType<typeof generationTaskMaterializer>["attachNode"]>[3], signal?: AbortSignal) {
    return generationTaskMaterializer().attachNode(task, nodeId, outputIndex, consumer, signal);
}

export function attachGenerationTaskMessage(task: MaterializeTask, messageId: string, outputIndex: number, consumer: Parameters<ReturnType<typeof generationTaskMaterializer>["attachMessage"]>[3], signal?: AbortSignal) {
    return generationTaskMaterializer().attachMessage(task, messageId, outputIndex, consumer, signal);
}

export function resumeGenerationTaskAgent(task: MaterializeTask, continuationId: string, consumer: Parameters<ReturnType<typeof generationTaskMaterializer>["resumeAgent"]>[2], signal?: AbortSignal) {
    return generationTaskMaterializer().resumeAgent(task, continuationId, consumer, signal);
}

export async function consumeGenerationTaskNode(
    task: MaterializeTask,
    nodeId: string,
    outputIndex: number,
    consumer: (input: { task: MaterializeTask; output: MaterializeOutput; effectKey: string; signal?: AbortSignal }) => Promise<void> | void,
    dependencies: {
        signal?: AbortSignal;
        managed?: true;
        materialize?: typeof materializeGenerationTaskAssets;
        attachNode?: typeof attachGenerationTaskNode;
    } = {},
): Promise<MaterializeTask> {
    if (!dependencies.managed) {
        return runGenerationConsumer(dependencies.signal, (signal) => consumeGenerationTaskNode(task, nodeId, outputIndex, consumer, { ...dependencies, signal, managed: true }));
    }
    const materialized = await (dependencies.materialize ?? materializeGenerationTaskAssets)(task, dependencies.signal);
    const output = materialized.outputs?.find((candidate) => candidate.outputIndex === outputIndex);
    if (!output?.materializedAssetId) throw new Error("生成任务输出尚未物化");
    await (dependencies.attachNode ?? attachGenerationTaskNode)(
        materialized,
        nodeId,
        outputIndex,
        async ({ effectKey, signal }) => {
            await consumer({ task: materialized, output, effectKey, signal });
        },
        dependencies.signal,
    );
    return materialized;
}

export async function consumeGenerationTaskAgent(
    task: MaterializeTask,
    continuationId: string,
    consumer: (input: { task: MaterializeTask; effectKey: string; signal?: AbortSignal }) => Promise<void> | void,
    dependencies: {
        signal?: AbortSignal;
        managed?: true;
        materialize?: typeof materializeGenerationTaskAssets;
        resumeAgent?: typeof resumeGenerationTaskAgent;
    } = {},
): Promise<MaterializeTask> {
    if (!dependencies.managed) {
        return runGenerationConsumer(dependencies.signal, (signal) => consumeGenerationTaskAgent(task, continuationId, consumer, { ...dependencies, signal, managed: true }));
    }
    const materialized = task.outputs?.length ? await (dependencies.materialize ?? materializeGenerationTaskAssets)(task, dependencies.signal) : task;
    await (dependencies.resumeAgent ?? resumeGenerationTaskAgent)(
        materialized,
        continuationId,
        async ({ effectKey, signal }) => {
            await consumer({ task: materialized, effectKey, signal });
        },
        dependencies.signal,
    );
    return materialized;
}

export async function insertOrReturnAsset(input: { task: MaterializeTask; output: MaterializeOutput; effectKey: string; signal?: AbortSignal }) {
    const result = await materializeGenerationOutput(input);
    if (!result.materializedAssetId) throw new Error("生成结果没有写入素材库");
    return result.materializedAssetId;
}

function readStoredAsset(assetId: string) {
    const asset = useAssetStore.getState().assets.find((item) => item.id === assetId);
    if (!asset || asset.kind === "text") return undefined;
    if (asset.kind === "image") {
        return { kind: asset.kind, url: asset.data.dataUrl, storageKey: asset.data.storageKey || "", width: asset.data.width, height: asset.data.height, bytes: asset.data.bytes, mimeType: asset.data.mimeType };
    }
    return { kind: asset.kind, url: asset.data.url, storageKey: asset.data.storageKey || "", width: asset.kind === "video" ? asset.data.width : 0, height: asset.kind === "video" ? asset.data.height : 0, bytes: asset.data.bytes || 0, mimeType: asset.data.mimeType };
}

export async function materializeImageOutputs(input: {
    taskId: string;
    prompt?: string;
    token?: string;
    resultJson?: string;
    generation?: AssetGenerationInfo;
    signal?: AbortSignal;
    outputs: Array<{
        outputIndex?: number;
        url?: string;
        storageKey?: string;
        providerArtifactRef?: string;
        materializedAssetId?: string;
        mimeType?: string;
        bytes?: number;
        width?: number;
        height?: number;
    }>;
}): Promise<MaterializedImage[]> {
    const task: MaterializeTask = {
        id: input.taskId,
        status: "succeeded",
        prompt: input.prompt,
        uploadToken: input.token,
        resultJson: input.resultJson,
        ...(input.generation ? { generation: input.generation } : {}),
        outputs: input.outputs.map((output, outputIndex) => ({
            outputIndex: output.outputIndex ?? outputIndex,
            mediaType: "image",
            providerArtifactRef: output.providerArtifactRef || output.storageKey,
            storageKey: output.storageKey || output.providerArtifactRef,
            materializedAssetId: output.materializedAssetId,
            url: output.url,
            mimeType: output.mimeType,
            bytes: output.bytes,
            width: output.width,
            height: output.height,
        })),
    };
    const materialized = await materializeGenerationTaskAssets(task, input.signal);
    const images: MaterializedImage[] = [];
    for (const output of materialized.outputs || []) {
        let assetId = output.materializedAssetId?.trim() || "";
        let asset = assetId ? readStoredAsset(assetId) : undefined;
        if (!asset || asset.kind !== "image") {
            assetId = await insertOrReturnAsset({
                task,
                output,
                effectKey: materializeEffectKey(input.taskId, output.outputIndex),
                signal: input.signal,
            });
            asset = readStoredAsset(assetId);
        }
        if (!asset || asset.kind !== "image") throw new Error("生成图片没有写入素材库");
        images.push({ assetId, url: asset.url, storageKey: asset.storageKey, width: asset.width, height: asset.height, bytes: asset.bytes, mimeType: asset.mimeType });
    }
    return images;
}
