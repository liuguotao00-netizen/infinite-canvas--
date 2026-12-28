import { afterEach, expect, test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { applyCanvasImageTaskUpdate } from "./canvas-generation-task-image";
import type { CanvasImageApplyTask } from "./canvas-generation-task-types";
import { applyBatchPrimary } from "./utils/canvas-node-helpers";
import { getCanvasNodeTaskProgress, setCanvasNodeTaskProgressWithMirror } from "./[id]/hooks/use-canvas-generation-store";

afterEach(() => {
    setCanvasNodeTaskProgressWithMirror("proj-mirror", "child-1", null, "batch-root");
});

function imageNode(id: string, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 320, height: 320,
        metadata: { status: "success", ...metadata },
    };
}

function imageTask(urls: string[], assetIds: string[]): CanvasImageApplyTask {
    return {
        id: "task-1",
        status: "succeeded",
        resultJson: JSON.stringify({ media: urls.map((url, index) => ({ mediaType: "image", url, storageKey: `resource:${assetIds[index]}`, width: 320, height: 320 })) }),
        outputs: urls.map((url, index) => ({ outputIndex: index, mediaType: "image", providerArtifactRef: `resource:${assetIds[index]}`, materializedAssetId: assetIds[index] })),
    } as CanvasImageApplyTask;
}

test("图片任务完成时从物化输出写入新 assetId，不保留旧资源绑定", () => {
    const node = imageNode("image-1", { content: "/api/resources/old/file", storageKey: "resource:old", assetId: "old-asset" });
    const next = applyCanvasImageTaskUpdate([node], "image-1", imageTask(["/api/resources/new/file"], ["new-asset"]), Date.now(), { width: 320, height: 320 });
    expect(next[0].metadata?.assetId).toBe("new-asset");
    expect(next[0].metadata?.storageKey).toBe("resource:new-asset");
});

test("批量生图子节点完成时同步主图 assetId 到批量根节点", () => {
    const root = imageNode("batch-root", { isBatchRoot: true, primaryImageId: "child-1", taskId: "task-1", content: "", storageKey: "" });
    const child = imageNode("child-1", { batchRootId: "batch-root", clientTaskId: "client-1", content: "", storageKey: "" });
    const task = { ...imageTask(["/api/resources/new/file"], ["new-asset"]), source: "workflow" } as CanvasImageApplyTask;
    const next = applyCanvasImageTaskUpdate([root, child], "child-1", task, Date.now(), { width: 320, height: 320 }, "client-1");
    expect(next.find((node) => node.id === "child-1")?.metadata?.assetId).toBe("new-asset");
    expect(next.find((node) => node.id === "batch-root")?.metadata?.assetId).toBe("new-asset");
});

test("切换批量主图时复制子图 assetId", () => {
    const root = imageNode("batch-root", { isBatchRoot: true, assetId: "old-asset", content: "/api/resources/old/file", storageKey: "resource:old" });
    const child = imageNode("child-2", { assetId: "child-asset", content: "/api/resources/child/file", storageKey: "resource:child" });
    const next = applyBatchPrimary(root, child);
    expect(next.metadata?.assetId).toBe("child-asset");
    expect(next.metadata?.storageKey).toBe("resource:child");
});

test("生成结果写入显式 outputIndex，不依赖节点 ID 后缀", () => {
    const single = imageNode("single-node");
    const nextSingle = applyCanvasImageTaskUpdate([single], "single-node", imageTask(["/api/resources/a/file"], ["asset-a"]), Date.now(), { width: 320, height: 320 });
    expect(nextSingle[0]?.metadata?.outputIndex).toBe(0);
    expect(nextSingle[0]?.metadata?.taskId).toBe("task-1");

    const multi = imageNode("multi-root");
    const nextMulti = applyCanvasImageTaskUpdate(
        [multi],
        "multi-root",
        imageTask(["/api/resources/a/file", "/api/resources/b/file"], ["asset-a", "asset-b"]),
        Date.now(),
        { width: 320, height: 320 },
    );
    const rootNode = nextMulti.find((node) => node.id === "multi-root");
    const childNode = nextMulti.find((node) => node.id === "multi-root-result-1");
    expect(rootNode?.metadata?.outputIndex).toBe(0);
    expect(childNode?.metadata?.outputIndex).toBe(1);
    expect(childNode?.metadata?.taskId).toBe("task-1");
});

test("批量生成子节点写入对应 outputIndex", () => {
    const root = imageNode("batch-root", { isBatchRoot: true, primaryImageId: "batch-child", taskId: "task-old", content: "", storageKey: "" });
    const child = imageNode("batch-child", { batchRootId: "batch-root", clientTaskId: "client-1", content: "", storageKey: "" });
    const task = imageTask(["/api/resources/a/file", "/api/resources/b/file"], ["asset-a", "asset-b"]);
    task.source = "workflow";
    const next = applyCanvasImageTaskUpdate([root, child], "batch-child", task, Date.now(), { width: 320, height: 320 }, "client-1");
    expect(next.find((node) => node.id === "batch-child")?.metadata?.outputIndex).toBe(0);
    expect(next.find((node) => node.id === "batch-child-result-1")?.metadata?.outputIndex).toBe(1);
    expect(next.find((node) => node.id === "batch-root")?.metadata?.outputIndex).toBe(0);
});

test("批量生图子节点轮询在途进度时同步镜像写入批量根节点，终态时同步清理双方瞬态进度", () => {
    const root = imageNode("batch-root", {
        isBatchRoot: true,
        primaryImageId: "child-1",
        status: "loading",
        taskId: "task-running",
        content: "",
        storageKey: "",
    });
    const child = imageNode("child-1", {
        batchRootId: "batch-root",
        status: "loading",
        clientTaskId: "client-1",
        taskId: "task-running",
        content: "",
        storageKey: "",
    });
    const runningTask = { id: "task-running", status: "running", progress: 47 } as CanvasImageApplyTask;
    applyCanvasImageTaskUpdate([root, child], "child-1", runningTask, Date.now(), { width: 320, height: 320 }, "client-1", undefined, "proj-mirror");

    expect(getCanvasNodeTaskProgress("proj-mirror", "child-1")).toBe(47);
    expect(getCanvasNodeTaskProgress("proj-mirror", "batch-root")).toBe(47);

    const doneTask = { ...imageTask(["/api/resources/final/file"], ["final-asset"]), id: "task-running" } as CanvasImageApplyTask;
    applyCanvasImageTaskUpdate([root, child], "child-1", doneTask, Date.now(), { width: 320, height: 320 }, "client-1", undefined, "proj-mirror");

    expect(getCanvasNodeTaskProgress("proj-mirror", "child-1")).toBeUndefined();
    expect(getCanvasNodeTaskProgress("proj-mirror", "batch-root")).toBeUndefined();
});
