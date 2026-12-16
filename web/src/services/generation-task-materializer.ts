export type MaterializeOutput = {
    outputIndex: number;
    mediaType: string;
    url?: string;
    storageKey?: string;
    mimeType?: string;
    bytes?: number;
    width?: number;
    height?: number;
    materializedAssetId?: string;
};

/** 物化只依赖任务 id、状态和输出引用。页面上的 GenerationTask 可以直接传入。 */
export type MaterializeTask = {
    id: string;
    status: string;
    prompt?: string;
    uploadToken?: string;
    resultState?: string;
    outputs?: MaterializeOutput[];
};

export type GenerationTaskEffectResult = {
    materializedAssetId?: string;
};

export type GenerationTaskEffectClaim = { status: "claimed"; fence: number; binding?: string } | { status: "busy"; retryAt?: string } | { status: "completed"; result: GenerationTaskEffectResult };

export type GenerationTaskEffectStore = {
    claim(effectKey: string, taskId: string): Promise<GenerationTaskEffectClaim>;
    renew(effectKey: string, taskId: string, binding?: string): Promise<{ fence: number }>;
    complete(effectKey: string, taskId: string, result: GenerationTaskEffectResult, binding?: string): Promise<void>;
    release(effectKey: string, taskId: string, binding?: string): Promise<void>;
};

export type MaterializeGenerationTaskOutput = (input: { task: MaterializeTask; output: MaterializeOutput; effectKey: string; signal?: AbortSignal }) => Promise<GenerationTaskEffectResult>;

export type GenerationTaskEffectConsumer = (input: { task: MaterializeTask; output?: MaterializeOutput; effectKey: string; signal?: AbortSignal }) => Promise<void>;

type EffectRecord = {
    taskId: string;
    effectKey: string;
    state: "pending" | "completed" | "released";
    fence: number;
    binding: string;
    expiresAt: number;
    result?: GenerationTaskEffectResult;
};

type StoredImage = {
    url: string;
    storageKey: string;
    width: number;
    height: number;
    bytes: number;
    mimeType: string;
};

export type MaterializedImage = StoredImage & { assetId: string };

const EFFECT_LEASE_MS = 30_000;
const EFFECT_HEARTBEAT_MS = 10_000;

function abortError() {
    return new DOMException("The operation was aborted", "AbortError");
}

function throwIfAborted(signal?: AbortSignal) {
    if (signal?.aborted) throw abortError();
}

function succeededStatus(status: string) {
    return ["succeeded", "success", "completed", "complete", "done"].includes(status.trim().toLowerCase());
}

function isDataOrBlob(url?: string) {
    const value = url?.trim().toLowerCase() || "";
    return value.startsWith("data:") || value.startsWith("blob:");
}

function isHttpUrl(url?: string) {
    const value = url?.trim().toLowerCase() || "";
    return value.startsWith("https://") || value.startsWith("http://");
}

export function isDurableMediaReference(value?: string) {
    const text = value?.trim() || "";
    if (!text || isDataOrBlob(text)) return false;
    // localOnly 落盘的 image: 键不算持久成功；生成结果必须是可拉取引用。
    if (text.startsWith("image:")) return false;
    if (isHttpUrl(text) || text.startsWith("/api/files/")) return true;
    return ["server:", "file:", "video:", "resource:", "comfy:"].some((prefix) => text.startsWith(prefix));
}

function displayUrl(url: string, storageKey: string) {
    if (url && !isDataOrBlob(url)) return url;
    if (storageKey.startsWith("server:")) return `/api/files/${encodeURIComponent(storageKey.slice("server:".length))}/content`;
    return url;
}

function sameResult(left: GenerationTaskEffectResult | undefined, right: GenerationTaskEffectResult) {
    return (left?.materializedAssetId || "") === (right.materializedAssetId || "");
}

function waitForAbortableDelay(delayMs: number, signal?: AbortSignal) {
    throwIfAborted(signal);
    return new Promise<void>((resolve, reject) => {
        const timer = setTimeout(finish, delayMs);
        function finish() {
            signal?.removeEventListener("abort", aborted);
            resolve();
        }
        function aborted() {
            clearTimeout(timer);
            signal?.removeEventListener("abort", aborted);
            reject(abortError());
        }
        signal?.addEventListener("abort", aborted, { once: true });
    });
}

export function createMemoryGenerationTaskEffectStore(options: { now?: () => number; leaseMs?: number; createBinding?: () => string } = {}): GenerationTaskEffectStore {
    const now = options.now ?? (() => Date.now());
    const leaseMs = options.leaseMs ?? EFFECT_LEASE_MS;
    if (!Number.isSafeInteger(leaseMs) || leaseMs < 1) throw new Error("生成副作用租约时长无效");
    const records = new Map<string, EffectRecord>();
    const tails = new Map<string, Promise<void>>();
    const createBinding = options.createBinding ?? (() => (globalThis.crypto?.randomUUID ? globalThis.crypto.randomUUID() : `${now()}-${Math.random().toString(16).slice(2)}`));

    async function withLock<T>(effectKey: string, action: () => Promise<T> | T) {
        const previous = tails.get(effectKey) ?? Promise.resolve();
        let release!: () => void;
        const gate = new Promise<void>((resolve) => {
            release = resolve;
        });
        const tail = previous.then(() => gate);
        tails.set(effectKey, tail);
        await previous.catch(() => undefined);
        try {
            return await action();
        } finally {
            release();
            if (tails.get(effectKey) === tail) tails.delete(effectKey);
        }
    }

    return {
        claim(effectKey, taskId) {
            return withLock(effectKey, () => {
                const current = records.get(effectKey);
                if (current?.state === "completed") return { status: "completed" as const, result: { ...current.result } };
                if (current?.state === "pending" && current.expiresAt > now()) {
                    return { status: "busy" as const, retryAt: new Date(current.expiresAt).toISOString() };
                }
                const record: EffectRecord = {
                    taskId,
                    effectKey,
                    state: "pending",
                    fence: (current?.fence ?? 0) + 1,
                    binding: createBinding(),
                    expiresAt: now() + leaseMs,
                };
                records.set(effectKey, record);
                return { status: "claimed" as const, fence: record.fence, binding: record.binding };
            });
        },
        renew(effectKey, taskId, binding) {
            return withLock(effectKey, () => {
                const current = records.get(effectKey);
                if (!current || current.state !== "pending" || current.taskId !== taskId || current.binding !== binding || current.expiresAt <= now()) {
                    throw new Error("生成副作用租约已失效");
                }
                current.expiresAt = now() + leaseMs;
                return { fence: current.fence };
            });
        },
        complete(effectKey, taskId, result, binding) {
            return withLock(effectKey, () => {
                const current = records.get(effectKey);
                if (current?.state === "completed" && current.taskId === taskId) {
                    if (!sameResult(current.result, result)) throw new Error("生成副作用结果冲突");
                    return;
                }
                if (!current || current.state !== "pending" || current.taskId !== taskId || current.binding !== binding || current.expiresAt <= now()) {
                    throw new Error("生成副作用租约已失效");
                }
                records.set(effectKey, { ...current, state: "completed", result: { ...result }, expiresAt: 0 });
            });
        },
        release(effectKey, taskId, binding) {
            return withLock(effectKey, () => {
                const current = records.get(effectKey);
                if (current?.state === "released" && current.taskId === taskId) return;
                if (!current || current.state !== "pending" || current.taskId !== taskId || current.binding !== binding || current.expiresAt <= now()) {
                    throw new Error("生成副作用租约已失效");
                }
                records.set(effectKey, { ...current, state: "released", result: undefined, expiresAt: 0 });
            });
        },
    };
}

export function createIdempotentMaterializeOutput(dependencies: { insertOrReturnAsset(input: { task: MaterializeTask; output: MaterializeOutput; effectKey: string; signal?: AbortSignal }): Promise<string> }): MaterializeGenerationTaskOutput {
    return async (input) => ({ materializedAssetId: await dependencies.insertOrReturnAsset(input) });
}

export function materializeEffectKey(taskId: string, outputIndex: number) {
    return `materialize:${taskId}:${outputIndex}`;
}

export function attachNodeEffectKey(taskId: string, nodeId: string, outputIndex: number) {
    return `attach-node:${taskId}:${nodeId}:${outputIndex}`;
}

export function attachMessageEffectKey(taskId: string, messageId: string, outputIndex: number) {
    return `attach-message:${taskId}:${messageId}:${outputIndex}`;
}

export function createGenerationTaskMaterializer(dependencies: {
    effects: GenerationTaskEffectStore;
    materializeOutput: MaterializeGenerationTaskOutput;
    leaseHeartbeatMs?: number;
    waitUntil?: (retryAt: string, signal?: AbortSignal) => Promise<void>;
}) {
    const leaseHeartbeatMs = dependencies.leaseHeartbeatMs ?? EFFECT_HEARTBEAT_MS;
    if (!Number.isSafeInteger(leaseHeartbeatMs) || leaseHeartbeatMs < 1) throw new Error("生成副作用心跳间隔无效");
    const waitUntil = dependencies.waitUntil ?? (async (retryAt: string, signal?: AbortSignal) => {
        const delayMs = Math.max(0, Date.parse(retryAt) - Date.now());
        await waitForAbortableDelay(delayMs, signal);
    });

    async function claimWhenAvailable(effectKey: string, taskId: string, signal?: AbortSignal): Promise<Exclude<GenerationTaskEffectClaim, { status: "busy" }>> {
        while (true) {
            throwIfAborted(signal);
            const claim = await dependencies.effects.claim(effectKey, taskId);
            throwIfAborted(signal);
            if (claim.status !== "busy") return claim;
            const leaseRetryAt = claim.retryAt && Number.isFinite(Date.parse(claim.retryAt)) ? Date.parse(claim.retryAt) : Date.now() + leaseHeartbeatMs;
            const nextCheckAt = Math.min(leaseRetryAt, Date.now() + 250);
            await waitUntil(new Date(nextCheckAt).toISOString(), signal);
        }
    }

    function startLeaseHeartbeat(effectKey: string, taskId: string, binding?: string, parentSignal?: AbortSignal) {
        let stopped = false;
        let timer: ReturnType<typeof setTimeout> | undefined;
        let wake: (() => void) | undefined;
        let failure: unknown;
        const controller = new AbortController();
        const abortFromParent = () => controller.abort();
        if (parentSignal?.aborted) abortFromParent();
        else parentSignal?.addEventListener("abort", abortFromParent, { once: true });
        const done = (async () => {
            while (!stopped) {
                await new Promise<void>((resolve) => {
                    wake = resolve;
                    timer = setTimeout(resolve, leaseHeartbeatMs);
                });
                timer = undefined;
                wake = undefined;
                if (stopped) break;
                await dependencies.effects.renew(effectKey, taskId, binding);
            }
        })().catch((error) => {
            failure = error;
            controller.abort();
        });
        return {
            signal: controller.signal,
            stop: async () => {
                if (!stopped) {
                    stopped = true;
                    if (timer) clearTimeout(timer);
                    wake?.();
                }
                parentSignal?.removeEventListener("abort", abortFromParent);
                await done;
                if (failure) throw failure;
            },
        };
    }

    async function releaseClaim(effectKey: string, taskId: string, binding: string | undefined, stopHeartbeat: () => Promise<void>, original: unknown): Promise<never> {
        try {
            await stopHeartbeat();
        } catch {
            /* 保留导致失败的原始错误 */
        }
        try {
            await dependencies.effects.release(effectKey, taskId, binding);
        } catch {
            /* 保留导致失败的原始错误 */
        }
        throw original;
    }

    async function consumeEffect(effectKey: string, task: MaterializeTask, consumer: GenerationTaskEffectConsumer, output: MaterializeOutput | undefined, signal?: AbortSignal) {
        const claim = await claimWhenAvailable(effectKey, task.id, signal);
        if (claim.status === "completed") return "completed" as const;
        const heartbeat = startLeaseHeartbeat(effectKey, task.id, claim.binding, signal);
        try {
            throwIfAborted(heartbeat.signal);
            await consumer({ task, output, effectKey, signal: heartbeat.signal });
            throwIfAborted(heartbeat.signal);
            await heartbeat.stop();
            await dependencies.effects.complete(effectKey, task.id, {}, claim.binding);
            return "applied" as const;
        } catch (error) {
            return releaseClaim(effectKey, task.id, claim.binding, heartbeat.stop, error);
        }
    }

    function requireMaterializedOutput(task: MaterializeTask, outputIndex: number) {
        const output = task.outputs?.find((candidate) => candidate.outputIndex === outputIndex);
        if (!output?.materializedAssetId) throw new Error(`生成输出 ${outputIndex} 尚未物化`);
        return output;
    }

    return {
        async materialize(task: MaterializeTask, signal?: AbortSignal): Promise<MaterializeTask> {
            throwIfAborted(signal);
            if (!succeededStatus(task.status) || !task.outputs?.length) return task;
            const outputs: MaterializeOutput[] = [];
            for (const original of task.outputs) {
                const output = { ...original };
                if (!output.materializedAssetId) {
                    const effectKey = materializeEffectKey(task.id, output.outputIndex);
                    const claim = await claimWhenAvailable(effectKey, task.id, signal);
                    if (claim.status === "completed") {
                        if (!claim.result.materializedAssetId) throw new Error("生成结果物化记录无效");
                        output.materializedAssetId = claim.result.materializedAssetId;
                    } else {
                        const heartbeat = startLeaseHeartbeat(effectKey, task.id, claim.binding, signal);
                        try {
                            throwIfAborted(heartbeat.signal);
                            const result = await dependencies.materializeOutput({ task, output, effectKey, signal: heartbeat.signal });
                            if (!result.materializedAssetId) throw new Error("生成结果没有写入素材库");
                            throwIfAborted(heartbeat.signal);
                            await heartbeat.stop();
                            await dependencies.effects.complete(effectKey, task.id, result, claim.binding);
                            output.materializedAssetId = result.materializedAssetId;
                        } catch (error) {
                            return releaseClaim(effectKey, task.id, claim.binding, heartbeat.stop, error);
                        }
                    }
                }
                outputs.push(output);
            }
            return { ...task, outputs, resultState: outputs.every((output) => output.materializedAssetId) ? "READY" : "MATERIALIZING" };
        },
        attachNode(task: MaterializeTask, nodeId: string, outputIndex: number, consumer: GenerationTaskEffectConsumer, signal?: AbortSignal) {
            const output = requireMaterializedOutput(task, outputIndex);
            return consumeEffect(attachNodeEffectKey(task.id, nodeId, outputIndex), task, consumer, output, signal);
        },
        attachMessage(task: MaterializeTask, messageId: string, outputIndex: number, consumer: GenerationTaskEffectConsumer, signal?: AbortSignal) {
            const output = requireMaterializedOutput(task, outputIndex);
            return consumeEffect(attachMessageEffectKey(task.id, messageId, outputIndex), task, consumer, output, signal);
        },
    };
}

type AssetWriter = {
    uploadImage(input: string | Blob, options?: { token?: string }): Promise<StoredImage>;
    uploadMediaFile(input: string | Blob, prefix?: string, syncId?: string, token?: string): Promise<{ url: string; storageKey: string; bytes: number; mimeType: string; width?: number; height?: number }>;
    findAssetId(effectKey: string): string | undefined;
    addImageAsset(asset: { title: string; url: string; storageKey?: string; width: number; height: number; bytes: number; mimeType: string; effectKey: string; taskId: string; outputIndex: number }): string;
    addMediaAsset(asset: { kind: "video" | "audio"; title: string; url: string; storageKey?: string; width?: number; height?: number; bytes: number; mimeType: string; effectKey: string; taskId: string; outputIndex: number }): string;
    readAsset(assetId: string): { kind: string; url: string; storageKey: string; width: number; height: number; bytes: number; mimeType: string } | undefined;
};

async function defaultAssetWriter(): Promise<AssetWriter> {
    const [{ uploadImage }, { uploadMediaFile }, { useAssetStore }] = await Promise.all([
        import("@/services/image-storage"),
        import("@/services/file-storage"),
        import("@/stores/use-asset-store"),
    ]);
    return {
        uploadImage,
        uploadMediaFile,
        findAssetId(effectKey) {
            return useAssetStore.getState().assets.find((asset) => asset.metadata?.generationEffectKey === effectKey)?.id;
        },
        addImageAsset(asset) {
            return useAssetStore.getState().addAsset({
                kind: "image",
                title: asset.title,
                coverUrl: asset.url,
                tags: ["生成"],
                source: "生成任务",
                metadata: { source: "generation-task", generationEffectKey: asset.effectKey, taskId: asset.taskId, outputIndex: asset.outputIndex },
                data: { dataUrl: asset.url, storageKey: asset.storageKey, width: asset.width, height: asset.height, bytes: asset.bytes, mimeType: asset.mimeType || "image/png" },
            });
        },
        addMediaAsset(asset) {
            const data = asset.kind === "video"
                ? { url: asset.url, storageKey: asset.storageKey, width: asset.width || 0, height: asset.height || 0, bytes: asset.bytes, mimeType: asset.mimeType || "video/mp4" }
                : { url: asset.url, storageKey: asset.storageKey, bytes: asset.bytes, mimeType: asset.mimeType || "audio/mpeg" };
            return useAssetStore.getState().addAsset({
                kind: asset.kind,
                title: asset.title,
                coverUrl: asset.kind === "video" ? asset.url : "",
                tags: ["生成"],
                source: "生成任务",
                metadata: { source: "generation-task", generationEffectKey: asset.effectKey, taskId: asset.taskId, outputIndex: asset.outputIndex },
                data,
            });
        },
        readAsset(assetId) {
            const asset = useAssetStore.getState().assets.find((item) => item.id === assetId);
            if (!asset || asset.kind === "text") return undefined;
            if (asset.kind === "image") {
                return { kind: asset.kind, url: asset.data.dataUrl, storageKey: asset.data.storageKey || "", width: asset.data.width, height: asset.data.height, bytes: asset.data.bytes, mimeType: asset.data.mimeType };
            }
            return { kind: asset.kind, url: asset.data.url, storageKey: asset.data.storageKey || "", width: asset.kind === "video" ? asset.data.width : 0, height: asset.kind === "video" ? asset.data.height : 0, bytes: asset.data.bytes || 0, mimeType: asset.data.mimeType };
        },
    };
}

function assetTitle(task: MaterializeTask, output: MaterializeOutput) {
    const label = output.mediaType === "video" ? "视频" : output.mediaType === "audio" ? "音频" : "图片";
    const prompt = task.prompt?.trim();
    return (prompt ? prompt.slice(0, 24) : `生成${label}`) + (output.outputIndex ? ` ${output.outputIndex + 1}` : "");
}

async function storedImageReference(output: MaterializeOutput, token: string | undefined, writer: AssetWriter): Promise<StoredImage> {
    const storageKey = output.storageKey?.trim() || "";
    const url = output.url?.trim() || "";
    if (isDurableMediaReference(storageKey)) {
        const shown = displayUrl(url, storageKey);
        if (!shown || shown.startsWith("data:")) throw new Error("生成图片没有可保存的引用");
        return { url: shown, storageKey, width: output.width || 0, height: output.height || 0, bytes: output.bytes || 0, mimeType: output.mimeType || "" };
    }
    if (!url) throw new Error("生成图片没有可保存的引用");
    if (!isDataOrBlob(url) && isDurableMediaReference(url)) {
        try {
            const uploaded = await writer.uploadImage(url, token ? { token } : {});
            if (!isDurableMediaReference(uploaded.storageKey) || uploaded.url.startsWith("data:")) throw new Error("生成图片没有可保存的引用");
            return uploaded;
        } catch (error) {
            if (isHttpUrl(url) || url.startsWith("/api/files/")) {
                return { url, storageKey: "", width: output.width || 0, height: output.height || 0, bytes: output.bytes || 0, mimeType: output.mimeType || "" };
            }
            throw error;
        }
    }
    const stored = await writer.uploadImage(url, token ? { token } : {});
    if (!isDurableMediaReference(stored.storageKey) || stored.url.startsWith("data:")) throw new Error("生成图片没有可保存的引用");
    return stored;
}

/** 按 effectKey 复用已有素材；没有时走 uploadImage / uploadMediaFile 和素材库，失败不会把 data URL 当成成功。 */
export async function insertOrReturnAsset(input: { task: MaterializeTask; output: MaterializeOutput; effectKey: string; signal?: AbortSignal }, writer?: AssetWriter) {
    throwIfAborted(input.signal);
    const assets = writer ?? (await defaultAssetWriter());
    const existing = assets.findAssetId(input.effectKey);
    if (existing) return existing;
    const title = assetTitle(input.task, input.output);
    const token = input.task.uploadToken;
    if (input.output.mediaType === "video" || input.output.mediaType === "audio") {
        const kind = input.output.mediaType;
        const storageKey = input.output.storageKey?.trim() || "";
        const url = input.output.url?.trim() || "";
        const label = kind === "video" ? "视频" : "音频";
        let stored = { url: displayUrl(url, storageKey), storageKey, bytes: input.output.bytes || 0, mimeType: input.output.mimeType || "", width: input.output.width, height: input.output.height };
        if (!isDurableMediaReference(storageKey)) {
            if (!url) throw new Error(`生成${label}没有可保存的引用`);
            try {
                const uploaded = await assets.uploadMediaFile(url, kind, undefined, token);
                stored = { url: uploaded.url, storageKey: uploaded.storageKey, bytes: uploaded.bytes, mimeType: uploaded.mimeType, width: uploaded.width, height: uploaded.height };
            } catch (error) {
                if (!isHttpUrl(url)) throw error;
                stored = { url, storageKey: "", bytes: input.output.bytes || 0, mimeType: input.output.mimeType || "", width: input.output.width, height: input.output.height };
            }
        }
        if (!stored.url || stored.url.startsWith("data:") || (!isDurableMediaReference(stored.storageKey) && isDataOrBlob(stored.url))) throw new Error(`生成${label}没有可保存的引用`);
        throwIfAborted(input.signal);
        return assets.addMediaAsset({ kind, title, url: stored.url, storageKey: stored.storageKey, width: stored.width, height: stored.height, bytes: stored.bytes, mimeType: stored.mimeType, effectKey: input.effectKey, taskId: input.task.id, outputIndex: input.output.outputIndex });
    }
    const stored = await storedImageReference(input.output, token, assets);
    throwIfAborted(input.signal);
    return assets.addImageAsset({ title, url: stored.url, storageKey: stored.storageKey, width: stored.width, height: stored.height, bytes: stored.bytes, mimeType: stored.mimeType, effectKey: input.effectKey, taskId: input.task.id, outputIndex: input.output.outputIndex });
}

const sharedEffects = createMemoryGenerationTaskEffectStore();
const sharedMaterializer = createGenerationTaskMaterializer({
    effects: sharedEffects,
    materializeOutput: createIdempotentMaterializeOutput({ insertOrReturnAsset }),
});

export function materializeGenerationTask(task: MaterializeTask, signal?: AbortSignal) {
    return sharedMaterializer.materialize(task, signal);
}

export function attachGenerationTaskNode(task: MaterializeTask, nodeId: string, outputIndex: number, consumer: GenerationTaskEffectConsumer, signal?: AbortSignal) {
    return sharedMaterializer.attachNode(task, nodeId, outputIndex, consumer, signal);
}

export function attachGenerationTaskMessage(task: MaterializeTask, messageId: string, outputIndex: number, consumer: GenerationTaskEffectConsumer, signal?: AbortSignal) {
    return sharedMaterializer.attachMessage(task, messageId, outputIndex, consumer, signal);
}

export async function consumeGenerationTaskNode(
    task: MaterializeTask,
    nodeId: string,
    outputIndex: number,
    consumer: (input: { task: MaterializeTask; output: MaterializeOutput; effectKey: string; signal?: AbortSignal }) => Promise<void> | void,
    options: { signal?: AbortSignal } = {},
) {
    const materialized = await materializeGenerationTask(task, options.signal);
    const output = materialized.outputs?.find((candidate) => candidate.outputIndex === outputIndex);
    if (!output?.materializedAssetId) throw new Error("生成任务输出尚未物化");
    await attachGenerationTaskNode(materialized, nodeId, outputIndex, async ({ effectKey, signal }) => {
        await consumer({ task: materialized, output, effectKey, signal });
    }, options.signal);
    return materialized;
}

export async function materializeImageOutputs(input: { taskId: string; prompt?: string; token?: string; signal?: AbortSignal; outputs: Array<{ url: string; storageKey?: string; mimeType?: string; bytes?: number; width?: number; height?: number }> }): Promise<MaterializedImage[]> {
    const task: MaterializeTask = {
        id: input.taskId,
        status: "succeeded",
        prompt: input.prompt,
        uploadToken: input.token,
        outputs: input.outputs.map((output, outputIndex) => ({ outputIndex, mediaType: "image", ...output })),
    };
    const materialized = await materializeGenerationTask(task, input.signal);
    const writer = await defaultAssetWriter();
    return (materialized.outputs || []).map((output) => {
        const asset = output.materializedAssetId ? writer.readAsset(output.materializedAssetId) : undefined;
        if (!asset || asset.kind !== "image") throw new Error("生成图片没有写入素材库");
        if (!asset.storageKey && isDataOrBlob(asset.url)) throw new Error("生成图片没有可保存的引用");
        return { assetId: output.materializedAssetId || "", url: asset.url, storageKey: asset.storageKey, width: asset.width, height: asset.height, bytes: asset.bytes, mimeType: asset.mimeType };
    });
}
