import type { AssetGenerationInfo } from "@/lib/asset-generation";

export type MaterializeOutput = {
    outputIndex: number;
    mediaType: string;
    providerArtifactRef?: string;
    storageKey?: string;
    materializedAssetId?: string;
    /** 仅用于本地 imageStorage 展示，不得写入 outputs 合同 */
    url?: string;
    mimeType?: string;
    bytes?: number;
    width?: number;
    height?: number;
    durationMs?: number;
};

/** 物化只依赖任务 id、状态和输出引用。页面上的 GenerationTask 可以直接传入。 */
export type MaterializeTask = {
    id: string;
    status: string;
    prompt?: string;
    uploadToken?: string;
    resultJson?: string;
    resultState?: string;
    outputs?: MaterializeOutput[];
    generation?: AssetGenerationInfo;
    clientContext?: {
        nodeId?: string;
        batchId?: string;
        batchIndex?: number;
        batchCount?: number;
        conversationId?: string;
        messageId?: string;
        assetTitle?: string;
    };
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

export type MaterializedImage = {
    url: string;
    storageKey: string;
    width: number;
    height: number;
    bytes: number;
    mimeType: string;
    assetId: string;
};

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
    if (text.startsWith("image:")) return false;
    if (isHttpUrl(text) || text.startsWith("/api/resources/")) return true;
    return ["file:", "video:", "resource:", "comfy:"].some((prefix) => text.startsWith(prefix));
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

export function agentResumeEffectKey(taskId: string, continuationId: string) {
    return `agent-resume:${taskId}:${continuationId}`;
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

    async function consumeEffect(
        effectKey: string,
        task: MaterializeTask,
        consumer: GenerationTaskEffectConsumer,
        output: MaterializeOutput | undefined,
        signal?: AbortSignal,
        options: { consumerResolveCommits?: boolean } = {},
    ) {
        const claim = await claimWhenAvailable(effectKey, task.id, signal);
        if (claim.status === "completed") return "completed" as const;
        const heartbeat = startLeaseHeartbeat(effectKey, task.id, claim.binding, signal);
        try {
            throwIfAborted(heartbeat.signal);
            await consumer({ task, output, effectKey, signal: heartbeat.signal });
            if (!options.consumerResolveCommits) throwIfAborted(heartbeat.signal);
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
        resumeAgent(task: MaterializeTask, continuationId: string, consumer: GenerationTaskEffectConsumer, signal?: AbortSignal) {
            return consumeEffect(agentResumeEffectKey(task.id, continuationId), task, consumer, undefined, signal, { consumerResolveCommits: true });
        },
    };
}
