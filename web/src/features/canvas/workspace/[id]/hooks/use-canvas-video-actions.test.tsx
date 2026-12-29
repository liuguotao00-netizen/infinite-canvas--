import { act, renderHook } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { useCanvasVideoActions } from "./use-canvas-video-actions";

const mockCatalogVideoCapability = vi.fn();

vi.mock("@/shared/lib/catalog-capability", () => ({
    catalogVideoCapability: (...args: unknown[]) => mockCatalogVideoCapability(...args),
}));

function makeVideoNode(id = "vid-1", model = "video-basic"): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Video,
        title: "镜头1",
        position: { x: 100, y: 100 },
        width: 420,
        height: 236,
        metadata: {
            content: "https://cdn.example/v1.mp4",
            status: "success",
            prompt: "海边落日",
            model,
        },
    };
}

describe("useCanvasVideoActions.extendVideo", () => {
    test("普通模型走尾帧提取并创建绑定 firstFrameNodeId 的续写视频节点", async () => {
        mockCatalogVideoCapability.mockReturnValue({ operations: ["text_to_video", "image_to_video"] });
        const source = makeVideoNode("vid-1", "video-basic");
        const lastFrame: CanvasNodeData = {
            id: "frame-last",
            type: CanvasNodeType.Image,
            title: "尾帧",
            position: { x: 600, y: 100 },
            width: 420,
            height: 236,
            metadata: { content: "https://cdn.example/last.png", status: "success" },
        };
        const nodesRef = { current: [source] as CanvasNodeData[] };
        const appendDerived = vi.fn();
        const setDialogNodeId = vi.fn();
        const captureFrame = vi.fn(async () => {
            nodesRef.current = [...nodesRef.current, lastFrame];
            return { nodeIds: [lastFrame.id] };
        });

        const { result } = renderHook(() =>
            useCanvasVideoActions(
                {
                    projectId: "proj-1",
                    generationRuntime: {} as never,
                    message: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() } as never,
                    effectiveConfig: { ...defaultConfig, videoModel: "video-basic" },
                    nodes: nodesRef.current,
                    nodesRef,
                    connectionsRef: { current: [] },
                    setNodes: vi.fn(),
                    setConnections: vi.fn(),
                    setSelectedNodeIds: vi.fn(),
                    setSelectedConnectionId: vi.fn(),
                    setDialogNodeId,
                },
                {
                    videoFrames: { captureFrame },
                    editor: { appendDerived },
                    media: {},
                    signal: new AbortController().signal,
                } as never,
                { handleStopNode: vi.fn() } as never,
            ),
        );

        await act(async () => {
            await result.current.extendVideo("vid-1");
        });

        expect(captureFrame).toHaveBeenCalledWith(source, "last", expect.anything());
        expect(appendDerived).toHaveBeenCalledTimes(1);
        const createdVideo = appendDerived.mock.calls[0]?.[1]?.[0] as CanvasNodeData;
        expect(createdVideo.type).toBe(CanvasNodeType.Video);
        expect(createdVideo.metadata?.firstFrameNodeId).toBe("frame-last");
        expect(setDialogNodeId).toHaveBeenCalledWith(createdVideo.id);
    });

    test("支持原生 extend 能力合同的模型直接连线源视频并设置 mode=extend", async () => {
        mockCatalogVideoCapability.mockReturnValue({ operations: ["text_to_video", "extend"] });
        const source = makeVideoNode("vid-2", "video-extend-pro");
        const nodesRef = { current: [source] as CanvasNodeData[] };
        const appendDerived = vi.fn();
        const captureFrame = vi.fn();
        const setDialogNodeId = vi.fn();

        const { result } = renderHook(() =>
            useCanvasVideoActions(
                {
                    projectId: "proj-1",
                    generationRuntime: {} as never,
                    message: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() } as never,
                    effectiveConfig: { ...defaultConfig, videoModel: "video-extend-pro" },
                    nodes: nodesRef.current,
                    nodesRef,
                    connectionsRef: { current: [] },
                    setNodes: vi.fn(),
                    setConnections: vi.fn(),
                    setSelectedNodeIds: vi.fn(),
                    setSelectedConnectionId: vi.fn(),
                    setDialogNodeId,
                },
                {
                    videoFrames: { captureFrame },
                    editor: { appendDerived },
                    media: {},
                    signal: new AbortController().signal,
                } as never,
                { handleStopNode: vi.fn() } as never,
            ),
        );

        await act(async () => {
            await result.current.extendVideo("vid-2");
        });

        expect(captureFrame).not.toHaveBeenCalled();
        expect(appendDerived).toHaveBeenCalledTimes(1);
        const createdVideo = appendDerived.mock.calls[0]?.[1]?.[0] as CanvasNodeData;
        expect(createdVideo.metadata?.mode).toBe("extend");
        expect(createdVideo.metadata?.firstFrameNodeId).toBeUndefined();
        expect(setDialogNodeId).toHaveBeenCalledWith(createdVideo.id);
    });
});
