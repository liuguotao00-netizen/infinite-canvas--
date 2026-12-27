import pRetry, { AbortError as PRetryAbortError } from "p-retry";
import { parseBackendGenerationResult, stringifyGenerationResultJson } from "@/shared/api/generation-task/generation-task-media";
import { type BackendGenerationResult, type GenerationMediaRef } from "@/shared/api/generation-task/generation-task-types";
import { remoteErrorInfo } from "@/features/canvas/services/ports/canvas-remote";
import type { MaterializeOutput, MaterializeTask } from "./generation-task-materializer";
import type { CanvasAssetSource } from "@/features/canvas/lib/canvas-node-asset";
import type { NewAsset } from "@/shared/types/asset";
import type { CanvasNodeData } from "@/shared/types/canvas";

export function throwIfAborted(signal?: AbortSignal) {
    if (signal?.aborted) throw new DOMException("The operation was aborted", "AbortError");
}

export type EnsureCanvasNodeAssetOptions = {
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
    const delayMs = Math.min(MAX_RATE_LIMIT_RETRY_MS, DEFAULT_RATE_LIMIT_RETRY_MS);
    return pRetry(
        async () => {
            throwIfAborted(options.signal);
            try {
                return await operation();
            } catch (error) {
                if (remoteErrorInfo(error)?.status !== 429) {
                    throw new PRetryAbortError(error instanceof Error ? error : new Error(String(error)));
                }
                throw error;
            }
        },
        {
            retries: maxRetries,
            minTimeout: 0,
            maxTimeout: 0,
            factor: 1,
            signal: options.signal,
            // 429 限流使用业务约定的固定等待窗口，由注入的 wait 控制。
            onFailedAttempt: async ({ retriesLeft }) => {
                if (retriesLeft > 0) await wait(delayMs, options.signal);
            },
        },
    );
}

export function isRetryableCanvasAssetSyncError(error: unknown) {
    if (error instanceof DOMException && error.name === "AbortError") return false;
    const info = remoteErrorInfo(error);
    if (info) {
        return !info.status || info.status >= 500 || info.status === 429 || info.reason === "canvas_media_assets_pending";
    }
    if (typeof error === "object" && error !== null && "permanent" in error) return (error as { permanent?: unknown }).permanent !== true;
    return true;
}



export function generationTaskMedia(task: MaterializeTask): GenerationMediaRef[] {
    const parsed = parseBackendGenerationResult({ resultJson: task.resultJson, text: undefined });
    return parsed.media?.length ? parsed.media : [];
}

export function mediaItemForOutput(media: GenerationMediaRef[], output: MaterializeOutput) {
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
        : [];

    return {
        ...task,
        ...(result ? { resultJson: stringifyGenerationResultJson({ mode: result.mode, text: result.text, media }) } : {}),
        outputs,
        ...(outputs.length && !outputs.every((output) => output.materializedAssetId) ? { resultState: "PENDING_MATERIALIZATION" } : {}),
    };
}

export class GenerationOutputAssetDeletedError extends Error {
    constructor() {
        super("生成任务输出素材已被用户删除");
        this.name = "GenerationOutputAssetDeletedError";
    }
}


