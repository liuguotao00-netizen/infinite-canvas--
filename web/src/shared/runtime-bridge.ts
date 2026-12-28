/**
 * 客户端运行时具名端口（shared 层）：
 * 组合根 `features/runtime` 由 app 显式构造并安装；业务 feature 通过本模块的具名函数或 React hook 调用。
 * 禁止字符串注册表、any[] 与返回值强转。
 */
import { createContext, createElement, useContext, type ReactNode } from "react";

import type { Asset } from "@/shared/types/asset";
import type { CanvasAgentChangeEvent } from "@/shared/types/state-ports";
import type { CanvasAssistantSession, CanvasConnection, CanvasNodeData, CanvasProject } from "@/shared/types/canvas";
import type { AssetGenerationInfo } from "@/shared/lib/asset-generation";
import type { UploadedImage } from "@/shared/media/image-storage";
import type { CanvasImageTask, CanvasImageTaskOptions } from "@/shared/api/image";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import type { Dispatch, SetStateAction } from "react";

export type RuntimeGenerationOutput = {
    outputIndex: number;
    mediaType?: string;
    providerArtifactRef?: string;
    storageKey?: string;
    materializedAssetId?: string;
    mimeType?: string;
    bytes?: number;
    width?: number;
    height?: number;
    url?: string;
};

export type RuntimeGenerationTask = {
    id: string;
    status: string;
    prompt?: string;
    resultJson?: string;
    generation?: AssetGenerationInfo;
    outputs?: RuntimeGenerationOutput[];
};

export type AssetLibraryPageResult = {
    assets: Asset[];
    kindCounts: Record<string, number>;
    categoryCounts: Record<string, number>;
    folderCounts: Record<string, number>;
    page: number;
    pageSize: number;
    total: number;
    hasMore: boolean;
};

export type AssetLibraryPageOptions = {
    page: number;
    pageSize: number;
    kind?: string;
    category?: string;
    folderId?: string;
    uncategorized?: boolean;
    status?: string;
    query?: string;
    signal?: AbortSignal;
};

export type GenerationTaskConsumePayload = {
    task: RuntimeGenerationTask;
    output: RuntimeGenerationOutput;
    signal?: AbortSignal;
};

export type CanvasSyncOutboxMutationItem = {
    projectId: string;
    projectTitle: string;
    mutationId: string;
    baseRevision?: number;
    operationCount: number;
    updatedAt: string;
    repairCount: number;
    reconcileCount: number;
};

export type CanvasSyncOutboxDeleteItem = {
    projectId: string;
    title?: string;
    requestedAt: string;
    error?: string;
};

export type CanvasSyncOutboxSnapshot = {
    phase: "inactive" | "hydrating" | "ready" | "failed";
    syncing: boolean;
    syncQueued: boolean;
    retryAttempt: number;
    pendingMutations: CanvasSyncOutboxMutationItem[];
    pendingDeletes: CanvasSyncOutboxDeleteItem[];
};

const EMPTY_CANVAS_SYNC_OUTBOX_SNAPSHOT: CanvasSyncOutboxSnapshot = {
    phase: "inactive",
    syncing: false,
    syncQueued: false,
    retryAttempt: 0,
    pendingMutations: [],
    pendingDeletes: [],
};

export type AccountSyncPort = {
    hasRemoteUserDataSyncSession(): boolean;
    saveRemoteUserDataNow(input?: string | readonly string[]): Promise<void>;
    saveRemoteCanvasIfDirty(projectId: string): Promise<boolean>;
    subscribeRemoteUserDataReady(listener: () => void | Promise<void>): () => void;
    getCanvasSyncOutboxSnapshot(): CanvasSyncOutboxSnapshot;
    subscribeCanvasSyncOutbox(listener: () => void): () => void;
    resolveCanvasConflictWithRemote(projectId: string): Promise<void>;
};

export type CanvasGenerationLiveProjectAdapterInput = {
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef?: { current: CanvasConnection[] };
    chatSessionsRef?: { current: CanvasAssistantSession[] };
    activeChatIdRef?: { current: string | null };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections?: Dispatch<SetStateAction<CanvasConnection[]>>;
    setChatSessions?: Dispatch<SetStateAction<CanvasAssistantSession[]>>;
    setActiveChatId?: Dispatch<SetStateAction<string | null>>;
};

type CanvasGenerationLiveProjectReadState = {
    nodes: CanvasNodeData[];
    connections?: CanvasConnection[];
    chatSessions?: CanvasAssistantSession[];
    activeChatId?: string | null;
};

export type CanvasGenerationLiveProjectAdapter = {
    read: () => CanvasGenerationLiveProjectReadState;
    write: (state: Pick<CanvasProject, "nodes" | "connections" | "chatSessions" | "activeChatId">) => void;
};

export type CanvasGenerationTaskNodeEffectInput = {
    projectId: string;
    nodeId: string;
    task: RuntimeGenerationTask;
    output: RuntimeGenerationOutput;
    effectKey: string;
    signal?: AbortSignal;
    nodesRef: { current: CanvasNodeData[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    previousNodes: CanvasNodeData[];
    appliedNodes: CanvasNodeData[];
    previousConnections?: CanvasConnection[];
    connections?: CanvasConnection[];
    setConnections?: Dispatch<SetStateAction<CanvasConnection[]>>;
};

export type CanvasRuntimePort = {
    deleteCanvasProjectsWithRemoteSync(ids: string[]): Promise<void>;
    localPendingCanvasProjects(): CanvasProject[];
    listPendingCanvasDeletes(): Array<{ projectId: string; title?: string; requestedAt: string; error?: string }>;
    retryPendingCanvasDeletes(): Promise<void>;
    cancelPendingCanvasDeletes(ids: string[]): Promise<void>;
    loadCanvasProjectForEditing(id: string, options?: { onLoad?: (project: CanvasProject) => void }): Promise<CanvasProject | undefined>;
    refreshRemoteCanvasProject(id: string, targetRevision?: number): Promise<unknown>;
    applyRemoteAgentCanvasChange(canvasId: string, event: CanvasAgentChangeEvent): Promise<"applied" | "skipped" | "reloaded" | "deferred" | "missing" | "stale" | undefined>;
    ensureCanvasNodeAsset(input: {
        canvasId: string;
        node: CanvasNodeData;
        source?: string;
        taskId?: string;
        signal?: AbortSignal;
    }): Promise<{ assetId: string; created?: boolean; syncPending?: boolean }>;
    consumeGenerationTaskNode(
        task: RuntimeGenerationTask,
        nodeId: string,
        outputIndex: number,
        apply: (payload: GenerationTaskConsumePayload) => Promise<void> | void,
        options?: { signal?: AbortSignal; managed?: true },
    ): Promise<unknown>;
    createCanvasGenerationLiveProjectAdapter(input: CanvasGenerationLiveProjectAdapterInput): CanvasGenerationLiveProjectAdapter;
    registerCanvasGenerationLiveProject(input: {
        scope: string;
        projectId: string;
        adapter: CanvasGenerationLiveProjectAdapter;
    }): () => void;
    applyCanvasGenerationTaskNodeEffect(input: CanvasGenerationTaskNodeEffectInput): Promise<void>;
    canvasGenerationEffectKey(taskId: string, nodeId: string): string;
    isCanvasGenerationDurableAckError(error: unknown): boolean;
};

export type AssetRuntimePort = {
    deleteAssetsWithRemoteSync(ids: string[], options?: { purge?: boolean }): Promise<void>;
    rememberAssetsForUse(assets: Asset[]): void;
    localUnsyncedAssets(assets: Asset[]): Asset[];
    loadAssetsForUse(ids: Iterable<string>): Promise<void>;
    loadAssetLibraryPage(options: AssetLibraryPageOptions): Promise<AssetLibraryPageResult>;
    materializeGenerationTask(input: RuntimeGenerationTask): Promise<unknown>;
    materializeImageOutputs(input: {
        taskId: string;
        prompt?: string;
        resultJson?: string;
        generation?: AssetGenerationInfo;
        outputs: RuntimeGenerationOutput[];
    }): Promise<Array<UploadedImage & { assetId?: string }>>;
    insertOrReturnAsset(input: { task?: RuntimeGenerationTask; output?: RuntimeGenerationOutput; effectKey?: string }): Promise<string>;
};

export type GenerationRuntimePort = {
    createCanvasImageTask(
        config: AiConfig & { seedIndex?: number; seedCount?: number },
        prompt: string,
        references: ReferenceImage[],
        options: Omit<CanvasImageTaskOptions, "runtime">,
    ): Promise<CanvasImageTask>;
    pollCanvasImageTaskStatus(taskId: string, signal?: AbortSignal, fallbackGeneration?: AssetGenerationInfo): Promise<CanvasImageTask>;
    batchCanvasImageTaskStatus(
        config: AiConfig,
        ids: string[],
        generation?: AssetGenerationInfo | ((taskId: string) => AssetGenerationInfo | undefined),
    ): Promise<CanvasImageTask[]>;
};

export type ClientRuntimePorts = {
    session: AccountSyncPort;
    canvas: CanvasRuntimePort;
    assets: AssetRuntimePort;
    generation: GenerationRuntimePort;
};

let installedRuntime: ClientRuntimePorts | null = null;
const ClientRuntimeContext = createContext<ClientRuntimePorts | null>(null);

/** 由 app 入口安装一次稳定运行时；重复安装同一引用保持幂等。 */
export function installClientRuntime(runtime: ClientRuntimePorts) {
    if (installedRuntime && installedRuntime !== runtime) {
        throw new Error("客户端运行时已安装，禁止重复注册");
    }
    installedRuntime = runtime;
}

export function getClientRuntime(): ClientRuntimePorts {
    if (!installedRuntime) {
        throw new Error("客户端运行时尚未初始化，请确认应用入口已构造并安装运行时");
    }
    return installedRuntime;
}

/** 测试卸载运行时，避免用例之间串扰。 */
export function resetClientRuntimeForTests() {
    installedRuntime = null;
}

export function ClientRuntimeProvider({ runtime, children }: { runtime: ClientRuntimePorts; children: ReactNode }) {
    return createElement(ClientRuntimeContext.Provider, { value: runtime }, children);
}

export function useClientRuntime(): ClientRuntimePorts {
    return useContext(ClientRuntimeContext) ?? getClientRuntime();
}

export function hasRemoteUserDataSyncSession(): boolean {
    return getClientRuntime().session.hasRemoteUserDataSyncSession();
}
export function saveRemoteUserDataNow(input?: string | readonly string[]): Promise<void> {
    return getClientRuntime().session.saveRemoteUserDataNow(input);
}
export function saveRemoteCanvasIfDirty(projectId: string): Promise<boolean> {
    return getClientRuntime().session.saveRemoteCanvasIfDirty(projectId);
}
export function subscribeRemoteUserDataReady(listener: () => void | Promise<void>): () => void {
    return getClientRuntime().session.subscribeRemoteUserDataReady(listener);
}
/** 读取当前画布同步 Outbox 快照；运行时未安装时返回稳定空快照，兼容 useSyncExternalStore。 */
export function getCanvasSyncOutboxSnapshot(): CanvasSyncOutboxSnapshot {
    if (!installedRuntime) return EMPTY_CANVAS_SYNC_OUTBOX_SNAPSHOT;
    return installedRuntime.session.getCanvasSyncOutboxSnapshot();
}
/** 订阅画布同步 Outbox 变化；运行时未安装时返回 noop 退订。 */
export function subscribeCanvasSyncOutbox(listener: () => void): () => void {
    if (!installedRuntime) return () => undefined;
    return installedRuntime.session.subscribeCanvasSyncOutbox(listener);
}
/** 冲突态安全逃生通道：先备份本地恢复副本，再清除阻塞日志并采用云端最新画布。 */
export function resolveCanvasConflictWithRemote(projectId: string): Promise<void> {
    return getClientRuntime().session.resolveCanvasConflictWithRemote(projectId);
}

export function deleteCanvasProjectsWithRemoteSync(ids: string[]): Promise<void> {
    return getClientRuntime().canvas.deleteCanvasProjectsWithRemoteSync(ids);
}
export function localPendingCanvasProjects(): CanvasProject[] {
    return getClientRuntime().canvas.localPendingCanvasProjects();
}
export function listPendingCanvasDeletes(): Array<{ projectId: string; title?: string; requestedAt: string; error?: string }> {
    return getClientRuntime().canvas.listPendingCanvasDeletes();
}
export function retryPendingCanvasDeletes(): Promise<void> {
    return getClientRuntime().canvas.retryPendingCanvasDeletes();
}
export function cancelPendingCanvasDeletes(ids: string[]): Promise<void> {
    return getClientRuntime().canvas.cancelPendingCanvasDeletes(ids);
}
export function loadCanvasProjectForEditing(id: string, options: { onLoad?: (project: CanvasProject) => void } = {}): Promise<CanvasProject | undefined> {
    return getClientRuntime().canvas.loadCanvasProjectForEditing(id, options);
}
export function refreshRemoteCanvasProject(id: string, targetRevision?: number): Promise<unknown> {
    return getClientRuntime().canvas.refreshRemoteCanvasProject(id, targetRevision);
}

export function applyRemoteAgentCanvasChange(canvasId: string, event: CanvasAgentChangeEvent) {
    return getClientRuntime().canvas.applyRemoteAgentCanvasChange(canvasId, event);
}

export function deleteAssetsWithRemoteSync(ids: string[], options?: { purge?: boolean }): Promise<void> {
    return getClientRuntime().assets.deleteAssetsWithRemoteSync(ids, options);
}
export function rememberAssetsForUse(assets: Asset[]): void {
    getClientRuntime().assets.rememberAssetsForUse(assets);
}
export function localUnsyncedAssets(assets: Asset[]): Asset[] {
    return getClientRuntime().assets.localUnsyncedAssets(assets);
}
export function loadAssetsForUse(ids: Iterable<string>): Promise<void> {
    return getClientRuntime().assets.loadAssetsForUse(ids);
}
export function loadAssetLibraryPage(options: AssetLibraryPageOptions): Promise<AssetLibraryPageResult> {
    return getClientRuntime().assets.loadAssetLibraryPage(options);
}

export function ensureCanvasNodeAsset(input: {
    canvasId: string;
    node: CanvasNodeData;
    source?: string;
    taskId?: string;
    signal?: AbortSignal;
}): Promise<{ assetId: string; created?: boolean; syncPending?: boolean }> {
    return getClientRuntime().canvas.ensureCanvasNodeAsset(input);
}
export function materializeGenerationTask(input: RuntimeGenerationTask): Promise<unknown> {
    return getClientRuntime().assets.materializeGenerationTask(input);
}
export function materializeImageOutputs(input: {
    taskId: string;
    prompt?: string;
    resultJson?: string;
    generation?: AssetGenerationInfo;
    outputs: RuntimeGenerationOutput[];
}): Promise<Array<UploadedImage & { assetId?: string }>> {
    return getClientRuntime().assets.materializeImageOutputs(input);
}
export function insertOrReturnAsset(input: { task?: RuntimeGenerationTask; output?: RuntimeGenerationOutput; effectKey?: string }): Promise<string> {
    return getClientRuntime().assets.insertOrReturnAsset(input);
}
export function consumeGenerationTaskNode(
    task: RuntimeGenerationTask,
    nodeId: string,
    outputIndex: number,
    apply: (payload: GenerationTaskConsumePayload) => Promise<void> | void,
    options?: { signal?: AbortSignal },
): Promise<unknown> {
    return getClientRuntime().canvas.consumeGenerationTaskNode(task, nodeId, outputIndex, apply, options);
}

export function createCanvasGenerationLiveProjectAdapter(input: CanvasGenerationLiveProjectAdapterInput) {
    return getClientRuntime().canvas.createCanvasGenerationLiveProjectAdapter(input);
}
export function registerCanvasGenerationLiveProject(input: {
    scope: string;
    projectId: string;
    adapter: CanvasGenerationLiveProjectAdapter;
}): () => void {
    return getClientRuntime().canvas.registerCanvasGenerationLiveProject(input);
}
export function applyCanvasGenerationTaskNodeEffect(input: CanvasGenerationTaskNodeEffectInput): Promise<void> {
    return getClientRuntime().canvas.applyCanvasGenerationTaskNodeEffect(input);
}
export function canvasGenerationEffectKey(taskId: string, nodeId: string): string {
    return getClientRuntime().canvas.canvasGenerationEffectKey(taskId, nodeId);
}
export function isCanvasGenerationDurableAckError(error: unknown): boolean {
    return getClientRuntime().canvas.isCanvasGenerationDurableAckError(error);
}
export function createCanvasImageTask(
    config: AiConfig & { seedIndex?: number; seedCount?: number },
    prompt: string,
    references: ReferenceImage[],
    options: Omit<CanvasImageTaskOptions, "runtime">,
): Promise<CanvasImageTask> {
    return getClientRuntime().generation.createCanvasImageTask(config, prompt, references, options);
}
export function pollCanvasImageTaskStatus(taskId: string, signal?: AbortSignal, fallbackGeneration?: AssetGenerationInfo): Promise<CanvasImageTask> {
    return getClientRuntime().generation.pollCanvasImageTaskStatus(taskId, signal, fallbackGeneration);
}
export function batchCanvasImageTaskStatus(
    config: AiConfig,
    ids: string[],
    generation?: AssetGenerationInfo | ((taskId: string) => AssetGenerationInfo | undefined),
): Promise<CanvasImageTask[]> {
    return getClientRuntime().generation.batchCanvasImageTaskStatus(config, ids, generation);
}
