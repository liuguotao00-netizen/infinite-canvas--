import assert from "node:assert/strict";
import { afterEach, test } from "vitest";

import { commitRunningTaskProgress, commitTerminalTaskWithoutMedia } from "./canvas-generation-terminal";
import {
    getCanvasNodeTaskProgress,
    getProjectUploadingProgressSnapshot,
    reconcileCanvasTransientProgress,
    setCanvasNodeTaskProgress,
    setCanvasNodeTaskProgressWithMirror,
    setCanvasNodeUploadProgress,
} from "./[id]/hooks/use-canvas-generation-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

function loadingNode(): CanvasNodeData {
    return {
        id: "node-1",
        type: CanvasNodeType.Image,
        title: "图片节点",
        position: { x: 0, y: 0 },
        width: 320,
        height: 320,
        metadata: { status: "loading", clientTaskId: "client-1" },
    };
}

function commitFailed(nodes: CanvasNodeData[], task: { id: string; status?: string }): CanvasNodeData[] {
    return nodes.map((node): CanvasNodeData =>
        node.id === "node-1"
            ? { ...node, metadata: { ...node.metadata, status: "error", errorDetails: task.status === "failed" ? "上游失败" : undefined } }
            : node,
    );
}

afterEach(() => {
    setCanvasNodeTaskProgress("canvas-1", "node-1", null);
    setCanvasNodeTaskProgress("canvas-1", "batch-root", null);
    setCanvasNodeTaskProgress("canvas-1", "batch-child", null);
    setCanvasNodeUploadProgress("canvas-1", "upload-done", null);
    setCanvasNodeUploadProgress("canvas-1", "upload-active", null);
});

test("无媒体的失败终态任务提交节点状态并清理纯内存进度，避免节点永久停留在 loading", () => {
    setCanvasNodeTaskProgress("canvas-1", "node-1", 65);
    const nodesRef = { current: [loadingNode()] };
    let published: CanvasNodeData[] = [];
    const result = commitTerminalTaskWithoutMedia({
        canvasId: "canvas-1",
        nodeId: "node-1",
        task: { id: "task-1", status: "failed" },
        nodesRef,
        setNodes: (updater: CanvasNodeData[] | ((current: CanvasNodeData[]) => CanvasNodeData[])) => {
            published = typeof updater === "function" ? updater(nodesRef.current) : updater;
        },
        commitNodes: commitFailed,
    });

    assert.equal(result, "applied");
    assert.equal(getCanvasNodeTaskProgress("canvas-1", "node-1"), undefined);
    assert.equal(nodesRef.current[0]?.metadata?.status, "error");
    assert.equal(nodesRef.current[0]?.metadata?.errorDetails, "上游失败");
    assert.equal(published[0]?.metadata?.status, "error");
});

test("进行中的无媒体任务仅写入纯内存瞬态进度，绝不触碰持久文档 setNodes", () => {
    const nodesRef = { current: [loadingNode()] };
    let called = false;
    const commitRunning = (nodes: CanvasNodeData[]): CanvasNodeData[] =>
        nodes.map((node) => (node.id === "node-1" ? { ...node, metadata: { ...node.metadata, status: "loading", durationMs: 1200 } } : node));
    const result = commitRunningTaskProgress({
        canvasId: "canvas-1",
        nodeId: "node-1",
        task: { id: "task-1", status: "running", progress: 72 },
        nodesRef,
        setNodes: () => {
            called = true;
        },
        commitNodes: commitRunning,
    });

    assert.equal(result, "applied");
    assert.equal(getCanvasNodeTaskProgress("canvas-1", "node-1"), 72);
    assert.equal(called, false);
    assert.equal(nodesRef.current[0]?.metadata?.durationMs, undefined);
});

test("进行中任务若首次绑定持久字段（如 taskId）仍提交文档，同时刷新纯内存进度", () => {
    const nodesRef = { current: [loadingNode()] };
    let published: CanvasNodeData[] = [];
    const commitBindTask = (nodes: CanvasNodeData[], task: { id: string }): CanvasNodeData[] =>
        nodes.map((node) => (node.id === "node-1" ? { ...node, metadata: { ...node.metadata, taskId: task.id } } : node));
    const result = commitRunningTaskProgress({
        canvasId: "canvas-1",
        nodeId: "node-1",
        task: { id: "task-1", status: "running", progress: 45 },
        nodesRef,
        setNodes: (updater: CanvasNodeData[] | ((current: CanvasNodeData[]) => CanvasNodeData[])) => {
            published = typeof updater === "function" ? updater(nodesRef.current) : updater;
        },
        commitNodes: commitBindTask,
    });

    assert.equal(result, "applied");
    assert.equal(getCanvasNodeTaskProgress("canvas-1", "node-1"), 45);
    assert.equal(published[0]?.metadata?.taskId, "task-1");
});

test("已取消的终态提交不会写回节点也不会误清进度", () => {
    setCanvasNodeTaskProgress("canvas-1", "node-1", 50);
    const nodesRef = { current: [loadingNode()] };
    const controller = new AbortController();
    controller.abort();
    let called = false;
    const result = commitTerminalTaskWithoutMedia({
        canvasId: "canvas-1",
        nodeId: "node-1",
        task: { id: "task-1", status: "failed" },
        signal: controller.signal,
        nodesRef,
        setNodes: () => {
            called = true;
        },
        commitNodes: commitFailed,
    });

    assert.equal(result, "aborted");
    assert.equal(called, false);
    assert.equal(getCanvasNodeTaskProgress("canvas-1", "node-1"), 50);
    assert.equal(nodesRef.current[0]?.metadata?.status, "loading");
});

test("setCanvasNodeTaskProgressWithMirror 同步写入/清理子卡与镜像主卡，且 reconcileCanvasTransientProgress 自动回收残留进度", () => {
    setCanvasNodeTaskProgressWithMirror("canvas-1", "batch-child", 68, "batch-root");
    assert.equal(getCanvasNodeTaskProgress("canvas-1", "batch-child"), 68);
    assert.equal(getCanvasNodeTaskProgress("canvas-1", "batch-root"), 68);

    setCanvasNodeUploadProgress("canvas-1", "upload-active", 42);
    setCanvasNodeUploadProgress("canvas-1", "upload-done", 90);
    setCanvasNodeTaskProgress("canvas-1", "node-1", 55);

    const nodes: CanvasNodeData[] = [
        // batch-root 仍在 loading，保留进度；batch-child 变为 stopped，必须回收！
        { id: "batch-root", type: CanvasNodeType.Image, title: "root", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { status: "loading", isBatchRoot: true } },
        { id: "batch-child", type: CanvasNodeType.Image, title: "child", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { status: "stopped", batchRootId: "batch-root" } },
        // node-1 已从 nodes 删除，必须回收！
        // upload-active 仍在 uploading，保留进度；upload-done 已非 uploading，必须回收！
        { id: "upload-active", type: CanvasNodeType.Image, title: "up1", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { fileUpload: "uploading" } },
        { id: "upload-done", type: CanvasNodeType.Image, title: "up2", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { status: "success" } },
    ];

    reconcileCanvasTransientProgress("canvas-1", nodes);

    assert.equal(getCanvasNodeTaskProgress("canvas-1", "batch-root"), 68);
    assert.equal(getCanvasNodeTaskProgress("canvas-1", "batch-child"), undefined);
    assert.equal(getCanvasNodeTaskProgress("canvas-1", "node-1"), undefined);
    const uploads = getProjectUploadingProgressSnapshot("canvas-1");
    assert.equal(uploads.get("upload-active"), 42);
    assert.equal(uploads.get("upload-done"), undefined);

    setCanvasNodeTaskProgressWithMirror("canvas-1", "batch-child", null, "batch-root");
    assert.equal(getCanvasNodeTaskProgress("canvas-1", "batch-root"), undefined);
});
