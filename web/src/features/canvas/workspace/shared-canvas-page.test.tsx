// @vitest-environment jsdom
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";

const mocks = vi.hoisted(() => ({
    getPublicCanvasShare: vi.fn(),
    leaferProps: [] as Array<{ connections: unknown[]; selectionBox: unknown; selectedNodeIds: ReadonlySet<string> }>,
    nodePropsById: new Map<
        string,
        {
            renderLOD?: string;
            mediaActive?: boolean;
            readOnly?: boolean;
            showImageInfo?: boolean;
            showPanel?: boolean;
            onMediaPlayRequest?: (id: string) => void;
            onMediaDeactivate?: (id: string) => void;
            onViewImage?: (node: CanvasNodeData) => void;
            onMouseDown?: (event: React.PointerEvent, id: string) => void;
        }
    >(),
}));

vi.mock("../services/api/canvas-share", () => ({
    getPublicCanvasShare: mocks.getPublicCanvasShare,
}));

vi.mock("./components/canvas-leafer-graphics-layer", () => ({
    CanvasLeaferGraphicsLayer: (props: {
        connections: unknown[];
        selectionBox: unknown;
        selectedNodeIds: ReadonlySet<string>;
    }) => {
        mocks.leaferProps.push({
            connections: props.connections,
            selectionBox: props.selectionBox,
            selectedNodeIds: props.selectedNodeIds,
        });
        return <div data-testid="mock-leafer-layer" data-connection-count={String(props.connections.length)} />;
    },
}));

vi.mock("./components/canvas-node", () => ({
    CanvasNode: (props: {
        data: CanvasNodeData;
        renderLOD?: string;
        mediaActive?: boolean;
        readOnly?: boolean;
        showImageInfo?: boolean;
        showPanel?: boolean;
        onMediaPlayRequest?: (id: string) => void;
        onMediaDeactivate?: (id: string) => void;
        onViewImage?: (node: CanvasNodeData) => void;
        onMouseDown: (event: React.PointerEvent, id: string) => void;
    }) => {
        mocks.nodePropsById.set(props.data.id, {
            renderLOD: props.renderLOD,
            mediaActive: props.mediaActive,
            readOnly: props.readOnly,
            showImageInfo: props.showImageInfo,
            showPanel: props.showPanel,
            onMediaPlayRequest: props.onMediaPlayRequest,
            onMediaDeactivate: props.onMediaDeactivate,
            onViewImage: props.onViewImage,
            onMouseDown: props.onMouseDown,
        });
        return (
            <div
                data-testid={`shared-node-${props.data.id}`}
                data-node-id={props.data.id}
                data-lod={props.renderLOD || ""}
                data-media-active={props.mediaActive ? "true" : "false"}
                onPointerDown={(event) => props.onMouseDown(event, props.data.id)}
            >
                {props.data.title}
            </div>
        );
    },
}));

vi.mock("./components/canvas-fullscreen-preview", () => ({
    FullscreenPreview: (props: { src: string; alt: string; isVideo?: boolean; onClose: () => void }) => (
        <div data-testid="mock-fullscreen-preview" data-src={props.src} data-is-video={props.isVideo ? "true" : "false"}>
            <span>{props.alt}</span>
            <button type="button" onClick={props.onClose}>
                关闭全屏预览
            </button>
        </div>
    ),
}));

vi.mock("./components/canvas-zoom-controls", () => ({
    CanvasZoomControls: () => <div data-testid="mock-zoom-controls" />,
}));

vi.mock("./components/canvas-text-editor-modal", () => ({
    CanvasTextEditorModal: () => null,
}));

vi.mock("../media/adapters/playback-channel", () => ({
    createBrowserAudioPlaybackChannel: () => ({
        play: vi.fn(),
        pause: vi.fn(),
        stop: vi.fn(),
        seek: vi.fn(),
        setVolume: vi.fn(),
        subscribe: () => () => undefined,
        dispose: vi.fn(),
    }),
}));

vi.mock("../media/adapters/waveform", () => ({
    createBrowserAudioWaveformPort: () => ({
        load: vi.fn(async () => []),
    }),
}));

import SharedCanvasPage from "./shared-canvas-page";

function makeNode(id: string, x: number, y: number, type: CanvasNodeType = CanvasNodeType.Image): CanvasNodeData {
    return {
        id,
        type,
        title: `共享节点-${id}`,
        position: { x, y },
        width: 240,
        height: 160,
        metadata: { status: "success", content: `https://cdn.example/${id}.${type === CanvasNodeType.Video ? "mp4" : "png"}` },
    };
}

function makeProject(): CanvasProject {
    return {
        id: "proj-shared-1",
        title: "公开分享虚拟化测试",
        revision: 1,
        createdAt: "2026-12-28T00:00:00Z",
        updatedAt: "2026-12-28T00:00:00Z",
        viewport: { x: 0, y: 0, k: 1 },
        backgroundMode: "lines",
        connectionStyle: "step",
        showImageInfo: false,
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: false, width: 390 },
        nodes: [
            makeNode("v1", 80, 80, CanvasNodeType.Video),
            makeNode("v2", 420, 80, CanvasNodeType.Video),
            makeNode("n3", 760, 80, CanvasNodeType.Image),
            // 远在视口外的节点，虚拟化窗口应当裁剪掉，不挂载其 DOM
            makeNode("far-node", 9800, 9800, CanvasNodeType.Image),
        ],
        connections: [
            { id: "c-v1-v2", fromNodeId: "v1", toNodeId: "v2" },
            { id: "c-v2-n3", fromNodeId: "v2", toNodeId: "n3" },
        ],
    };
}

describe("SharedCanvasPage 虚拟化、Leafer 连线与单槽视频", () => {
    beforeEach(() => {
        mocks.getPublicCanvasShare.mockReset();
        mocks.leaferProps.length = 0;
        mocks.nodePropsById.clear();
    });

    it("裁剪视口外远端节点、常态 0 SVG 连线 DOM（全交 Leafer）、选中仅挂关联流光并保证单槽视频互斥", async () => {
        mocks.getPublicCanvasShare.mockResolvedValue({ project: makeProject() });

        const { container } = render(
            <MemoryRouter initialEntries={["/share/tok-1"]}>
                <Routes>
                    <Route path="/share/:token" element={<SharedCanvasPage />} />
                </Routes>
            </MemoryRouter>,
        );

        await waitFor(() => {
            expect(screen.getByTestId("shared-node-v1")).toBeInTheDocument();
        });

        // 1. 虚拟化生效：屏内节点挂载且透传 renderLOD，远端屏外节点未挂载 DOM
        expect(screen.getByTestId("shared-node-v1")).toHaveAttribute("data-lod", "full");
        expect(screen.getByTestId("shared-node-v2")).toBeInTheDocument();
        expect(screen.queryByTestId("shared-node-far-node")).toBeNull();

        // 2. 静态连线全交 Leafer 渲染，常态未选节点时 SVG 0 条连线 DOM，且 SVG 尺寸与主画布 10000px 对齐
        const leaferLayer = screen.getByTestId("mock-leafer-layer");
        expect(leaferLayer).toHaveAttribute("data-connection-count", "2");
        const latestLeafer = mocks.leaferProps[mocks.leaferProps.length - 1];
        expect(latestLeafer?.selectionBox).toBeNull();
        expect(latestLeafer?.selectedNodeIds.size).toBe(0);
        expect(container.querySelectorAll("svg path[data-connection-id]").length).toBe(0);
        const overlaySvg = container.querySelector("svg.overflow-visible");
        expect(overlaySvg?.getAttribute("class")).toContain("h-[10000px]");
        expect(overlaySvg?.getAttribute("class")).toContain("w-[10000px]");

        // 3. 点击选中节点 v1：仅挂载其关联边 c-v1-v2 的流光，不挂载无关边 c-v2-n3
        fireEvent.pointerDown(screen.getByTestId("shared-node-v1"));
        expect(container.querySelectorAll('svg path[data-connection-id="c-v1-v2"]').length).toBeGreaterThan(0);
        expect(container.querySelector('svg path[data-connection-id="c-v2-n3"]')).toBeNull();
        expect(container.querySelector("[data-connection-beam]")).not.toBeNull();

        // 4. 单槽视频互斥：激活 v1 -> 切到 v2 自动失活 v1 -> 反激活归零
        act(() => {
            mocks.nodePropsById.get("v1")?.onMediaPlayRequest?.("v1");
        });
        expect(screen.getByTestId("shared-node-v1")).toHaveAttribute("data-media-active", "true");
        expect(screen.getByTestId("shared-node-v2")).toHaveAttribute("data-media-active", "false");

        act(() => {
            mocks.nodePropsById.get("v2")?.onMediaPlayRequest?.("v2");
        });
        expect(screen.getByTestId("shared-node-v1")).toHaveAttribute("data-media-active", "false");
        expect(screen.getByTestId("shared-node-v2")).toHaveAttribute("data-media-active", "true");

        act(() => {
            mocks.nodePropsById.get("v2")?.onMediaDeactivate?.("v2");
        });
        expect(screen.getByTestId("shared-node-v2")).toHaveAttribute("data-media-active", "false");

        // 5. 透传 onViewImage：点击视频放大预览后打开只读全屏预览并释放内联视频槽位，关闭后消失
        act(() => {
            mocks.nodePropsById.get("v1")?.onMediaPlayRequest?.("v1");
        });
        expect(screen.getByTestId("shared-node-v1")).toHaveAttribute("data-media-active", "true");

        const v1Node = makeProject().nodes[0]!;
        act(() => {
            mocks.nodePropsById.get("v1")?.onViewImage?.(v1Node);
        });
        const preview = screen.getByTestId("mock-fullscreen-preview");
        expect(preview).toHaveAttribute("data-is-video", "true");
        expect(preview).toHaveAttribute("data-src", "https://cdn.example/v1.mp4");
        expect(screen.getByTestId("shared-node-v1")).toHaveAttribute("data-media-active", "false");

        fireEvent.click(screen.getByRole("button", { name: "关闭全屏预览" }));
        expect(screen.queryByTestId("mock-fullscreen-preview")).toBeNull();
    });

    it("showImageInfo=true 时透传只读态 readOnly=true、showPanel=false 且不渲染任何未上传文本", async () => {
        mocks.getPublicCanvasShare.mockResolvedValue({
            project: {
                ...makeProject(),
                showImageInfo: true,
            },
        });

        const { container } = render(
            <MemoryRouter initialEntries={["/share/tok-info"]}>
                <Routes>
                    <Route path="/share/:token" element={<SharedCanvasPage />} />
                </Routes>
            </MemoryRouter>,
        );

        await waitFor(() => {
            expect(screen.getByTestId("shared-node-v1")).toBeInTheDocument();
        });

        expect(mocks.nodePropsById.get("v1")?.readOnly).toBe(true);
        expect(mocks.nodePropsById.get("v1")?.showImageInfo).toBe(true);
        expect(mocks.nodePropsById.get("v1")?.showPanel).toBe(false);
        expect(container.textContent).not.toContain("未上传");
    });
});
