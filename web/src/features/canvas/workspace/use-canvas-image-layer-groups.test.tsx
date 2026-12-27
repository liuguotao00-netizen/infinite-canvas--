import { useState } from "react";
import { act, renderHook, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const compose = vi.hoisted(() => vi.fn(async () => new Blob(["png"], { type: "image/png" })));
const upload = vi.hoisted(() => vi.fn(async () => ({ url: "https://cdn.example/composite.png", storageKey: "resource:composite", mimeType: "image/png", bytes: 3, width: 1024, height: 768 })));

vi.mock("@/features/canvas/services/canvas-image-layer-compositor", () => ({ composeCanvasImageLayerGroup: compose }));
vi.mock("@/shared/media/image-storage", () => ({ uploadImage: upload }));

import { useCanvasImageLayerGroups } from "./use-canvas-image-layer-groups";

test("图层组可见性/位置变化后重建合成图并回写根节点内容", async () => {
    const root: CanvasNodeData = {
        id: "root",
        type: CanvasNodeType.Image,
        title: "图层组",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { status: "success", imageLayerGroup: { width: 1024, height: 768, compositeStatus: "idle", layers: [{ nodeId: "layer-1", x: 0, y: 0, visible: true }] } },
    };
    const layer: CanvasNodeData = {
        id: "layer-1",
        type: CanvasNodeType.Image,
        title: "前景",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "https://cdn.example/layer.png", storageKey: "resource:layer", status: "success" },
    };
    const nodes = [root, layer];
    const setNodes = vi.fn();
    renderHook(() =>
        useCanvasImageLayerGroups({
            enabled: true,
            projectId: "p",
            nodes,
            nodesRef: { current: nodes },
            setNodes,
        }),
    );
    await waitFor(() => {
        let state = nodes;
        for (const call of setNodes.mock.calls) {
            const update = call[0];
            state = typeof update === "function" ? update(state) : update;
        }
        expect(state[0].metadata?.content).toBe("https://cdn.example/composite.png");
    });
    expect(compose).toHaveBeenCalledOnce();
    expect(upload).toHaveBeenCalledOnce();
    let state = nodes;
    for (const call of setNodes.mock.calls) {
        const update = call[0];
        state = typeof update === "function" ? update(state) : update;
    }
    expect(state[0].metadata).toMatchObject({
        content: "https://cdn.example/composite.png",
        storageKey: "resource:composite",
        imageLayerGroup: { compositeStatus: "ready", width: 1024, height: 768 },
    });
    expect(state[1].metadata?.content).toBe("https://cdn.example/layer.png");
});

test("多个图层组并发重合成时按 root.id 独立隔离，互不覆盖或误丢弃结果", async () => {
    compose.mockReset();
    upload.mockReset();

    let resolveA!: (blob: Blob) => void;
    let resolveB!: (blob: Blob) => void;
    compose
        .mockImplementationOnce(() => new Promise<Blob>((resolve) => { resolveA = resolve; }))
        .mockImplementationOnce(() => new Promise<Blob>((resolve) => { resolveB = resolve; }));

    upload
        .mockResolvedValueOnce({ url: "https://cdn.example/composite-a.png", storageKey: "resource:comp-a", mimeType: "image/png", bytes: 4, width: 800, height: 600 })
        .mockResolvedValueOnce({ url: "https://cdn.example/composite-b.png", storageKey: "resource:comp-b", mimeType: "image/png", bytes: 5, width: 640, height: 480 });

    const rootA: CanvasNodeData = {
        id: "root-a",
        type: CanvasNodeType.Image,
        title: "图层组 A",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { status: "success", imageLayerGroup: { width: 800, height: 600, compositeStatus: "idle", layers: [{ nodeId: "layer-a", x: 0, y: 0, visible: true }] } },
    };
    const layerA: CanvasNodeData = {
        id: "layer-a",
        type: CanvasNodeType.Image,
        title: "前景 A",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "https://cdn.example/la.png", storageKey: "resource:la", status: "success" },
    };
    const rootB: CanvasNodeData = {
        id: "root-b",
        type: CanvasNodeType.Image,
        title: "图层组 B",
        position: { x: 200, y: 0 },
        width: 100,
        height: 100,
        metadata: { status: "success", imageLayerGroup: { width: 640, height: 480, compositeStatus: "idle", layers: [{ nodeId: "layer-b", x: 0, y: 0, visible: true }] } },
    };
    const layerB: CanvasNodeData = {
        id: "layer-b",
        type: CanvasNodeType.Image,
        title: "前景 B",
        position: { x: 200, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "https://cdn.example/lb.png", storageKey: "resource:lb", status: "success" },
    };

    let currentNodes: CanvasNodeData[] = [rootA, layerA, rootB, layerB];
    const nodesRef = { current: currentNodes };
    const setNodes = vi.fn((updater: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
        currentNodes = typeof updater === "function" ? updater(currentNodes) : updater;
        nodesRef.current = currentNodes;
    });

    renderHook(() =>
        useCanvasImageLayerGroups({
            enabled: true,
            projectId: "p-concurrent",
            nodes: currentNodes,
            nodesRef,
            setNodes,
        }),
    );

    expect(compose).toHaveBeenCalledTimes(2);
    // 先完成 A 再完成 B，验证 A 不会被 B 的并发启动作废。
    resolveA(new Blob(["a"], { type: "image/png" }));
    resolveB(new Blob(["b"], { type: "image/png" }));

    await waitFor(() => {
        const nextA = currentNodes.find((n) => n.id === "root-a");
        const nextB = currentNodes.find((n) => n.id === "root-b");
        expect(nextA?.metadata?.imageLayerGroup?.compositeStatus).toBe("ready");
        expect(nextB?.metadata?.imageLayerGroup?.compositeStatus).toBe("ready");
        expect(nextA?.metadata?.content).toBe("https://cdn.example/composite-a.png");
        expect(nextB?.metadata?.content).toBe("https://cdn.example/composite-b.png");
    });
});

test("[H-D5] in-flight 重合成期间编辑图层后，旧任务结束自动重排新一轮合成，不卡死 updating", async () => {
    compose.mockReset();
    upload.mockReset();

    let resolveFirst!: (blob: Blob) => void;
    compose
        .mockImplementationOnce(() => new Promise<Blob>((resolve) => { resolveFirst = resolve; }))
        .mockResolvedValueOnce(new Blob(["v2"], { type: "image/png" }));

    upload
        .mockResolvedValueOnce({ url: "https://cdn.example/comp-v2.png", storageKey: "resource:comp-v2", mimeType: "image/png", bytes: 2, width: 1024, height: 768 });

    const makeNodes = (x: number, status: "idle" | "updating" = "idle"): CanvasNodeData[] => [
        {
            id: "root",
            type: CanvasNodeType.Image,
            title: "图层组",
            position: { x: 0, y: 0 },
            width: 100,
            height: 100,
            metadata: { status: "success", imageLayerGroup: { width: 1024, height: 768, compositeStatus: status, layers: [{ nodeId: "layer-1", x, y: 0, visible: true }] } },
        },
        {
            id: "layer-1",
            type: CanvasNodeType.Image,
            title: "前景",
            position: { x: 0, y: 0 },
            width: 100,
            height: 100,
            metadata: { content: "https://cdn.example/layer.png", storageKey: "resource:layer", status: "success" },
        },
    ];

    const nodesRef = { current: makeNodes(0) };
    const { result } = renderHook(() => {
        const [nodes, setNodes] = useState<CanvasNodeData[]>(() => makeNodes(0));
        nodesRef.current = nodes;
        useCanvasImageLayerGroups({
            enabled: true,
            projectId: "p-tail",
            nodes,
            nodesRef,
            setNodes,
        });
        return { nodes, setNodes };
    });

    expect(compose).toHaveBeenCalledTimes(1);

    // in-flight 期间用户移动了图层位置（x: 0 -> 120）
    act(() => {
        result.current.setNodes(makeNodes(120, "updating"));
    });
    // 仍只有 1 次合成在途
    expect(compose).toHaveBeenCalledTimes(1);

    // 旧合成完成：因为签名已过期被丢弃，finally 必须重新触发第 2 次合成
    resolveFirst(new Blob(["v1"], { type: "image/png" }));

    await waitFor(() => {
        expect(compose).toHaveBeenCalledTimes(2);
        const root = result.current.nodes.find((n) => n.id === "root");
        expect(root?.metadata?.imageLayerGroup?.compositeStatus).toBe("ready");
        expect(root?.metadata?.content).toBe("https://cdn.example/comp-v2.png");
    });
});

test("[H-D5] in-flight 合成失败时若签名已变更，旧错误不覆写新编辑状态并触发新重合成", async () => {
    compose.mockReset();
    upload.mockReset();

    let rejectFirst!: (reason: Error) => void;
    compose
        .mockImplementationOnce(() => new Promise<Blob>((_resolve, reject) => { rejectFirst = reject; }))
        .mockResolvedValueOnce(new Blob(["v2"], { type: "image/png" }));

    upload.mockResolvedValueOnce({ url: "https://cdn.example/comp-recovered.png", storageKey: "resource:comp-rec", mimeType: "image/png", bytes: 2, width: 1024, height: 768 });

    const makeNodes = (x: number, status: "idle" | "updating" = "idle"): CanvasNodeData[] => [
        {
            id: "root",
            type: CanvasNodeType.Image,
            title: "图层组",
            position: { x: 0, y: 0 },
            width: 100,
            height: 100,
            metadata: { status: "success", imageLayerGroup: { width: 1024, height: 768, compositeStatus: status, layers: [{ nodeId: "layer-1", x, y: 0, visible: true }] } },
        },
        {
            id: "layer-1",
            type: CanvasNodeType.Image,
            title: "前景",
            position: { x: 0, y: 0 },
            width: 100,
            height: 100,
            metadata: { content: "https://cdn.example/layer.png", storageKey: "resource:layer", status: "success" },
        },
    ];

    const nodesRef = { current: makeNodes(0) };
    const { result } = renderHook(() => {
        const [nodes, setNodes] = useState<CanvasNodeData[]>(() => makeNodes(0));
        nodesRef.current = nodes;
        useCanvasImageLayerGroups({
            enabled: true,
            projectId: "p-tail-err",
            nodes,
            nodesRef,
            setNodes,
        });
        return { nodes, setNodes };
    });

    // in-flight 期间发生新编辑
    act(() => {
        result.current.setNodes(makeNodes(80, "updating"));
    });

    // 旧任务失败
    rejectFirst(new Error("旧合成网络抖动"));

    await waitFor(() => {
        expect(compose).toHaveBeenCalledTimes(2);
        const root = result.current.nodes.find((n) => n.id === "root");
        expect(root?.metadata?.imageLayerGroup?.compositeStatus).toBe("ready");
        expect(root?.metadata?.imageLayerGroup?.compositeError).toBeUndefined();
        expect(root?.metadata?.content).toBe("https://cdn.example/comp-recovered.png");
    });
});
