import { canvasNodeToAsset, declaredCanvasNodeAssetCategory, findCanvasNodeAsset, requiresMaterializedCanvasAsset } from "@/features/canvas/lib/canvas-node-asset";

import { type AssetGenerationInfo } from "@/shared/lib/asset-generation";



import {
    createGenerationTaskMaterializer,
    createIdempotentMaterializeOutput,
    materializeEffectKey,
    type MaterializeGenerationTaskOutput,
    type MaterializeOutput,
    type MaterializeTask,
    type MaterializedImage,
} from "./generation-task-materializer";
import { GenerationOutputAssetDeletedError, isRetryableCanvasAssetSyncError, projectGenerationTaskResult, throwIfAborted, type CanvasNodeAssetResult, type EnsureCanvasNodeAssetOptions } from "./generation-task-asset-helpers";
import { withGenerationArtifactCommitLock } from "@/shared/lib/generation-asset-repository";
import { uploadGeneratedAssetToConfiguredSources } from "./external-asset-sources";





import { createProviderNeutralGenerationTaskEffectStore } from "./provider-neutral-generation-effects";

import type { UserDataSyncService } from "@/features/canvas/services/user-data-sync";
import type { ClientStatePorts } from "@/shared/types/state-ports";
import { getActiveUserScope } from "@/shared/lib/user-scope";

import { runGenerationConsumer } from "./generation-consumer-lifecycle";
import { generationAssetId } from "@/shared/lib/generation-asset-id";

import { generationOutputAsset } from "./generation-task-output-assets";

/**
 * 生成任务产出物化运行时：绑定显式状态端口与账号同步服务，避免 services 反向依赖 store。
 * 所有待物化任务去重表归属实例，组合根只创建一份。
 */
export function createGenerationTaskAssets(ports: ClientStatePorts, userDataSync: UserDataSyncService) {
    const pendingAssetSyncs = new Map<string, { request: Promise<CanvasNodeAssetResult> }>();
    function ensureCanvasNodeAsset(options: EnsureCanvasNodeAssetOptions) {
        const scope = getActiveUserScope();
        const taskIdentity = options.taskId || options.node.metadata?.taskId || options.node.metadata?.storageKey || options.node.id;
        const identity = options.node.metadata?.imageLayerGroup || options.node.metadata?.layerExtraction || options.node.metadata?.emotionEdit?.editRegion ? `${taskIdentity}:${options.node.metadata.storageKey || ""}` : taskIdentity;
        const key = [scope, "personal", options.canvasId, options.node.id, identity].join(":");
        const pending = pendingAssetSyncs.get(key);
        if (pending) return pending.request;
        const request = runGenerationConsumer(options.signal, (signal) => persistCanvasNodeAsset({ ...options, signal })).finally(() => {
            if (pendingAssetSyncs.get(key)?.request === request) pendingAssetSyncs.delete(key);
        });
        pendingAssetSyncs.set(key, { request });
        return request;
    }

    async function persistCanvasNodeAsset(options: EnsureCanvasNodeAssetOptions): Promise<CanvasNodeAssetResult> {
        throwIfAborted(options.signal);
        const store = ports.asset;
        let asset = findCanvasNodeAsset(store.getAssets(), options.node, options.canvasId, options.taskId);
        if (!asset && options.node.metadata?.assetId) {
            await userDataSync.loadAssetsForUse([options.node.metadata.assetId]).catch(() => undefined);
            throwIfAborted(options.signal);
            asset = findCanvasNodeAsset(store.getAssets(), options.node, options.canvasId, options.taskId);
        }
        const declaredCategory = options.category || declaredCanvasNodeAssetCategory(options.node);
        let created = false;
        if (!asset) {
            if (requiresMaterializedCanvasAsset(options.node, options.taskId)) throw new Error("生成素材尚未加载，请重新读取生成结果");
            const input = canvasNodeToAsset(options.node, { canvasId: options.canvasId, source: options.source, taskId: options.taskId });
            if (!input) throw new Error("当前节点没有可保存的素材内容");
            const assetId = store.addAsset(options.category ? { ...input, category: options.category } : input);
            asset = store.getAssets().find((item) => item.id === assetId);
            created = true;
        }
        if (!asset) throw new Error("素材写入本地失败");
        if (declaredCategory && asset.category !== declaredCategory) {
            store.updateAsset(asset.id, { category: declaredCategory });
            asset = store.getAssets().find((item) => item.id === asset?.id) || asset;
        }
        if (!userDataSync.hasRemoteUserDataSyncSession()) return { assetId: asset.id, created, syncPending: false };
        try {
            await userDataSync.saveRemoteUserDataNow([]);
            throwIfAborted(options.signal);
            return { assetId: asset.id, created, syncPending: false };
        } catch (error) {
            if (!isRetryableCanvasAssetSyncError(error)) throw error;
            return { assetId: asset.id, created, syncPending: true };
        }
    }


const materializeGenerationOutput: MaterializeGenerationTaskOutput = createIdempotentMaterializeOutput({
        async insertOrReturnAsset(input) {
            const scope = getActiveUserScope();
            const assetId = await withGenerationArtifactCommitLock(scope, async () => {
                throwIfAborted(input.signal);
                const asset = await generationOutputAsset(input, scope);
                throwIfAborted(input.signal);
                const createdAssetId = await ports.asset.addGenerationAsset(input.effectKey, asset, input.signal);
                throwIfAborted(input.signal);
                return createdAssetId;
            });
            const storedAsset = ports.asset.getAssets().find((candidate) => candidate.id === assetId);
            if (storedAsset) {
                const syncResult = await uploadGeneratedAssetToConfiguredSources(storedAsset, ports.plugin, input.signal);
                throwIfAborted(input.signal);
                if (syncResult.records.length) {
                    const currentAsset = ports.asset.getAssets().find((candidate) => candidate.id === assetId) || storedAsset;
                    ports.asset.updateAsset(assetId, {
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

    async function materializeGenerationTaskAssets(task: MaterializeTask, signal?: AbortSignal): Promise<MaterializeTask> {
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
            const tombstones = await ports.asset.readTombstones(scope);
            ensureCurrentScope();
            return tombstones;
        };

        const initialTombstones = await readTombstones();
        if (assetIds.some((id) => Boolean(initialTombstones[id]))) throw new GenerationOutputAssetDeletedError();

        const loadedIds = new Set(ports.asset.getAssets().map((asset) => asset.id));
        const missingIds = assetIds.filter((id) => !loadedIds.has(id));
        if (missingIds.length) {
            try {
                await userDataSync.loadAssetsForUse(missingIds);
            } catch (error) {
                if (error instanceof Error && error.name === "AbortError") throw error;
            }
        }
        ensureCurrentScope();
        const tombstones = await readTombstones();
        if (assetIds.some((id) => Boolean(tombstones[id]))) throw new GenerationOutputAssetDeletedError();

        const availableIds = new Set(ports.asset.getAssets().map((asset) => asset.id));
        for (const output of materialized.outputs || []) {
            if (!output.materializedAssetId || availableIds.has(output.materializedAssetId)) continue;
            const effectKey = materializeEffectKey(task.id, output.outputIndex);
            if ((await generationAssetId(effectKey)) !== output.materializedAssetId) throw new Error("生成任务输出素材不存在");
            const result = await materializeGenerationOutput({ task: projected, output, effectKey, signal });
            ensureCurrentScope();
            if (result.materializedAssetId !== output.materializedAssetId) throw new Error("生成任务输出素材不存在");
            availableIds.add(result.materializedAssetId);
        }
        const unavailableId = assetIds.find((id) => !new Set(ports.asset.getAssets().map((asset) => asset.id)).has(id));
        if (unavailableId) throw new Error("生成任务输出素材不存在");
        return materialized;
    }

    function materializeGenerationTask(task: MaterializeTask, signal?: AbortSignal) {
        return materializeGenerationTaskAssets(task, signal);
    }

    function attachGenerationTaskNode(task: MaterializeTask, nodeId: string, outputIndex: number, consumer: Parameters<ReturnType<typeof generationTaskMaterializer>["attachNode"]>[3], signal?: AbortSignal) {
        return generationTaskMaterializer().attachNode(task, nodeId, outputIndex, consumer, signal);
    }

    function attachGenerationTaskMessage(task: MaterializeTask, messageId: string, outputIndex: number, consumer: Parameters<ReturnType<typeof generationTaskMaterializer>["attachMessage"]>[3], signal?: AbortSignal) {
        return generationTaskMaterializer().attachMessage(task, messageId, outputIndex, consumer, signal);
    }

    function resumeGenerationTaskAgent(task: MaterializeTask, continuationId: string, consumer: Parameters<ReturnType<typeof generationTaskMaterializer>["resumeAgent"]>[2], signal?: AbortSignal) {
        return generationTaskMaterializer().resumeAgent(task, continuationId, consumer, signal);
    }

    async function consumeGenerationTaskNode(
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

    async function consumeGenerationTaskAgent(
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

    async function insertOrReturnAsset(input: { task: MaterializeTask; output: MaterializeOutput; effectKey: string; signal?: AbortSignal }) {
        const result = await materializeGenerationOutput(input);
        if (!result.materializedAssetId) throw new Error("生成结果没有写入素材库");
        return result.materializedAssetId;
    }

    function readStoredAsset(assetId: string) {
        const asset = ports.asset.getAssets().find((item) => item.id === assetId);
        if (!asset || asset.kind === "text") return undefined;
        if (asset.kind === "image") {
            return { kind: asset.kind, url: asset.data.dataUrl, storageKey: asset.data.storageKey || "", width: asset.data.width, height: asset.data.height, bytes: asset.data.bytes, mimeType: asset.data.mimeType };
        }
        return { kind: asset.kind, url: asset.data.url, storageKey: asset.data.storageKey || "", width: asset.kind === "video" ? asset.data.width : 0, height: asset.kind === "video" ? asset.data.height : 0, bytes: asset.data.bytes || 0, mimeType: asset.data.mimeType };
    }

    async function materializeImageOutputs(input: {
        taskId: string;
        prompt?: string;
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

    return {
        ensureCanvasNodeAsset,
        materializeGenerationTaskAssets,
        materializeGenerationTask,
        attachGenerationTaskNode,
        attachGenerationTaskMessage,
        resumeGenerationTaskAgent,
        consumeGenerationTaskNode,
        consumeGenerationTaskAgent,
        insertOrReturnAsset,
        materializeImageOutputs,
    };
}


export type GenerationTaskAssetsService = ReturnType<typeof createGenerationTaskAssets>;
