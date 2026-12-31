import type { CanvasImageTask, CanvasImageTaskOptions } from "@/shared/api/image";
import { batchCanvasImageTaskStatus as requestBatchCanvasImageTaskStatus, createCanvasImageTask as requestCreateCanvasImageTask, pollCanvasImageTaskStatus as requestPollCanvasImageTaskStatus } from "@/shared/api/image";
import { createCanvasMediaAssetService, installCanvasMediaAssetService } from "@/features/canvas";
import { createCanvasGenerationLiveProjectAdapter, createCanvasGenerationPersistencePort, isCanvasGenerationDurableAckError } from "@/features/canvas";
import { createGenerationTaskAssets } from "@/features/canvas";
import type { ClientRuntimePorts } from "@/shared/runtime-bridge";
import type { ClientStatePorts } from "@/shared/types/state-ports";
import { createUserDataSync, configureCanvasEditLeaseTransport, createCanvasRemoteHttpAdapter } from "@/features/canvas";
import { assetStatePort } from "@/features/asset-state";
import { canvasStatePort } from "@/features/canvas";
import { pluginStatePort } from "@/shared/stores/use-plugin-store";
import { generationTaskCompletedStatus } from "@/shared/lib/generation-task-status";
import { mediaFromGenerationTask } from "@/shared/api/generation-task/generation-task";
import { refreshCurrentUser } from "@/shared/auth/auth-session";
import { sanitizeAssetGenerationInfo, type AssetGenerationInfo } from "@/shared/lib/asset-generation";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import { bindCanvasAssetReferences } from "@/shared/lib/canvas-projects-provider";
import { getActiveUserScope } from "@/shared/lib/user-scope";

/**
 * 前端组合根：
 * - 将真实 store 适配为显式端口对象，注入各运行时服务；
 * - 由 app 构造一次并安装到 shared 具名端口；
 * - 生成完成协议在此物化素材并刷新余额，API 层只负责传输。
 */
export function createClientRuntime() {
    const clientStatePorts: ClientStatePorts = {
        canvas: canvasStatePort,
        asset: assetStatePort,
        plugin: pluginStatePort,
    };

    bindCanvasAssetReferences({
        referencedAssetIds: () => canvasStatePort.getProjects().flatMap((project) => project.nodes.flatMap((node) => (node.metadata?.assetId ? [node.metadata.assetId] : []))),
        referencedStorageKeys: () => {
            const keys: string[] = [];
            const push = (value?: string) => {
                const trimmed = value?.trim();
                if (trimmed) keys.push(trimmed);
            };
            for (const project of canvasStatePort.getProjects()) {
                for (const node of project.nodes) {
                    const meta = node.metadata;
                    if (!meta) continue;
                    push(meta.storageKey);
                    push(meta.drawingStorageKey);
                    push(meta.mask);
                    if (Array.isArray(meta.references)) {
                        for (const ref of meta.references) push(ref);
                    }
                    if (meta.characterCard) {
                        push(meta.characterCard.voiceSampleResourceKey);
                        push(meta.characterCard.voiceSampleUrl);
                        for (const outfit of meta.characterCard.outfits || []) {
                            push(outfit.storageKey);
                            push(outfit.previewUrl);
                        }
                    }
                    if (meta.productCard) {
                        for (const img of meta.productCard.images || []) {
                            push(img.storageKey);
                            push(img.previewUrl);
                        }
                    }
                    // mediaConversion 的结果键已落于 meta.storageKey；若有额外资源引用一并透传。
                    if (meta.mediaConversion && typeof meta.mediaConversion === "object") {
                        const conv = meta.mediaConversion as Record<string, unknown>;
                        if (typeof conv.storageKey === "string") push(conv.storageKey);
                    }
                }
            }
            return keys;
        },
    });

    const mediaAssets = createCanvasMediaAssetService({ assets: assetStatePort, scope: getActiveUserScope });
    installCanvasMediaAssetService(mediaAssets);
    const canvasRemote = createCanvasRemoteHttpAdapter();
    configureCanvasEditLeaseTransport(canvasRemote.changeCanvasEditLease);
    const userDataSync = createUserDataSync(clientStatePorts, mediaAssets, canvasRemote);
    const generationTaskAssets = createGenerationTaskAssets(clientStatePorts, userDataSync, mediaAssets);
    const canvasGenerationRuntime = createCanvasGenerationPersistencePort(clientStatePorts, userDataSync, generationTaskAssets, mediaAssets);

    async function refreshCreditsAfterGeneration() {
        await refreshCurrentUser().catch(() => undefined);
    }

    async function materializeCompletedImageTask(task: CanvasImageTask, fallbackGeneration?: AssetGenerationInfo): Promise<CanvasImageTask> {
        const generation = sanitizeAssetGenerationInfo(task.generation) ?? sanitizeAssetGenerationInfo(fallbackGeneration);
        if (!generationTaskCompletedStatus(task.status) || !task.id) return generation ? { ...task, generation } : task;
        const media = mediaFromGenerationTask(task, "image");
        if (!media.urls.length) return generation ? { ...task, generation } : task;
        const imageStorage = await generationTaskAssets.materializeImageOutputs({
            taskId: task.id,
            prompt: task.prompt,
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
        const stored = imageStorage[0];
        return {
            ...task,
            ...(generation ? { generation } : {}),
            ...(stored ? { storageKey: stored.storageKey, bytes: stored.bytes, mimeType: stored.mimeType, width: stored.width, height: stored.height } : {}),
            url: imageStorage.map((image) => image.url)[0] || "",
            imageStorage,
            outputs: imageStorage.map((image, outputIndex) => ({
                outputIndex,
                mediaType: "image" as const,
                providerArtifactRef: image.storageKey,
                materializedAssetId: image.assetId,
            })),
        };
    }

    async function createCanvasImageTask(
        config: AiConfig & { seedIndex?: number; seedCount?: number },
        prompt: string,
        references: ReferenceImage[],
        options: Omit<CanvasImageTaskOptions, "runtime">,
    ) {
        const task = await requestCreateCanvasImageTask(config, prompt, references, options);
        const materialized = await materializeCompletedImageTask(task, options.generation);
        await refreshCreditsAfterGeneration();
        return materialized;
    }

    async function pollCanvasImageTaskStatus(taskId: string, signal?: AbortSignal, fallbackGeneration?: AssetGenerationInfo) {
        const task = await requestPollCanvasImageTaskStatus(taskId, signal, fallbackGeneration);
        const materialized = await materializeCompletedImageTask(task, fallbackGeneration);
        if (generationTaskCompletedStatus(materialized.status)) await refreshCreditsAfterGeneration();
        return materialized;
    }

    async function batchCanvasImageTaskStatus(
        config: AiConfig,
        ids: string[],
        generation?: AssetGenerationInfo | ((taskId: string) => AssetGenerationInfo | undefined),
    ) {
        const tasks = await requestBatchCanvasImageTaskStatus(config, ids, generation);
        const materialized = await Promise.all(
            tasks.map((task) => materializeCompletedImageTask(task, typeof generation === "function" ? generation(task.id) : generation)),
        );
        if (materialized.some((task) => generationTaskCompletedStatus(task.status))) await refreshCreditsAfterGeneration();
        return materialized;
    }

    const ports: ClientRuntimePorts = {
        session: {
            hasRemoteUserDataSyncSession: userDataSync.hasRemoteUserDataSyncSession,
            saveRemoteUserDataNow: userDataSync.saveRemoteUserDataNow,
            saveRemoteCanvasIfDirty: userDataSync.saveRemoteCanvasIfDirty,
            subscribeRemoteUserDataReady: userDataSync.subscribeRemoteUserDataReady,
            getCanvasSyncOutboxSnapshot: userDataSync.getCanvasSyncOutboxSnapshot,
            subscribeCanvasSyncOutbox: userDataSync.subscribeCanvasSyncOutbox,
            resolveCanvasConflictWithRemote: userDataSync.resolveCanvasConflictWithRemote,
        },
        canvas: {
            deleteCanvasProjectsWithRemoteSync: userDataSync.deleteCanvasProjectsWithRemoteSync,
            localPendingCanvasProjects: userDataSync.localPendingCanvasProjects,
            listPendingCanvasDeletes: userDataSync.listPendingCanvasDeletes,
            retryPendingCanvasDeletes: userDataSync.retryPendingCanvasDeletes,
            cancelPendingCanvasDeletes: userDataSync.cancelPendingCanvasDeletes,
            loadCanvasProjectForEditing: userDataSync.loadCanvasProjectForEditing,
            refreshRemoteCanvasProject: userDataSync.refreshRemoteCanvasProject,
            applyRemoteAgentCanvasChange: userDataSync.applyRemoteAgentCanvasChange,
            ensureCanvasNodeAsset: generationTaskAssets.ensureCanvasNodeAsset,
            consumeGenerationTaskNode: generationTaskAssets.consumeGenerationTaskNode,
            createCanvasGenerationLiveProjectAdapter,
            registerCanvasGenerationLiveProject: canvasGenerationRuntime.registerCanvasGenerationLiveProject,
            applyCanvasGenerationTaskNodeEffect: canvasGenerationRuntime.applyCanvasGenerationTaskNodeEffect,
            canvasGenerationEffectKey: canvasGenerationRuntime.canvasGenerationEffectKey,
            isCanvasGenerationDurableAckError,
        },
        assets: {
            deleteAssetsWithRemoteSync: userDataSync.deleteAssetsWithRemoteSync,
            rememberAssetsForUse: userDataSync.rememberAssetsForUse,
            localUnsyncedAssets: userDataSync.localUnsyncedAssets,
            loadAssetsForUse: userDataSync.loadAssetsForUse,
            loadAssetLibraryPage: userDataSync.loadAssetLibraryPage,
            materializeGenerationTask: generationTaskAssets.materializeGenerationTask,
            materializeImageOutputs: generationTaskAssets.materializeImageOutputs,
            insertOrReturnAsset: generationTaskAssets.insertOrReturnAsset,
        },
        generation: {
            createCanvasImageTask,
            pollCanvasImageTaskStatus,
            batchCanvasImageTaskStatus,
        },
    };

    return {
        ports,
        sync: {
            initializeRemoteUserDataSession: userDataSync.initializeRemoteUserDataSession,
            installRemoteUserDataAutoSync: userDataSync.installRemoteUserDataAutoSync,
            resetRemoteUserDataSync: userDataSync.resetRemoteUserDataSync,
            scheduleRemoteUserDataSync: userDataSync.scheduleRemoteUserDataSync,
            setRemoteUserDataSyncEnabled: userDataSync.setRemoteUserDataSyncEnabled,
            syncRemoteUserData: userDataSync.syncRemoteUserData,
        },
    };
}

export type ClientRuntimeHandle = ReturnType<typeof createClientRuntime>;
