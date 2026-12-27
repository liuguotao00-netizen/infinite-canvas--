import { useCallback, useEffect, useRef, useSyncExternalStore, type Dispatch, type SetStateAction } from "react";

import { useGenerationRuntime } from "@/shared/hooks/use-generation-runtime";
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
