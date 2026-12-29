import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { downloadRemoteMedia, resolveMediaUrl } from "@/shared/media/file-storage";
import type { Position } from "@/shared/types/canvas";
import { getCanvasNodesBounds } from "../../../viewport/geometry";
import { createVideoMergeUseCase, type VideoMergeProgress } from "../../../media/application/video-merge";
import { sortVideoNodesForMerge, type CanvasVideoMergeItem } from "../../../media/domain/video-merge";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { CanvasViewportModel } from "./use-canvas-viewport";
import type { CanvasImportsModel } from "./use-canvas-imports";
import type { CanvasSession } from "./use-canvas-editor";

type CanvasVideoMergeDeps = Pick<CanvasPageState, "message" | "nodes" | "nodesRef" | "selectedNodeIds" | "selectedNodeIdsRef">;

type CanvasVideoMergeExtras = {
    getCanvasCenter: CanvasViewportModel["getCanvasCenter"];
    createVideoFileNode: CanvasImportsModel["createVideoFileNode"];
    mergeVideosToMp4: CanvasSession["mergeVideosToMp4"];
};

/**
 * 独立多视频拼接视图编排 Hook（与 use-canvas-extra-tools 彻底解耦）：
 * 仅管理多视频排序弹窗状态、AbortController 取消与合并后视频节点创建。
 */
export function useCanvasVideoMerge(page: CanvasVideoMergeDeps, extras: CanvasVideoMergeExtras) {
    const { message, nodes, nodesRef, selectedNodeIds, selectedNodeIdsRef } = page;
    const { getCanvasCenter, createVideoFileNode, mergeVideosToMp4 } = extras;
    const [open, setOpen] = useState(false);
    const [merging, setMerging] = useState(false);
    const [progress, setProgress] = useState<VideoMergeProgress | null>(null);
    const [error, setError] = useState<string | null>(null);
    const abortRef = useRef<AbortController | null>(null);

    const mergeVideoItems = useMemo<CanvasVideoMergeItem[]>(() => {
        const selected = nodes.filter((node) => selectedNodeIds.has(node.id));
        return sortVideoNodesForMerge(selected);
    }, [nodes, selectedNodeIds]);

    useEffect(() => {
        if (open && !merging && mergeVideoItems.length < 2) {
            setOpen(false);
        }
    }, [mergeVideoItems.length, merging, open]);

    useEffect(
        () => () => {
            abortRef.current?.abort();
        },
        [],
    );

    const cancelMerge = useCallback(() => {
        abortRef.current?.abort();
        abortRef.current = null;
        setMerging(false);
        setProgress(null);
    }, []);

    const close = useCallback(() => {
        if (merging) {
            cancelMerge();
        }
        setError(null);
        setOpen(false);
    }, [cancelMerge, merging]);

    const startMerge = useCallback(
        async (orderedItems: readonly CanvasVideoMergeItem[]) => {
            if (merging) return;
            const controller = new AbortController();
            abortRef.current = controller;
            setMerging(true);
            setError(null);
            setProgress({ stage: "downloading", percent: 5, label: "准备拼接视频…" });

            const useCase = createVideoMergeUseCase({
                async resolveVideoUrl(item) {
                    return resolveMediaUrl(item.storageKey, item.content || "");
                },
                downloadVideoBlob: downloadRemoteMedia,
                mergeBlobs: mergeVideosToMp4,
            });

            try {
                const { file } = await useCase.merge(orderedItems, controller.signal, setProgress);
                const selectedNodes = nodesRef.current.filter((node) => selectedNodeIdsRef.current.has(node.id));
                const bounds = selectedNodes.length ? getCanvasNodesBounds(selectedNodes) : null;
                const targetPosition: Position = bounds
                    ? { x: Math.round(bounds.right + 96), y: Math.round(bounds.top) }
                    : getCanvasCenter();
                await createVideoFileNode(file, targetPosition);
                message.success(`已拼接 ${orderedItems.length} 段视频并创建新视频节点`);
                setOpen(false);
            } catch (cause) {
                if (controller.signal.aborted) {
                    message.info("已取消视频拼接");
                } else {
                    const errText = cause instanceof Error ? cause.message : "视频拼接失败";
                    setError(errText);
                    message.error(errText);
                }
            } finally {
                if (abortRef.current === controller) abortRef.current = null;
                setMerging(false);
                setProgress(null);
            }
        },
        [createVideoFileNode, getCanvasCenter, mergeVideosToMp4, merging, message, nodesRef, selectedNodeIdsRef],
    );

    return {
        open,
        setOpen,
        mergeVideoItems,
        merging,
        progress,
        error,
        startMerge,
        cancelMerge,
        close,
    };
}

export type CanvasVideoMergeModel = ReturnType<typeof useCanvasVideoMerge>;
