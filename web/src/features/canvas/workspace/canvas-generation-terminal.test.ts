import assert from "node:assert/strict";
import { test } from "vitest";

import { commitRunningTaskProgress, commitTerminalTaskWithoutMedia } from "./canvas-generation-terminal";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

function loadingNode(): CanvasNodeData {
    return {
        id: "node-1",
        type: CanvasNodeType.Image,
        title: "图片节点",
        position: { x: 0, y: 0 },
        width: 320,
        height: 320,
        metadata: { status: "loading", progress: 30, clientTaskId: "client-1" },
    };
}

function commitFailed(nodes: CanvasNodeData[], task: { id: string; status?: string }): CanvasNodeData[] {
    return nodes.map((node): CanvasNodeData =>
        node.id === "node-1"
            ? { ...node, metadata: { ...node.metadata, status: "error", errorDetails: task.status === "failed" ? "上游失败" : undefined } }
            : node,
    );
}

test("无媒体的失败终态任务仍提交节点状态，避免节点永久停留在 loading", () => {
    const nodesRef = { current: [loadingNode()] };
    let published: CanvasNodeData[] = [];
    const result = commitTerminalTaskWithoutMedia({
        task: { id: "task-1", status: "failed" },
        nodesRef,
        setNodes: (updater: CanvasNodeData[] | ((current: CanvasNodeData[]) => CanvasNodeData[])) => {
            published = typeof updater === "function" ? updater(nodesRef.current) : updater;
        },
        commitNodes: commitFailed,
    });

    assert.equal(result, "applied");
    assert.equal(nodesRef.current[0]?.metadata?.status, "error");
    assert.equal(nodesRef.current[0]?.metadata?.errorDetails, "上游失败");
    assert.equal(published[0]?.metadata?.status, "error");
});

test("进行中的无媒体任务按最新进度更新节点", () => {
    const nodesRef = { current: [loadingNode()] };
    let published: CanvasNodeData[] = [];
    const commitRunning = (nodes: CanvasNodeData[], task: { progress?: number }): CanvasNodeData[] =>
        nodes.map((node) => (node.id === "node-1" ? { ...node, metadata: { ...node.metadata, status: "loading", progress: task.progress ?? node.metadata?.progress } } : node));
    const result = commitRunningTaskProgress({
        nodeId: "node-1",
        task: { id: "task-1", status: "running", progress: 72 },
        nodesRef,
        setNodes: (updater: CanvasNodeData[] | ((current: CanvasNodeData[]) => CanvasNodeData[])) => {
            published = typeof updater === "function" ? updater(nodesRef.current) : updater;
        },
        commitNodes: commitRunning,
    });

    assert.equal(result, "applied");
    assert.equal(nodesRef.current[0]?.metadata?.progress, 72);
    assert.equal(published[0]?.metadata?.progress, 72);
});

test("进行中任务进度未变化时不重复刷新节点", () => {
    const unchanged = loadingNode();
    unchanged.metadata = { ...unchanged.metadata, progress: 72 };
    const nodesRef = { current: [unchanged] };
    let called = false;
    const result = commitRunningTaskProgress({
        nodeId: "node-1",
        task: { id: "task-1", status: "running", progress: 72 },
        nodesRef,
        setNodes: () => {
            called = true;
        },
        commitNodes: (nodes) => nodes,
    });

    assert.equal(result, "applied");
    assert.equal(called, false);
    assert.equal(nodesRef.current[0]?.metadata?.progress, 72);
});

test("已取消的终态提交不会写回节点", () => {
    const nodesRef = { current: [loadingNode()] };
    const controller = new AbortController();
    controller.abort();
    let called = false;
    const result = commitTerminalTaskWithoutMedia({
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
    assert.equal(nodesRef.current[0]?.metadata?.status, "loading");
});
