import { useCallback, useEffect, useRef, useSyncExternalStore, type Dispatch, type SetStateAction } from "react";

import { useGenerationRuntime } from "@/shared/hooks/use-generation-runtime";
import type { CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasNodeTaskRun } from "../../canvas-generation-task-types";

/**
 * 全画布共享的唯一 1 秒时钟源：
 * 仅由真正处于 loading/stopping 状态的节点内部 LoadingContent 局部订阅，
 * 避免顶层页面订阅触发整张画布与静止节点每秒重渲染。
 */
const clockListeners = new Set<() => void>();
let sharedClockNow = Date.now();
let sharedClockTimer: number | null = null;

function subscribeSharedCanvasNow(listener: () => void) {
    clockListeners.add(listener);
    if (sharedClockTimer === null && typeof window !== "undefined") {
        sharedClockNow = Date.now();
        sharedClockTimer = window.setInterval(() => {
            sharedClockNow = Date.now();
            clockListeners.forEach((notify) => notify());
        }, 1000);
    }
    return () => {
        clockListeners.delete(listener);
        if (clockListeners.size === 0 && sharedClockTimer !== null) {
            window.clearInterval(sharedClockTimer);
            sharedClockTimer = null;
        }
    };
}

function subscribeNoop() {
    return () => undefined;
}

function getSharedCanvasNowSnapshot() {
    return sharedClockNow;
}

/** 订阅全画布共享的 1 秒时钟；`active=false` 时不产生任何订阅与定时器开销。 */
export function useSharedCanvasNow(active = true): number {
    const idleSnapshotRef = useRef<number>(Date.now());
    const subscribe = active ? subscribeSharedCanvasNow : subscribeNoop;
    const getSnapshot = useCallback(() => (active ? getSharedCanvasNowSnapshot() : idleSnapshotRef.current), [active]);
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}

/**
 * 纯内存瞬态进度存储（按 `${projectId}:${nodeId}` 严格隔离，绝不写入持久化文档/IndexedDB/云端同步）：
 * - 上传百分比与在途生成任务轮询百分比均按单节点局部订阅，1 个节点进度刷新只重渲染该节点自身；
 * - 同步提供项目级上传进度只读快照，供 Outbox 抽屉按需订阅。
 */
const uploadProgressByNodeKey = new Map<string, number>();
const taskProgressByNodeKey = new Map<string, number>();
const uploadProgressListenersByNodeKey = new Map<string, Set<() => void>>();
const taskProgressListenersByNodeKey = new Map<string, Set<() => void>>();
const transientProgressListeners = new Set<() => void>();
const projectUploadSnapshotCache = new Map<string, ReadonlyMap<string, number>>();
const EMPTY_UPLOAD_PROGRESS_MAP: ReadonlyMap<string, number> = new Map();

function transientNodeKey(projectId: string, nodeId: string): string {
    return `${projectId}:${nodeId}`;
}

function normalizeProgressPercent(percent: number | null): number | null {
    if (percent === null || !Number.isFinite(percent)) return null;
    return Math.max(0, Math.min(100, Math.round(percent)));
}

function subscribeKeyedListeners(
    registry: Map<string, Set<() => void>>,
    key: string,
    listener: () => void,
) {
    let listeners = registry.get(key);
    if (!listeners) {
        listeners = new Set();
        registry.set(key, listeners);
    }
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
        if (listeners.size === 0) registry.delete(key);
    };
}

function notifyTransientListeners(
    registry: Map<string, Set<() => void>>,
    key: string,
) {
    registry.get(key)?.forEach((notify) => notify());
    transientProgressListeners.forEach((notify) => notify());
}

/** 写入或清理单节点文件上传瞬态百分比（0–100，传 null 清除）；永不触碰 CanvasProject 持久文档。 */
export function setCanvasNodeUploadProgress(projectId: string, nodeId: string, percent: number | null) {
    if (!projectId || !nodeId) return;
    const key = transientNodeKey(projectId, nodeId);
    const next = normalizeProgressPercent(percent);
    const previous = uploadProgressByNodeKey.get(key);
    if (next === null) {
        if (previous === undefined) return;
        uploadProgressByNodeKey.delete(key);
    } else {
        if (previous === next) return;
        uploadProgressByNodeKey.set(key, next);
    }
    projectUploadSnapshotCache.delete(projectId);
    notifyTransientListeners(uploadProgressListenersByNodeKey, key);
}

/** 按 nodeId 精准订阅文件上传瞬态进度；projectId 或 nodeId 为空时不建立订阅。 */
export function useCanvasNodeUploadProgress(projectId: string, nodeId: string): number | undefined {
    const key = projectId && nodeId ? transientNodeKey(projectId, nodeId) : "";
    const subscribe = useCallback(
        (listener: () => void) => (key ? subscribeKeyedListeners(uploadProgressListenersByNodeKey, key, listener) : subscribeNoop()),
        [key],
    );
    const getSnapshot = useCallback(
        () => (key ? uploadProgressByNodeKey.get(key) : undefined),
        [key],
    );
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}

/** 写入或清理单节点在途生成任务轮询瞬态百分比（0–100，终态传 null 清除）；永不触发持久文档脏写。 */
export function setCanvasNodeTaskProgress(projectId: string, nodeId: string, percent: number | null) {
    if (!projectId || !nodeId) return;
    const key = transientNodeKey(projectId, nodeId);
    const next = normalizeProgressPercent(percent);
    const previous = taskProgressByNodeKey.get(key);
    if (next === null) {
        if (previous === undefined) return;
        taskProgressByNodeKey.delete(key);
    } else {
        if (previous === next) return;
        taskProgressByNodeKey.set(key, next);
    }
    notifyTransientListeners(taskProgressListenersByNodeKey, key);
}

/** 同步写入或清理目标节点及其批量/全景镜像主卡的瞬态生成任务进度，保持主卡与子卡单源一致。 */
export function setCanvasNodeTaskProgressWithMirror(
    projectId: string,
    targetId: string,
    percent: number | null,
    mirrorRootId?: string,
) {
    if (!projectId) return;
    if (targetId) setCanvasNodeTaskProgress(projectId, targetId, percent);
    if (mirrorRootId && mirrorRootId !== targetId) {
        setCanvasNodeTaskProgress(projectId, mirrorRootId, percent);
    }
}

/**
 * 瞬态进度唯一权威自动回收器：
 * 遍历指定画布内存中的任务与上传进度键，若对应节点已被删除，或节点已离开活跃态
 * （任务进度仅允许 status 为 loading/stopping；上传进度仅允许 fileUpload === "uploading"），
 * 立即自动删除该瞬态键并通知局部订阅者，彻底消除停止/重试/删除节点残留旧进度。
 */
export function reconcileCanvasTransientProgress(projectId: string, nodes: readonly CanvasNodeData[]) {
    if (!projectId) return;
    const prefix = `${projectId}:`;
    const projectUploadKeys: string[] = [];
    const projectTaskKeys: string[] = [];

    for (const key of uploadProgressByNodeKey.keys()) {
        if (key.startsWith(prefix)) projectUploadKeys.push(key);
    }
    for (const key of taskProgressByNodeKey.keys()) {
        if (key.startsWith(prefix)) projectTaskKeys.push(key);
    }
    if (projectUploadKeys.length === 0 && projectTaskKeys.length === 0) return;

    const nodeById = new Map<string, CanvasNodeData>();
    for (const node of nodes) nodeById.set(node.id, node);

    const removedUploadKeys: string[] = [];
    const removedTaskKeys: string[] = [];

    for (const key of projectUploadKeys) {
        const nodeId = key.slice(prefix.length);
        const node = nodeById.get(nodeId);
        if (!node || node.metadata?.fileUpload !== "uploading") {
            uploadProgressByNodeKey.delete(key);
            removedUploadKeys.push(key);
        }
    }

    for (const key of projectTaskKeys) {
        const nodeId = key.slice(prefix.length);
        const node = nodeById.get(nodeId);
        const status = node?.metadata?.status;
        if (!node || (status !== "loading" && status !== "stopping")) {
            taskProgressByNodeKey.delete(key);
            removedTaskKeys.push(key);
        }
    }

    if (removedUploadKeys.length > 0) {
        projectUploadSnapshotCache.delete(projectId);
        for (const key of removedUploadKeys) uploadProgressListenersByNodeKey.get(key)?.forEach((notify) => notify());
    }
    for (const key of removedTaskKeys) taskProgressListenersByNodeKey.get(key)?.forEach((notify) => notify());
    if (removedUploadKeys.length > 0 || removedTaskKeys.length > 0) {
        transientProgressListeners.forEach((notify) => notify());
    }
}

/** 同步读取单节点在途生成任务瞬态百分比（供纯逻辑/单测直接核验）。 */
export function getCanvasNodeTaskProgress(projectId: string, nodeId: string): number | undefined {
    if (!projectId || !nodeId) return undefined;
    return taskProgressByNodeKey.get(transientNodeKey(projectId, nodeId));
}

/** 按 nodeId 精准订阅在途生成任务瞬态进度；projectId 或 nodeId 为空时不建立订阅。 */
export function useCanvasNodeTaskProgress(projectId: string, nodeId: string): number | undefined {
    const key = projectId && nodeId ? transientNodeKey(projectId, nodeId) : "";
    const subscribe = useCallback(
        (listener: () => void) => (key ? subscribeKeyedListeners(taskProgressListenersByNodeKey, key, listener) : subscribeNoop()),
        [key],
    );
    const getSnapshot = useCallback(
        () => (key ? taskProgressByNodeKey.get(key) : undefined),
        [key],
    );
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}

/** 获取指定画布当前正在上传的 nodeId -> percent 只读快照（结果按 projectId 缓存引用，适配 useSyncExternalStore）。 */
export function getProjectUploadingProgressSnapshot(projectId: string): ReadonlyMap<string, number> {
    if (!projectId) return EMPTY_UPLOAD_PROGRESS_MAP;
    const cached = projectUploadSnapshotCache.get(projectId);
    if (cached) return cached;
    const prefix = `${projectId}:`;
    const next = new Map<string, number>();
    for (const [key, value] of uploadProgressByNodeKey.entries()) {
        if (key.startsWith(prefix)) {
            next.set(key.slice(prefix.length), value);
        }
    }
    const snapshot: ReadonlyMap<string, number> = next.size > 0 ? next : EMPTY_UPLOAD_PROGRESS_MAP;
    projectUploadSnapshotCache.set(projectId, snapshot);
    return snapshot;
}

/** 订阅任意画布瞬态进度变化（供 Outbox 抽屉在展开时按需订阅）。 */
export function subscribeCanvasTransientProgress(listener: () => void): () => void {
    transientProgressListeners.add(listener);
    return () => {
        transientProgressListeners.delete(listener);
    };
}

function clearCanvasProjectTransientProgress(projectId: string) {
    if (!projectId) return;
    const prefix = `${projectId}:`;
    const changedUploadKeys: string[] = [];
    const changedTaskKeys: string[] = [];
    for (const key of [...uploadProgressByNodeKey.keys()]) {
        if (key.startsWith(prefix)) {
            uploadProgressByNodeKey.delete(key);
            changedUploadKeys.push(key);
        }
    }
    for (const key of [...taskProgressByNodeKey.keys()]) {
        if (key.startsWith(prefix)) {
            taskProgressByNodeKey.delete(key);
            changedTaskKeys.push(key);
        }
    }
    if (changedUploadKeys.length > 0) {
        projectUploadSnapshotCache.delete(projectId);
        for (const key of changedUploadKeys) uploadProgressListenersByNodeKey.get(key)?.forEach((notify) => notify());
    }
    for (const key of changedTaskKeys) taskProgressListenersByNodeKey.get(key)?.forEach((notify) => notify());
    if (changedUploadKeys.length > 0 || changedTaskKeys.length > 0) {
        transientProgressListeners.forEach((notify) => notify());
    }
}

/** 清空全部画布的内存瞬态上传/生成进度与运行节点标识（供账号登出/切号统一收口调用，杜绝跨账号残留）。 */
export function clearAllCanvasTransientState() {
    const hadUpload = uploadProgressByNodeKey.size > 0;
    const hadTask = taskProgressByNodeKey.size > 0;
    const uploadKeys = [...uploadProgressByNodeKey.keys()];
    const taskKeys = [...taskProgressByNodeKey.keys()];
    const runningProjects = [...runningNodeByProject.keys()];

    uploadProgressByNodeKey.clear();
    taskProgressByNodeKey.clear();
    projectUploadSnapshotCache.clear();
    runningNodeByProject.clear();

    for (const key of uploadKeys) uploadProgressListenersByNodeKey.get(key)?.forEach((notify) => notify());
    for (const key of taskKeys) taskProgressListenersByNodeKey.get(key)?.forEach((notify) => notify());
    for (const projectId of runningProjects) runningNodeListenersByProject.get(projectId)?.forEach((notify) => notify());
    if (hadUpload || hadTask) {
        transientProgressListeners.forEach((notify) => notify());
    }
}

/**
 * 按 projectId 隔离的运行中节点外部存储：
 * 由目标节点面板按 nodeId 局部订阅布尔值，避免 1 个节点运行触发全画布重渲染。
 */
const runningNodeByProject = new Map<string, string | null>();
const runningNodeListenersByProject = new Map<string, Set<() => void>>();

function subscribeProjectRunningNode(projectId: string, listener: () => void) {
    let listeners = runningNodeListenersByProject.get(projectId);
    if (!listeners) {
        listeners = new Set();
        runningNodeListenersByProject.set(projectId, listeners);
    }
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
        if (listeners.size === 0) {
            runningNodeListenersByProject.delete(projectId);
        }
    };
}

function setProjectRunningNodeId(projectId: string, update: SetStateAction<string | null>) {
    if (!projectId) return;
    const previous = runningNodeByProject.get(projectId) ?? null;
    const next = typeof update === "function" ? update(previous) : update;
    if (previous === next) return;
    if (next === null) runningNodeByProject.delete(projectId);
    else runningNodeByProject.set(projectId, next);
    runningNodeListenersByProject.get(projectId)?.forEach((notify) => notify());
}

/** 按 nodeId 局部订阅该节点是否处于提交运行态：仅状态翻转的对应节点面板重渲染。 */
export function useIsCanvasNodeRunning(projectId: string, nodeId: string): boolean {
    const subscribe = useCallback(
        (listener: () => void) => (projectId ? subscribeProjectRunningNode(projectId, listener) : subscribeNoop()),
        [projectId],
    );
    const getSnapshot = useCallback(
        () => (projectId ? (runningNodeByProject.get(projectId) ?? null) === nodeId : false),
        [nodeId, projectId],
    );
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}

/** 画布生成队列域：唯一 generation runtime、任务运行表与按 nodeId 局部通知的运行态控制器。 */
export function useCanvasGenerationStore(projectId: string) {
    // 生成任务状态机/版本/取消的唯一实例：本页面所有执行器与轮询共享。
    const generationRuntime = useGenerationRuntime();
    const runningRequestRef = useRef<number | null>(null);
    const nodeTaskRunsRef = useRef(new Map<string, CanvasNodeTaskRun>());
    const setRunningNodeId: Dispatch<SetStateAction<string | null>> = useCallback(
        (update) => {
            setProjectRunningNodeId(projectId, update);
        },
        [projectId],
    );

    useEffect(() => {
        return () => {
            setProjectRunningNodeId(projectId, null);
            clearCanvasProjectTransientProgress(projectId);
        };
    }, [projectId]);

    return {
        generationRuntime,
        runningRequestRef,
        nodeTaskRunsRef,
        setRunningNodeId,
    } as const;
}

export type CanvasGenerationStore = ReturnType<typeof useCanvasGenerationStore>;
