// @vitest-environment jsdom
import { createRef } from "react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { App } from "antd";
import { afterEach, describe, expect, it, vi } from "vitest";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { MediaConversionNodeContent } from "./canvas-media-conversion-node-content";
import type { NodeContentRendererProps } from "./canvas-node-types";

const downloadGeneratedImageMock = vi.fn().mockResolvedValue(undefined);

vi.mock("react-router", () => ({
    useParams: () => ({ id: "proj-1" }),
}));

vi.mock("@/shared/media/image-storage", () => ({
    downloadGeneratedImage: (...args: unknown[]) => downloadGeneratedImageMock(...args),
    getProxyUrl: (url: string) => url,
    loadCorsSafeImageElement: vi.fn(),
    uploadImage: vi.fn(),
}));

let mockProject: Pick<CanvasProject, "id" | "title" | "nodes" | "connections" | "updatedAt"> | null = null;

vi.mock("../../stores/use-canvas-store", () => ({
    selectCanvasProject: () => mockProject,
    useCanvasStore: Object.assign(
        (selector: (state: unknown) => unknown) => selector({}),
        {
            getState: () => ({ updateProject: vi.fn() }),
        },
    ),
}));

afterEach(() => {
    cleanup();
    downloadGeneratedImageMock.mockClear();
    mockProject = null;
});

function makeImageNode(id: string, url: string): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `图-${id}`,
        position: { x: 0, y: 0 },
        width: 300,
        height: 300,
        metadata: { content: url },
    };
}

function makeRendererProps(node: CanvasNodeData): NodeContentRendererProps {
    return {
        node,
        scale: 1,
        theme: canvasThemes.dark,
        isSelected: false,
        isEditingContent: false,
        textareaRef: createRef<HTMLTextAreaElement | null>(),
        isBatchRoot: false,
        batchCount: 0,
        batchExpanded: false,
        batchOpening: false,
        batchRecovering: false,
        onResize: vi.fn(),
        onContentChange: vi.fn(),
        onStopEditing: vi.fn(),
        mentionReferences: [],
    };
}

describe("MediaConversionNodeContent (多输入阻断与结果 PNG 一键下载)", () => {
    it("连入多张上游图片时显式冲突告警并禁用转换按钮，不再静默取第一张", () => {
        const convNode: CanvasNodeData = {
            id: "conv-1",
            type: CanvasNodeType.MediaConversion,
            title: "线稿提取",
            position: { x: 400, y: 0 },
            width: 320,
            height: 360,
            metadata: { mediaConversion: { operation: "edge-canny", status: "idle" } },
        };
        mockProject = {
            id: "proj-1",
            title: "测试画布",
            nodes: [makeImageNode("img-1", "https://cdn.example/1.png"), makeImageNode("img-2", "https://cdn.example/2.png"), convNode],
            connections: [
                { id: "c1", fromNodeId: "img-1", toNodeId: "conv-1" },
                { id: "c2", fromNodeId: "img-2", toNodeId: "conv-1" },
            ],
            updatedAt: "2026-12-29T00:00:00.000Z",
        };

        render(
            <App>
                <MediaConversionNodeContent {...makeRendererProps(convNode)} />
            </App>,
        );

        expect(screen.getByRole("alert").textContent).toContain("仅支持连接 1 张上游图片");
        expect(screen.getByRole("button", { name: "本地转换" })).toBeDisabled();
    });

    it("存在预处理结果时提供下载按钮，点击复用权威 downloadGeneratedImage 导出 PNG", async () => {
        const convNode: CanvasNodeData = {
            id: "conv-2",
            type: CanvasNodeType.MediaConversion,
            title: "边缘图",
            position: { x: 400, y: 0 },
            width: 320,
            height: 360,
            metadata: {
                content: "https://cdn.example/result.png",
                mimeType: "image/png",
                mediaConversion: { operation: "invert-edge", status: "completed", sourceNodeId: "img-1" },
            },
        };
        mockProject = {
            id: "proj-1",
            title: "测试画布",
            nodes: [makeImageNode("img-1", "https://cdn.example/1.png"), convNode],
            connections: [{ id: "c1", fromNodeId: "img-1", toNodeId: "conv-2" }],
            updatedAt: "2026-12-29T00:00:00.000Z",
        };

        render(
            <App>
                <MediaConversionNodeContent {...makeRendererProps(convNode)} />
            </App>,
        );

        const downloadBtn = screen.getByRole("button", { name: "下载预处理结果" });
        fireEvent.click(downloadBtn);
        await vi.waitFor(() => expect(downloadGeneratedImageMock).toHaveBeenCalledTimes(1));
        expect(downloadGeneratedImageMock).toHaveBeenCalledWith("https://cdn.example/result.png", "边缘图-invert-edge", "image/png");
    });
});
