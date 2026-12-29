// @vitest-environment jsdom
import { createRef } from "react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { canvasMediaBaseName } from "@/features/canvas/media/domain/media";
import { CanvasMediaRuntimeProvider, type CanvasMediaRuntime } from "./canvas-media-runtime";
import { formatMediaDimensionLabel, MediaBottomInfoOverlay, NodeContent, NodeExternalHeader } from "./canvas-node-content";

afterEach(cleanup);

function makeMediaNode(type: CanvasNodeType = CanvasNodeType.Image, overrides: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return {
        id: `${type}-1798031139481-40iel`,
        type,
        title: `canvas-${type}-1798031139481-40iel.png`,
        width: 320,
        height: 320,
        position: { x: 0, y: 0 },
        metadata: {
            content: "https://example.com/a.png",
            storageKey: "resource:media-1",
            naturalWidth: 1024,
            naturalHeight: 768,
            ...overrides.metadata,
        },
        ...overrides,
    };
}

describe("画布媒体节点底部悬浮信息条与标题编辑", () => {
    test("canvasMediaBaseName 避免重复拼接类型前缀", () => {
        expect(canvasMediaBaseName({ id: "image-1798031139481-40iel", type: CanvasNodeType.Image })).toBe("canvas-image-1798031139481-40iel");
        expect(canvasMediaBaseName({ id: "video-1798031139481-abcde", type: CanvasNodeType.Video })).toBe("canvas-video-1798031139481-abcde");
        expect(canvasMediaBaseName({ id: "canvas-image-123", type: CanvasNodeType.Image })).toBe("canvas-image-123");
        expect(canvasMediaBaseName({ id: "raw-id", type: CanvasNodeType.Image })).toBe("canvas-image-raw-id");
    });

    test("formatMediaDimensionLabel 使用 宽x高 格式", () => {
        expect(formatMediaDimensionLabel(makeMediaNode(), true)).toBe("1024x768");
        expect(formatMediaDimensionLabel(makeMediaNode(), false)).toBeNull();
    });

    test("MediaBottomInfoOverlay 仅显示尺寸与上传状态，不含类型前缀并按可见性切换透明度", () => {
        const node = makeMediaNode(CanvasNodeType.Image);
        const { container, rerender } = render(
            <MediaBottomInfoOverlay node={node} dimensionLabel="1024x768" visible={false} />,
        );
        const overlay = container.querySelector("[data-media-bottom-info-overlay]") as HTMLElement;
        expect(overlay).toBeTruthy();
        expect(overlay.className).toContain("opacity-0");
        expect(overlay.className).toContain("pb-2");
        expect(overlay.textContent).toContain("尺寸：1024x768");
        expect(overlay.textContent).not.toContain("图片");
        expect(overlay.textContent).toContain("已上传");

        rerender(<MediaBottomInfoOverlay node={node} dimensionLabel="1024x768" visible />);
        expect(overlay.className).toContain("opacity-100");
    });

    test("MediaBottomInfoOverlay 为视频与全景图抬高底部间距避开控制栏，上传占位态回归贴底", () => {
        const videoNode = makeMediaNode(CanvasNodeType.Video, { metadata: { content: "https://example.com/a.mp4", storageKey: "resource:v-1", naturalWidth: 1920, naturalHeight: 1080 } });
        const { container, rerender } = render(
            <MediaBottomInfoOverlay node={videoNode} dimensionLabel="1920x1080" visible />,
        );
        const overlay = container.querySelector("[data-media-bottom-info-overlay]") as HTMLElement;
        expect(overlay.className).toContain("pb-11");
        expect(overlay.className).toContain("z-[15]");
        expect(overlay.textContent).toContain("尺寸：1920x1080");
        expect(overlay.textContent).toContain("已上传");

        const panoramaNode = makeMediaNode(CanvasNodeType.Panorama);
        rerender(<MediaBottomInfoOverlay node={panoramaNode} dimensionLabel="2048x1024" visible />);
        expect(overlay.className).toContain("pb-12");
        expect(overlay.textContent).toContain("尺寸：2048x1024");
        expect(overlay.textContent).not.toContain("全景图");

        const uploadingVideoNode = makeMediaNode(CanvasNodeType.Video, { metadata: { fileUpload: "uploading", naturalWidth: 1280, naturalHeight: 720 } });
        rerender(<MediaBottomInfoOverlay node={uploadingVideoNode} dimensionLabel="1280x720" uploadStatusLabel="48%" visible />);
        expect(overlay.className).toContain("pb-2");
        expect(overlay.textContent).toContain("上传中 48%");
    });

    test("MediaBottomInfoOverlay 正确展示上传失败、仅本机与未上传状态", () => {
        const failedNode = makeMediaNode(CanvasNodeType.Image, { metadata: { fileUpload: "error", naturalWidth: 800, naturalHeight: 600 } });
        const { container, rerender } = render(
            <MediaBottomInfoOverlay node={failedNode} dimensionLabel="800x600" uploadStatusLabel="上传失败" visible />,
        );
        const overlay = container.querySelector("[data-media-bottom-info-overlay]") as HTMLElement;
        expect(overlay.textContent).toContain("上传失败");

        const localNode = makeMediaNode(CanvasNodeType.Image, { metadata: { content: "blob:1", storageKey: "idb:1" } });
        rerender(<MediaBottomInfoOverlay node={localNode} dimensionLabel={null} visible />);
        expect(overlay.textContent).not.toContain("尺寸：");
        expect(overlay.textContent).toContain("仅本机");

        const unsavedNode = makeMediaNode(CanvasNodeType.Image, { metadata: { content: "https://example.com/raw.png", storageKey: undefined } });
        rerender(<MediaBottomInfoOverlay node={unsavedNode} dimensionLabel="512x512" visible />);
        expect(overlay.textContent).toContain("尺寸：512x512");
        expect(overlay.textContent).toContain("未上传");
    });

    test("MediaBottomInfoOverlay 在 hideUploadStatus=true（公开分享只读态）隐藏未上传状态，无尺寸时不渲染空遮罩", () => {
        const sharedNode = makeMediaNode(CanvasNodeType.Image, {
            metadata: {
                content: "/api/public/canvas-shares/tok-1/resources/res-1/file",
                storageKey: undefined,
                naturalWidth: 1024,
                naturalHeight: 1024,
            },
        });
        const { container, rerender } = render(
            <MediaBottomInfoOverlay node={sharedNode} dimensionLabel="1024x1024" visible hideUploadStatus />,
        );
        const overlay = container.querySelector("[data-media-bottom-info-overlay]") as HTMLElement;
        expect(overlay).toBeTruthy();
        expect(overlay.textContent).toContain("尺寸：1024x1024");
        expect(overlay.textContent).not.toContain("未上传");
        expect(overlay.textContent).not.toContain("已上传");
        expect(overlay.textContent).not.toContain("仅本机");

        rerender(<MediaBottomInfoOverlay node={sharedNode} dimensionLabel={null} visible hideUploadStatus />);
        expect(container.querySelector("[data-media-bottom-info-overlay]")).toBeNull();
    });

    test("NodeContent 在只读分享态收到 videoDraft 投影时左上角展示只读样片徽标且无升级按钮", () => {
        const sharedDraftVideo = makeMediaNode(CanvasNodeType.Video, {
            metadata: {
                content: "/api/public/canvas-shares/tok-1/resources/vid-draft-1/file",
                storageKey: undefined,
                status: "success",
                videoDraft: true,
                videoDraftStage: "draft_ready",
                naturalWidth: 1280,
                naturalHeight: 720,
            },
        });
        const mediaRuntime = {
            playback: {
                registerExternal: () => () => undefined,
                claimExternal: vi.fn(),
                hasActiveAudio: () => false,
                dispose: vi.fn(),
            },
            waveform: { load: vi.fn(async () => []) },
            persistNodeMetadata: () => false,
        } as unknown as CanvasMediaRuntime;
        const { container } = render(
            <CanvasMediaRuntimeProvider value={mediaRuntime}>
                <NodeContent
                    node={sharedDraftVideo}
                    theme={canvasThemes.dark}
                    scale={1}
                    isSelected={false}
                    isEditingContent={false}
                    isBatchRoot={false}
                    batchCount={0}
                    batchExpanded={false}
                    batchOpening={false}
                    batchRecovering={false}
                    textareaRef={createRef()}
                    mentionReferences={[]}
                    onResize={vi.fn()}
                    onContentChange={vi.fn()}
                    onStopEditing={vi.fn()}
                />
            </CanvasMediaRuntimeProvider>,
        );
        const badge = container.querySelector('[data-video-draft-badge="draft"]');
        expect(badge).not.toBeNull();
        expect(badge?.textContent).toBe("样片");
        expect(container.textContent).not.toContain("生成成片");
        expect(container.textContent).not.toContain("升级成片");
        expect(container.textContent).not.toContain("未上传");
    });

    test("NodeExternalHeader 编辑长标题聚焦时倒序全选并将 scrollLeft 归零，避免前缀被卷出左侧", () => {
        const node = makeMediaNode(CanvasNodeType.Image, { title: "canvas-image-image-1798031139481-40iel.png" });
        const inputRef = createRef<HTMLInputElement>();
        render(
            <NodeExternalHeader
                node={node}
                scale={1}
                active
                editing
                draft={node.title}
                titleInputRef={inputRef}
                theme={canvasThemes.dark}
                onDraftChange={vi.fn()}
                onEdit={vi.fn()}
                onCommit={vi.fn()}
                onCancel={vi.fn()}
            />,
        );
        const input = screen.getByLabelText("节点名称") as HTMLInputElement;
        const selectionSpy = vi.spyOn(input, "setSelectionRange");
        input.scrollLeft = 120;
        fireEvent.focus(input);
        expect(selectionSpy).toHaveBeenCalledWith(0, node.title.length, "backward");
        expect(input.scrollLeft).toBe(0);
    });

    test("NodeContent 上传占位态显式关闭重复行内进度角标", () => {
        const uploadingNode = makeMediaNode(CanvasNodeType.Image, {
            metadata: { fileUpload: "uploading", naturalWidth: 800, naturalHeight: 600 },
        });
        const { container } = render(
            <NodeContent
                node={uploadingNode}
                theme={canvasThemes.dark}
                scale={1}
                isSelected={false}
                isEditingContent={false}
                isBatchRoot={false}
                batchCount={0}
                batchExpanded={false}
                batchOpening={false}
                batchRecovering={false}
                textareaRef={createRef()}
                mentionReferences={[]}
                onResize={vi.fn()}
                onContentChange={vi.fn()}
                onStopEditing={vi.fn()}
            />,
        );
        expect(container.querySelector(".canvas-file-upload")).not.toBeNull();
        expect(container.querySelector(".canvas-file-upload-chip")).toBeNull();
    });
});
