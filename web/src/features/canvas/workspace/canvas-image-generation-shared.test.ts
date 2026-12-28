// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { createGenerationRuntime } from "@/shared/generation-runtime";
import { getClientRuntime, installClientRuntime } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { clearAllCanvasTransientState, getCanvasNodeTaskProgress, setCanvasNodeTaskProgress } from "./[id]/hooks/use-canvas-generation-store";
import type { CanvasGenerationHost } from "./canvas-generation-executor-types";
import { commitImageResult } from "./canvas-image-generation-shared";

function ensureRuntime() {
    try {
        getClientRuntime();
    } catch {
        installClientRuntime({
            session: {} as never,
            assets: {} as never,
            generation: {} as never,
            canvas: {
                canvasGenerationEffectKey: (taskId: string, nodeId: string) => `${taskId}:${nodeId}`,
                consumeGenerationTaskNode: vi.fn(),
                applyCanvasGenerationTaskNodeEffect: vi.fn(),
            } as never,
        });
    }
}

describe("commitImageResult 透传 host.projectId 同步主节点与镜像节点瞬态进度", () => {
    beforeEach(() => {
        ensureRuntime();
        clearAllCanvasTransientState();
    });

    afterEach(() => {
        clearAllCanvasTransientState();
    });

    test("运行态与失败无媒体终态将 projectId 完整透传至主节点和 mirrorId 镜像节点", async () => {
        const projectId = "proj-commit-img";
        const rootNode: CanvasNodeData = {
            id: "root-1",
            type: CanvasNodeType.Image,
            title: "批次主卡",
            position: { x: 0, y: 0 },
            width: 320,
            height: 320,
            metadata: {
                isBatchRoot: true,
                primaryImageId: "child-1",
                status: "loading",
                taskId: "task-1",
            },
        };
        const childNode: CanvasNodeData = {
            id: "child-1",
            type: CanvasNodeType.Image,
            title: "子图",
            position: { x: 360, y: 0 },
            width: 320,
            height: 320,
            metadata: {
                batchRootId: "root-1",
                status: "loading",
                clientTaskId: "client-1",
                taskId: "task-1",
            },
        };
        const nodesRef: { current: CanvasNodeData[] } = { current: [rootNode, childNode] };
        const connectionsRef = { current: [] };
        const setNodes = vi.fn((update: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
            nodesRef.current = typeof update === "function" ? update(nodesRef.current) : update;
        });

        const host = {
            projectId,
            generationRuntime: createGenerationRuntime(),
            nodesRef,
            setNodes,
            connectionsRef,
            setConnections: vi.fn(),
            nodeTaskRunsRef: { current: new Map() },
        } as unknown as CanvasGenerationHost;

        // 1. 在途运行态任务应写入主节点与 mirrorId 镜像主卡的瞬态进度
        await commitImageResult(host, {
            nodeId: "child-1",
            task: { id: "task-1", status: "processing", progress: 64 },
            startedAt: Date.now(),
            fallbackSize: { width: 320, height: 320 },
            clientTaskId: "client-1",
            active: () => true,
            mirrorId: () => "root-1",
            connect: false,
        });
        expect(getCanvasNodeTaskProgress(projectId, "child-1")).toBe(64);
        expect(getCanvasNodeTaskProgress(projectId, "root-1")).toBe(64);

        // 2. 失败无媒体终态应清理主节点与 mirrorId 镜像主卡的瞬态进度
        setCanvasNodeTaskProgress(projectId, "root-1", 64);
        await commitImageResult(host, {
            nodeId: "child-1",
            task: { id: "task-1", status: "failed", error: { message: "上游失败" } },
            startedAt: Date.now(),
            fallbackSize: { width: 320, height: 320 },
            clientTaskId: "client-1",
            active: () => true,
            mirrorId: () => "root-1",
            connect: false,
        });
        expect(getCanvasNodeTaskProgress(projectId, "child-1")).toBeUndefined();
        expect(getCanvasNodeTaskProgress(projectId, "root-1")).toBeUndefined();
    });
});
