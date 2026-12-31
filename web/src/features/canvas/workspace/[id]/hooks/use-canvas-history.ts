import { useCallback, useEffect, useLayoutEffect } from "react";
import { canvasEditLeases } from "../../../services/canvas-edit-leases";
import { subscribeCanvasDocumentChanges } from "../../../services/canvas-document-commands";
import { collectReferencedDrawingIds, pruneOrphanCanvasDrawings } from "../../../lib/canvas-drawing-storage";
import { collectImageStorageKeys } from "@/shared/media/image-storage";
import type { CanvasEditor } from "../../../editor/canvas-editor";
import type { CanvasPageState } from "./use-canvas-page-state";

import type { EditorHistoryPorts } from "../../../editor/history";

/** 作者租约仅在历史回放命中输入字段时申请；订阅与执行共用当前会话。 */
export function historyPorts(projectId: string, latest: { current: CanvasPageState }): EditorHistoryPorts {
    return {
        activeTasks() {
            const ids = new Set<string>();
            for (const [key, run] of latest.current.nodeTaskRunsRef.current) {
                if (key.includes(":") || !run.id || run.controller.signal.aborted) continue;
                const status = (run.task as { status?: string } | undefined)?.status;
                if (run.submission || status === undefined || ["queued", "running", "loading", "stopping", "pending", "submitted"].includes(status)) ids.add(key);
            }
            return ids;
        },
        input: (id) => canvasEditLeases.input(projectId, id),
        paused: () => latest.current.historyPausedRef.current,
        conflict: (text) => latest.current.message.warning(text),
        changed(snapshot) {
            const current = latest.current;
            current.historyRef.current = snapshot;
            current.setHistoryState({ canUndo: snapshot.past.length > 0, canRedo: snapshot.future.length > 0 });
            const scheduleCleanup = () => {
                if (typeof current.cleanupAssetImages === "function") {
                    current.cleanupAssetImages({
                        extra: {
                            history: current.historyRef.current,
                            tasks: Array.from(current.nodeTaskRunsRef.current.values()),
                            nodes: current.nodesRef.current,
                        },
                    });
                }
                const protectedDrawingIds = collectReferencedDrawingIds([
                    current.nodesRef.current,
                    current.historyRef.current,
                ]);
                void pruneOrphanCanvasDrawings(projectId, protectedDrawingIds);
            };
            // 历史淘汰、清空未来栈、撤销/重做都会改变仍受保护的资源集合；异步复核并回收无引用本地媒体。
            if (current.historyCleanupTimerRef) {
                if (current.historyCleanupTimerRef.current) window.clearTimeout(current.historyCleanupTimerRef.current);
                current.historyCleanupTimerRef.current = window.setTimeout(() => {
                    if (current.historyCleanupTimerRef) current.historyCleanupTimerRef.current = null;
                    scheduleCleanup();
                }, 0);
            } else {
                window.setTimeout(scheduleCleanup, 0);
            }
        },
    };
}

/** 历史是会话消费者：只订阅本项目提交、封口作者输入组并保护撤销栈仍引用的资源。 */
export function useCanvasHistory(page: Pick<CanvasPageState, "historyRef" | "nodeTaskRunsRef" | "cleanupAssetImages" | "nodesRef"> & Partial<Pick<CanvasPageState, "historyCleanupTimerRef">>, editor: CanvasEditor) {
    const { historyRef, nodeTaskRunsRef, cleanupAssetImages, nodesRef, historyCleanupTimerRef } = page;
    useLayoutEffect(() => {
        const unsubscribe = subscribeCanvasDocumentChanges(editor.projectId, editor.history.record);
        const seal = editor.history.sealGroup;
        window.addEventListener("focusout", seal, true);
        window.addEventListener("pointerdown", seal, true);
        return () => {
            unsubscribe();
            window.removeEventListener("focusout", seal, true);
            window.removeEventListener("pointerdown", seal, true);
        };
    }, [editor]);

    const cleanupCanvasFiles = useCallback((extra?: unknown, storageKeys?: ReadonlyMap<string, string>) => {
        cleanupAssetImages({ extra, history: historyRef.current, tasks: Array.from(nodeTaskRunsRef.current.values()) }, storageKeys);
    }, [cleanupAssetImages, historyRef, nodeTaskRunsRef]);

    useEffect(() => () => {
        if (historyCleanupTimerRef?.current) {
            window.clearTimeout(historyCleanupTimerRef.current);
            historyCleanupTimerRef.current = null;
        }
        const storageKeys = new Map<string, string>();
        collectImageStorageKeys([historyRef.current, Array.from(nodeTaskRunsRef.current.values())], new Set(), undefined, storageKeys).forEach((key) => storageKeys.set(key, key));
        const usedKeys = collectImageStorageKeys(nodesRef.current, new Set(), storageKeys);
        if (Array.from(storageKeys.values()).some((key) => !usedKeys.has(key))) cleanupAssetImages({ nodes: nodesRef.current }, storageKeys);
        // 会话卸载时历史栈已释放，仅保留当前节点仍引用的涂鸦文档，安全回收孤儿本地涂鸦。
        void pruneOrphanCanvasDrawings(editor.projectId, collectReferencedDrawingIds(nodesRef.current));
    }, [cleanupAssetImages, editor.projectId, historyCleanupTimerRef, historyRef, nodeTaskRunsRef, nodesRef]);

    const undoCanvas = useCallback(() => editor.tools.run("undo"), [editor]);
    const redoCanvas = useCallback(() => editor.tools.run("redo"), [editor]);
    return { cleanupCanvasFiles, undoCanvas, redoCanvas };
}

export type CanvasHistoryModel = ReturnType<typeof useCanvasHistory>;
