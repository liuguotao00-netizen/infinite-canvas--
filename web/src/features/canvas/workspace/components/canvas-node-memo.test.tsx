// @vitest-environment jsdom
import React from "react";
import { fireEvent, render } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const contentRenderCount = vi.hoisted(() => ({ value: 0 }));
const lastHoverPreviewAllowed = vi.hoisted(() => ({ value: undefined as boolean | undefined }));

vi.mock("./canvas-node-content", () => ({
    NodeContent: (props: {
        node: CanvasNodeData;
        hoverPreviewAllowed?: boolean;
        renderNodeContent?: (node: CanvasNodeData) => React.ReactNode;
    }) => {
        contentRenderCount.value += 1;
        lastHoverPreviewAllowed.value = props.hoverPreviewAllowed;
        return (
            <div data-testid={`content-${props.node.id}`}>
                {props.node.type === CanvasNodeType.Config ? props.renderNodeContent?.(props.node) : props.node.title}
            </div>
        );
    },
    CanvasNodeLodContent: (props: { node: CanvasNodeData }) => {
        contentRenderCount.value += 1;
        return <div data-testid={`lod-${props.node.id}`}>{props.node.title}</div>;
    },
    NodeExternalHeader: () => null,
    MediaBottomInfoOverlay: (props: { dimensionLabel: string | null; visible: boolean; hideUploadStatus?: boolean }) => (
        <div
            data-testid="media-bottom-info-overlay"
            data-visible={String(props.visible)}
            data-dimension={props.dimensionLabel ?? ""}
            data-hide-upload-status={String(Boolean(props.hideUploadStatus))}
        />
    ),
    formatMediaDimensionLabel: (node: CanvasNodeData, includeNaturalSize: boolean) =>
        includeNaturalSize && node.metadata?.naturalWidth && node.metadata?.naturalHeight
            ? `${node.metadata.naturalWidth}x${node.metadata.naturalHeight}`
            : null,
    headerIncludesNaturalDimensions: (_node: CanvasNodeData, hasVisualMediaContent: boolean) => hasVisualMediaContent,
}));

vi.mock("./canvas-node-resize-motion", () => ({
    useCanvasNodeResizeMotion: () => null,
    useCanvasNodeResizeStyle: () => undefined,
}));

vi.mock("./use-canvas-node-resize", () => ({
    useCanvasNodeResize: () => () => undefined,
}));

vi.mock("./canvas-overlay-layer", () => ({
    useCanvasOverlayLayer: () => ({ zIndex: 20, activate: () => undefined }),
}));

vi.mock("./use-canvas-connection-tilt", () => ({
    useCanvasConnectionTilt: () => undefined,
}));

import { CanvasNode } from "./canvas-node";
import type { CanvasNodeProps } from "./canvas-node-types";

function makeBaseProps(node: CanvasNodeData): CanvasNodeProps {
    const noop = () => undefined;
    return {
        data: node,
        scale: 1,
        renderLOD: "full",
        mediaActive: false,
        onMediaPlayRequest: noop,
        onMediaDeactivate: noop,
        isSelected: false,
        isRelated: false,
        isFocusRelated: false,
        isConnectionTarget: false,
        connectionApproach: null,
        isConnecting: false,
        showPanel: false,
        showImageInfo: false,
        renderPanel: () => null,
        renderNodeContent: () => null,
        batchCount: 0,
        groupChildCount: 0,
        isGroupDropTarget: false,
        batchExpanded: false,
        batchClosing: false,
        batchOpening: false,
        batchRecovering: false,
        batchMotion: { x: 10, y: 20, index: 1 },
        onMouseDown: noop,
        onHoverStart: noop,
        onHoverEnd: noop,
        onConnectStart: noop,
        onResize: noop,
        onContentChange: noop,
        onTitleChange: noop,
        onContextMenu: noop,
    };
}

describe("CanvasNode areCanvasNodePropsEqual 防陪跑重渲染守卫", () => {
    beforeEach(() => {
        contentRenderCount.value = 0;
        lastHoverPreviewAllowed.value = undefined;
    });

    it("图片节点在 batchMotion/connectionApproach 等值新对象、renderNodeContent 与关闭态 renderPanel 引用变更时零重渲染", () => {
        const imageNode: CanvasNodeData = {
            id: "img-1",
            type: CanvasNodeType.Image,
            title: "图 1",
            position: { x: 0, y: 0 },
            width: 320,
            height: 200,
            metadata: { content: "https://example.com/1.png", status: "success" },
        };
        const base = makeBaseProps(imageNode);
        const { rerender } = render(<CanvasNode {...base} />);
        expect(contentRenderCount.value).toBe(1);

        // 传入全新的等值 batchMotion、connectionApproach、以及全新的 renderNodeContent / renderPanel 回调引用与未开面板态的 panelWidth
        rerender(
            <CanvasNode
                {...base}
                panelWidth={300}
                batchMotion={{ x: 10, y: 20, index: 1 }}
                connectionApproach={null}
                renderNodeContent={() => <span>custom</span>}
                renderPanel={() => <span>panel</span>}
            />,
        );
        expect(contentRenderCount.value).toBe(1);

        // 改变任意真实展示态 prop（如 mediaActive、renderLOD、isSelected、batchMotion.x）必须触发重渲染
        rerender(<CanvasNode {...base} mediaActive={true} />);
        expect(contentRenderCount.value).toBe(2);

        rerender(<CanvasNode {...base} mediaActive={true} batchMotion={{ x: 12, y: 20, index: 1 }} />);
        expect(contentRenderCount.value).toBe(3);

        rerender(<CanvasNode {...base} mediaActive={true} batchMotion={{ x: 12, y: 20, index: 1 }} isSelected={true} />);
        expect(contentRenderCount.value).toBe(4);
    });

    it("Config 节点依赖 renderNodeContent，回调变化时正常重渲染不漏刷", () => {
        const configNode: CanvasNodeData = {
            id: "cfg-1",
            type: CanvasNodeType.Config,
            title: "配置 1",
            position: { x: 0, y: 0 },
            width: 440,
            height: 240,
            metadata: { status: "idle" },
        };
        const base = makeBaseProps(configNode);
        const { rerender, getByText } = render(<CanvasNode {...base} renderNodeContent={() => <span>v1</span>} />);
        expect(contentRenderCount.value).toBe(1);
        expect(getByText("v1")).toBeTruthy();

        rerender(<CanvasNode {...base} renderNodeContent={() => <span>v2</span>} />);
        expect(contentRenderCount.value).toBe(2);
        expect(getByText("v2")).toBeTruthy();
    });

    it("分组节点输出 data-node-type='group' 与唯一 data-group-header，展开/折叠态均可重命名，非 full LOD 保持 z-[5]", () => {
        const onTitleChange = vi.fn();
        const expandedGroup: CanvasNodeData = {
            id: "g-1",
            type: CanvasNodeType.Group,
            title: "镜头组 A",
            position: { x: 0, y: 0 },
            width: 600,
            height: 400,
            metadata: { collapsed: false },
        };
        const base = {
            ...makeBaseProps(expandedGroup),
            groupChildCount: 3,
            onTitleChange,
        };
        const { container, rerender, getByLabelText } = render(<CanvasNode {...base} />);

        const rootEl = container.querySelector('[data-node-id="g-1"]') as HTMLElement;
        expect(rootEl.getAttribute("data-node-type")).toBe("group");
        expect(rootEl.querySelector("[data-group-header]")).not.toBeNull();
        // 唯一一套计数徽章，不重复渲染外部标题栏计数
        expect(rootEl.querySelectorAll("[data-group-child-badge]").length).toBe(1);
        expect(rootEl.textContent?.match(/3 个节点/g)?.length).toBe(1);

        // 折叠态同样支持点击重命名按钮编辑标题并回调 onTitleChange
        const collapsedGroup: CanvasNodeData = {
            ...expandedGroup,
            height: 56,
            metadata: { collapsed: true, expandedHeight: 400 },
        };
        rerender(<CanvasNode {...base} data={collapsedGroup} />);
        const renameBtn = getByLabelText("编辑分组名称：镜头组 A");
        fireEvent.click(renameBtn);
        const input = getByLabelText("分组名称") as HTMLInputElement;
        expect(input.value).toBe("镜头组 A");
        fireEvent.change(input, { target: { value: "镜头组 B" } });
        fireEvent.blur(input);
        expect(onTitleChange).toHaveBeenCalledWith("g-1", "镜头组 B");

        // 非 full LOD 分组保持 data-node-type="group" 与 z-[5]
        rerender(<CanvasNode {...base} data={expandedGroup} renderLOD="preview" />);
        const lodRoot = container.querySelector('[data-node-id="g-1"]') as HTMLElement;
        expect(lodRoot.getAttribute("data-node-type")).toBe("group");
        expect(lodRoot.className).toContain("z-[5]");
    });

    it("hoverPreviewAllowed 严格依据入参原始 renderLOD === 'full' && !referenceSelectionState，悬停升格低 LOD 仍为 false", () => {
        const videoNode: CanvasNodeData = {
            id: "vid-1",
            type: CanvasNodeType.Video,
            title: "视频 1",
            position: { x: 0, y: 0 },
            width: 320,
            height: 200,
            metadata: { content: "https://example.com/v.mp4", status: "success" },
        };
        const base = makeBaseProps(videoNode);
        const { container, rerender } = render(<CanvasNode {...base} renderLOD="full" />);
        expect(lastHoverPreviewAllowed.value).toBe(true);

        rerender(<CanvasNode {...base} renderLOD="full" referenceSelectionState="available" />);
        expect(lastHoverPreviewAllowed.value).toBe(false);

        // 原始 renderLOD 为 preview 时，即使悬停升格进 full 渲染壳，hoverPreviewAllowed 必须仍为 false
        rerender(<CanvasNode {...base} renderLOD="preview" />);
        const nodeEl = container.querySelector('[data-node-id="vid-1"]') as HTMLElement;
        fireEvent.mouseEnter(nodeEl);
        expect(lastHoverPreviewAllowed.value).toBe(false);
    });

    it("showImageInfo 为 false 时隐藏常规媒体底部信息条，为 true 时正常渲染并响应悬停显隐", () => {
        const imageNode: CanvasNodeData = {
            id: "img-info-1",
            type: CanvasNodeType.Image,
            title: "图信息",
            position: { x: 0, y: 0 },
            width: 320,
            height: 200,
            metadata: {
                content: "https://example.com/info.png",
                storageKey: "resource:img-info-1",
                status: "success",
                naturalWidth: 1024,
                naturalHeight: 768,
            },
        };
        const base = makeBaseProps(imageNode);
        const { container, queryByTestId, rerender } = render(<CanvasNode {...base} showImageInfo={false} />);
        const nodeEl = container.querySelector('[data-node-id="img-info-1"]') as HTMLElement;
        expect(queryByTestId("media-bottom-info-overlay")).toBeNull();

        // showImageInfo 关闭时，即便悬停也不应展示媒体底部信息条
        fireEvent.mouseEnter(nodeEl);
        expect(queryByTestId("media-bottom-info-overlay")).toBeNull();
        fireEvent.mouseLeave(nodeEl);

        // 打开 showImageInfo 后正常挂载底部媒体信息条，并在悬停时切换可见
        rerender(<CanvasNode {...base} showImageInfo={true} />);
        const overlay = queryByTestId("media-bottom-info-overlay");
        expect(overlay).not.toBeNull();
        expect(overlay?.getAttribute("data-dimension")).toBe("1024x768");
        expect(overlay?.getAttribute("data-visible")).toBe("false");

        fireEvent.mouseEnter(nodeEl);
        expect(queryByTestId("media-bottom-info-overlay")?.getAttribute("data-visible")).toBe("true");
        expect(queryByTestId("media-bottom-info-overlay")?.getAttribute("data-hide-upload-status")).toBe("false");

        // 只读公开分享态：透传 hideUploadStatus=true，且无自然尺寸时不渲染空的底部遮罩条
        rerender(<CanvasNode {...base} showImageInfo={true} readOnly={true} />);
        expect(queryByTestId("media-bottom-info-overlay")?.getAttribute("data-hide-upload-status")).toBe("true");

        const noDimensionSharedNode: CanvasNodeData = {
            ...imageNode,
            metadata: {
                content: "/api/public/canvas-shares/tok/resources/img-1/file",
                status: "success",
            },
        };
        rerender(<CanvasNode {...base} data={noDimensionSharedNode} showImageInfo={true} readOnly={true} />);
        expect(queryByTestId("media-bottom-info-overlay")).toBeNull();
    });
});
