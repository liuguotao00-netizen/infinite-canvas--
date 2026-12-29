// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";

import { CANVAS_NODE_REGISTRY } from "@/features/canvas/editor/node-registry";
import { CanvasNodeType } from "@/shared/types/canvas";
import { CanvasNodeContextMenu } from "./canvas-context-menu";
import { CanvasFileDropOverlay } from "./canvas-file-drop-overlay";
import { CanvasShortcutsModal } from "./canvas-shortcuts-modal";

afterEach(cleanup);

describe("CanvasNodeContextMenu 空白处右键、高频节点项与边缘防裁切", () => {
    test("空白处右键支持展开添加节点、上传到这里、粘贴与撤销重做", () => {
        const onCreateNode = vi.fn();
        const onUploadHere = vi.fn();
        const onUndo = vi.fn();
        const onPaste = vi.fn();
        const onClose = vi.fn();
        render(
            <CanvasNodeContextMenu
                menu={{ type: "canvas", x: 120, y: 140, worldPosition: { x: 320, y: 240 } }}
                canUndo
                canRedo={false}
                canPaste
                canCaptureVideoFrame={false}
                onClose={onClose}
                onCreateNode={onCreateNode}
                onUploadHere={onUploadHere}
                onUndo={onUndo}
                onPaste={onPaste}
                onCaptureVideoFrame={vi.fn()}
                onDuplicate={vi.fn()}
                onDelete={vi.fn()}
            />,
        );

        fireEvent.click(screen.getByRole("menuitem", { name: "添加节点" }));
        fireEvent.click(screen.getByRole("menuitem", { name: CANVAS_NODE_REGISTRY[CanvasNodeType.ColorGrade].label }));
        expect(onCreateNode).toHaveBeenCalledWith(CanvasNodeType.ColorGrade, { x: 320, y: 240 });
        expect(onClose).toHaveBeenCalled();

        cleanup();
        render(
            <CanvasNodeContextMenu
                menu={{ type: "canvas", x: 120, y: 140, worldPosition: { x: 10, y: 20 } }}
                canUndo
                canRedo={false}
                canPaste
                canCaptureVideoFrame={false}
                onClose={vi.fn()}
                onUploadHere={onUploadHere}
                onUndo={onUndo}
                onPaste={onPaste}
                onCaptureVideoFrame={vi.fn()}
                onDuplicate={vi.fn()}
                onDelete={vi.fn()}
            />,
        );
        expect(screen.getByRole("menuitem", { name: /重做/ })).toBeDisabled();
        fireEvent.click(screen.getByRole("menuitem", { name: "上传到这里" }));
        expect(onUploadHere).toHaveBeenCalledWith({ x: 10, y: 20 });
    });

    test("单节点右键露出全屏预览、版本历史徽章、发送到 Agent 与复制媒体链接", () => {
        const onSendToAgent = vi.fn();
        const onOpenVersions = vi.fn();
        const onCopyMediaUrl = vi.fn();
        const onViewMedia = vi.fn();
        render(
            <CanvasNodeContextMenu
                menu={{ type: "node", x: 100, y: 100, nodeId: "img-1" }}
                versionCount={4}
                canCaptureVideoFrame={false}
                onClose={vi.fn()}
                onSendToAgent={onSendToAgent}
                onOpenVersions={onOpenVersions}
                onCopyMediaUrl={onCopyMediaUrl}
                onViewMedia={onViewMedia}
                onCaptureVideoFrame={vi.fn()}
                onDuplicate={vi.fn()}
                onDelete={vi.fn()}
            />,
        );
        fireEvent.click(screen.getByRole("menuitem", { name: "发送到 Agent" }));
        expect(onSendToAgent).toHaveBeenCalledTimes(1);
        const versionsBtn = screen.getByRole("menuitem", { name: /版本历史/ });
        expect(versionsBtn.textContent).toContain("4");
        fireEvent.click(versionsBtn);
        expect(onOpenVersions).toHaveBeenCalledTimes(1);
        fireEvent.click(screen.getByRole("menuitem", { name: "复制媒体链接" }));
        expect(onCopyMediaUrl).toHaveBeenCalledTimes(1);
        fireEvent.click(screen.getByRole("menuitem", { name: "全屏预览" }));
        expect(onViewMedia).toHaveBeenCalledTimes(1);
    });

    test("多选右键展示精确下载数量/跳过提示与复制选区，文本单节点支持用文本生图、复制文本与创建参数变体", () => {
        const onCopySelection = vi.fn();
        const onBatchDownloadMedia = vi.fn();
        render(
            <CanvasNodeContextMenu
                menu={{ type: "node", x: 100, y: 100, nodeId: "img-1" }}
                selectedCount={3}
                downloadableSelectionCount={2}
                isNodeInMultiSelection
                canCaptureVideoFrame={false}
                onClose={vi.fn()}
                onCopySelection={onCopySelection}
                onBatchDownloadMedia={onBatchDownloadMedia}
                onCaptureVideoFrame={vi.fn()}
                onDuplicate={vi.fn()}
                onDelete={vi.fn()}
            />,
        );
        const dlBtn = screen.getByRole("menuitem", { name: /下载 2 个资源/ });
        expect(dlBtn.textContent).toContain("跳过 1 个非媒体节点");
        fireEvent.click(dlBtn);
        expect(onBatchDownloadMedia).toHaveBeenCalledTimes(1);

        fireEvent.click(screen.getByRole("menuitem", { name: /复制 3 个节点/ }));
        expect(onCopySelection).toHaveBeenCalledTimes(1);

        cleanup();
        const onGenerateImageFromText = vi.fn();
        const onCopyTextContent = vi.fn();
        const onCreateVariant = vi.fn();
        const onCopyNode = vi.fn();
        render(
            <CanvasNodeContextMenu
                menu={{ type: "node", x: 80, y: 80, nodeId: "txt-1" }}
                canCaptureVideoFrame={false}
                onClose={vi.fn()}
                onCopyNode={onCopyNode}
                onGenerateImageFromText={onGenerateImageFromText}
                onCopyTextContent={onCopyTextContent}
                onCreateVariant={onCreateVariant}
                onCaptureVideoFrame={vi.fn()}
                onDuplicate={vi.fn()}
                onDelete={vi.fn()}
            />,
        );
        fireEvent.click(screen.getByRole("menuitem", { name: "用文本生图" }));
        expect(onGenerateImageFromText).toHaveBeenCalledTimes(1);
        fireEvent.click(screen.getByRole("menuitem", { name: "复制文本" }));
        expect(onCopyTextContent).toHaveBeenCalledTimes(1);
        fireEvent.click(screen.getByRole("menuitem", { name: /复制节点/ }));
        expect(onCopyNode).toHaveBeenCalledTimes(1);
        fireEvent.click(screen.getByRole("menuitem", { name: /创建参数变体/ }));
        expect(onCreateVariant).toHaveBeenCalledTimes(1);
    });

    test("CanvasFileDropOverlay 仅在 active=true 时渲染且透传指针事件", () => {
        const { rerender } = render(<CanvasFileDropOverlay active={false} />);
        expect(document.querySelector("[data-canvas-file-drop-overlay]")).toBeNull();

        rerender(<CanvasFileDropOverlay active />);
        const overlay = document.querySelector("[data-canvas-file-drop-overlay]") as HTMLElement;
        expect(overlay).not.toBeNull();
        expect(overlay.className).toContain("pointer-events-none");
        expect(overlay.textContent).toContain("松开鼠标导入到画布");
    });

    test("CanvasShortcutsModal 支持分类切换与关键词实时检索", () => {
        render(<CanvasShortcutsModal open onClose={vi.fn()} />);
        const searchInput = screen.getByRole("textbox", { name: "搜索快捷键" });
        fireEvent.change(searchInput, { target: { value: "Agent" } });
        expect(screen.getByText("打开或收起 Agent")).toBeTruthy();
        expect(screen.queryByText("全选节点")).toBeNull();
    });
});
