"use client";

import { useEffect, useRef, useState } from "react";

import { useGenerationRuntime } from "@/shared/hooks/use-generation-runtime";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasNodeTaskRun } from "../../canvas-generation-task-types";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import { NODE_STATUS_LOADING } from "../canvas-page-shared";

/** 画布生成队列域：唯一 generation runtime、任务运行表与运行态时钟。 */
export function useCanvasGenerationStore(nodes: CanvasNodeData[]) {
    // 生成任务状态机/版本/取消的唯一实例：本页面所有执行器与轮询共享。
    const generationRuntime = useGenerationRuntime();
    const runningRequestRef = useRef<number | null>(null);
    const nodeTaskRunsRef = useRef(new Map<string, CanvasNodeTaskRun>());
    const [runningNodeId, setRunningNodeId] = useState<string | null>(null);
    const [canvasNow, setCanvasNow] = useState(Date.now());
    const hasLoadingTimedNodes = nodes.some((node) => node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content && (node.type === CanvasNodeType.Video || isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Audio));

    // 仅当存在进行中的视频/图片/音频节点时启用计时器，避免画布空闲时每秒重渲染。
    useEffect(() => {
        if (!hasLoadingTimedNodes) return;
        setCanvasNow(Date.now());
        const timer = window.setInterval(() => setCanvasNow(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [hasLoadingTimedNodes]);

    return {
        generationRuntime,
        runningRequestRef,
        nodeTaskRunsRef,
        runningNodeId,
        setRunningNodeId,
        canvasNow,
        setCanvasNow,
        hasLoadingTimedNodes,
    } as const;
}

export type CanvasGenerationStore = ReturnType<typeof useCanvasGenerationStore>;
