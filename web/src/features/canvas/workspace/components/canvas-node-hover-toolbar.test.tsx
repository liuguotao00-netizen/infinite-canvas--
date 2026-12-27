import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasNodeHoverToolbar } from "./canvas-node-hover-toolbar";

function node(type: CanvasNodeType, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return { id: type, type, title: type, position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

function renderToolbar(target: CanvasNodeData, nodes: CanvasNodeData[] = [target], extra: Partial<Parameters<typeof CanvasNodeHoverToolbar>[0]> = {}) {
    const noop = vi.fn();
    const onToggleDialog = vi.fn();
    const onViewImage = vi.fn();
    const onSeparateAudio = vi.fn();
    const rendered = render(
        <CanvasNodeHoverToolbar
            node={target}
            nodes={nodes}
            viewport={{ x: 0, y: 0, k: 1 }}
            onKeep={noop}
            onLeave={noop}
            onInfo={noop}
            onToggleDialog={onToggleDialog}
            onOpenTextEditor={noop}
            onGenerateImage={noop}
            onUpload={noop}
            onExtractAudio={noop}
            onTrimAudio={noop}
            onSeparateAudio={onSeparateAudio}
            onDownload={noop}
            onSaveAsset={noop}
            onMaskEdit={noop}
            onTextEdit={noop}
            onLayerDecomposition={noop}
            onCrop={noop}
            onSplit={noop}
            onUpscale={noop}
            onAngle={noop}
            onViewImage={onViewImage}
            onReversePrompt={noop}
            onRotateImage={noop}
            onRetry={noop}
            onToggleFreeResize={noop}
            onToggleLock={noop}
            onDelete={noop}
            enabled
            {...extra}
        />,
    );
    return { onToggleDialog, onViewImage, onSeparateAudio, unmount: rendered.unmount };
}

test("可编辑文本节点主工具条显示文本生成；锁定后置灰", () => {
    const text = node(CanvasNodeType.Text, { content: "正文" });
    const { onToggleDialog } = renderToolbar(text);
    const button = screen.getByRole("button", { name: "调用文本模型生成内容" });
    expect(button.textContent).toContain("文本生成");
    fireEvent.click(button);
    expect(onToggleDialog).toHaveBeenCalledWith(text);
});

test("锁定文本主工具条仍显示文本生成但禁用；纯 previewContent 图片提供预览工具入口", () => {
    const lockedText = node(CanvasNodeType.Text, { content: "正文", locked: true });
    const { unmount } = render(
        <CanvasNodeHoverToolbar
            node={lockedText}
            nodes={[lockedText]}
            viewport={{ x: 0, y: 0, k: 1 }}
            onKeep={vi.fn()}
            onLeave={vi.fn()}
            onInfo={vi.fn()}
            onToggleDialog={vi.fn()}
            onOpenTextEditor={vi.fn()}
            onGenerateImage={vi.fn()}
            onUpload={vi.fn()}
            onExtractAudio={vi.fn()}
            onTrimAudio={vi.fn()}
            onSeparateAudio={vi.fn()}
            onDownload={vi.fn()}
            onSaveAsset={vi.fn()}
            onMaskEdit={vi.fn()}
            onTextEdit={vi.fn()}
            onLayerDecomposition={vi.fn()}
            onCrop={vi.fn()}
            onSplit={vi.fn()}
            onUpscale={vi.fn()}
            onAngle={vi.fn()}
            onViewImage={vi.fn()}
            onReversePrompt={vi.fn()}
            onRotateImage={vi.fn()}
            onRetry={vi.fn()}
            onToggleFreeResize={vi.fn()}
            onToggleLock={vi.fn()}
            onDelete={vi.fn()}
        />,
    );
    expect(screen.getByRole("button", { name: "调用文本模型生成内容" })).toBeDisabled();
    unmount();
    const previewOnly = node(CanvasNodeType.Image, { previewContent: "https://cdn.example/p.jpg" });
    renderToolbar(previewOnly);
    expect(screen.getByRole("button", { name: "工具" })).toBeTruthy();
});

test("空图片不显示工具入口，Config 在主工具条显示生成配置", () => {
    const emptyImage = node(CanvasNodeType.Image, {});
    const first = renderToolbar(emptyImage);
    expect(screen.queryByRole("button", { name: "工具" })).toBeNull();
    expect(first.onViewImage).not.toHaveBeenCalled();
    first.unmount();
    const config = node(CanvasNodeType.Config, { generationMode: "image" });
    renderToolbar(config);
    expect(screen.getByRole("button", { name: "生成配置" }).textContent).toContain("生成配置");
});

test("空音频/空图/空视频：上传在主工具条，不在 ⋯ 素材里重复", () => {
    const emptyAudio = node(CanvasNodeType.Audio);
    const onUpload = vi.fn();
    let ctx = renderToolbar(emptyAudio, [emptyAudio], { onUpload });
    expect(screen.getByRole("button", { name: "上传音频" })).toBeTruthy();
    ctx.unmount();
    const audioWithSource = node(CanvasNodeType.Audio, { content: "a.mp3" });
    ctx = renderToolbar(audioWithSource, [audioWithSource], { onUpload });
    expect(screen.queryByRole("button", { name: "上传音频" })).toBeNull();
    ctx.unmount();

    const emptyImage = node(CanvasNodeType.Image, {});
    ctx = renderToolbar(emptyImage, [emptyImage], { onUpload });
    expect(screen.getByRole("button", { name: "上传图片" })).toBeTruthy();
    ctx.unmount();
    const emptyVideo = node(CanvasNodeType.Video, {});
    ctx = renderToolbar(emptyVideo, [emptyVideo], { onUpload });
    expect(screen.getByRole("button", { name: "上传视频" })).toBeTruthy();
    ctx.unmount();
});

test("音频节点悬停提供人声/伴奏分离入口，点击回调目标节点；锁定后不显示", () => {
    const audio = node(CanvasNodeType.Audio, { storageKey: "resource:audio-1" });
    const { onSeparateAudio, unmount } = renderToolbar(audio);
    const button = screen.getByRole("button", { name: "在本机分离人声和伴奏，保留原音频" });
    expect(button.textContent).toContain("人声 / 伴奏");
    fireEvent.click(button);
    expect(onSeparateAudio).toHaveBeenCalledWith(audio);
    unmount();
    const locked = node(CanvasNodeType.Audio, { storageKey: "resource:audio-2", locked: true });
    renderToolbar(locked);
    expect(screen.getByRole("button", { name: "在本机分离人声和伴奏，保留原音频" })).toBeDisabled();
});

test("图片节点悬停提供文字编辑与图层分解入口，能力或状态原因禁用入口", () => {
    const image = node(CanvasNodeType.Image, { storageKey: "resource:img", content: "https://cdn.example/a.png" });
    const onTextEdit = vi.fn();
    const onLayerDecomposition = vi.fn();
    renderToolbar(image, [image], { onTextEdit, onLayerDecomposition });
    const textEdit = screen.getByRole("button", { name: "识别图片文字并修改" });
    expect(textEdit.textContent).toContain("文字编辑");
    fireEvent.click(textEdit);
    expect(onTextEdit).toHaveBeenCalledWith(image);
    const layers = screen.getByRole("button", { name: "AI 拆分图片图层" });
    expect(layers.textContent).toContain("分解图层");
    fireEvent.click(layers);
    expect(onLayerDecomposition).toHaveBeenCalledWith(image);
    cleanup();

    renderToolbar(image, [image], {
        onTextEdit,
        onLayerDecomposition,
        imageToolReasons: { textEdit: "所选文字模型未配置识图能力", layerDecomposition: "未配置支持图层拆分的图片模型" },
    });
    const disabledText = screen.getByRole("button", { name: "识别图片文字并修改" });
    expect(disabledText).toBeDisabled();
    expect(disabledText).toHaveAttribute("title", "所选文字模型未配置识图能力");
    const disabledLayers = screen.getByRole("button", { name: "AI 拆分图片图层" });
    expect(disabledLayers).toBeDisabled();
    expect(disabledLayers).toHaveAttribute("title", "未配置支持图层拆分的图片模型");
    fireEvent.click(disabledText);
    expect(onTextEdit).toHaveBeenCalledTimes(1);
    cleanup();

    const locked = node(CanvasNodeType.Image, { storageKey: "resource:img", locked: true });
    renderToolbar(locked, [locked], { onTextEdit, onLayerDecomposition });
    expect(screen.getByRole("button", { name: "识别图片文字并修改" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "工具" })).toBeTruthy();
});

test("视频节点悬停提供截帧/片段/增强/深度/字幕入口，禁用时显示能力或锁定原因", () => {
    const video = node(CanvasNodeType.Video, { storageKey: "resource:v1", content: "https://cdn.example/v.mp4", durationMs: 5000 });
    const onExtractVideoFrames = vi.fn();
    const { unmount } = renderToolbar(video, [video], {
        onExtractVideoFrames,
        onTrimVideoSegment: vi.fn(),
        onEnhanceVideo: vi.fn(),
        onDepthVideo: vi.fn(),
        onDownloadSubtitles: vi.fn(),
        videoToolReasons: { enhance: "管理员尚未配置可用的画质增强模型", subtitles: "当前视频没有字幕数据" },
    });
    const extract = screen.getByRole("button", { name: "提取一个或多个视频画面" });
    fireEvent.click(extract);
    expect(onExtractVideoFrames).toHaveBeenCalledWith(video);
    const enhance = screen.getByRole("button", { name: "管理员尚未配置可用的画质增强模型" });
    expect(enhance).toBeDisabled();
    expect(enhance.getAttribute("title")).toBe("管理员尚未配置可用的画质增强模型");
    expect(screen.queryByRole("button", { name: "字幕" })).toBeNull();
    unmount();

    const locked = node(CanvasNodeType.Video, { storageKey: "resource:v2", content: "https://cdn.example/v.mp4", locked: true });
    renderToolbar(locked, [locked], {
        onExtractVideoFrames,
        videoToolReasons: { frames: "节点已锁定，请先解锁", subtitles: "当前视频没有字幕数据" },
    });
    const lockedExtract = screen.getByRole("button", { name: "节点已锁定，请先解锁" });
    expect(lockedExtract).toBeDisabled();
    fireEvent.click(lockedExtract);
    expect(onExtractVideoFrames).toHaveBeenCalledTimes(1);
    cleanup();

    renderToolbar(video, [video], {
        onExtractVideoFrames: vi.fn(),
        videoToolReasons: { frames: "管理员尚未配置可用的画质增强模型" },
    });
    const toolbar = document.querySelector("[data-canvas-node-toolbar]");
    expect(toolbar).toHaveAttribute("data-toolbar-level", "0");
    const frameButton = document.querySelector<HTMLButtonElement>('[data-hover-toolbar-item="extractFrames"]');
    expect(frameButton).toHaveAttribute("data-command-id", "node.video.frames");
    expect(frameButton).toHaveAttribute("data-command-group", "video");
    expect(frameButton).toHaveAttribute("data-command-available", "false");
    expect(frameButton?.disabled).toBe(true);
    cleanup();

    const image = node(CanvasNodeType.Image, { storageKey: "resource:img-hover", content: "https://cdn.example/a.png" });
    renderToolbar(image, [image]);
    const toolsBtn = document.querySelector('[data-hover-toolbar-item="tools"]');
    expect(toolsBtn).toHaveAttribute("title", expect.stringContaining("裁剪"));
    expect(toolsBtn?.getAttribute("title")).not.toContain("超分");
    // 仅存在唯一三点菜单按钮，不并排出现两个三点按钮
    expect(screen.getAllByRole("button", { name: "节点更多操作" })).toHaveLength(1);
    cleanup();

    const lockedImage = node(CanvasNodeType.Image, { storageKey: "resource:img-locked", content: "https://cdn.example/a.png", locked: true });
    renderToolbar(lockedImage, [lockedImage]);
    fireEvent.click(screen.getByRole("button", { name: "节点更多操作" }));
    expect(screen.getByRole("button", { name: "移除节点" })).toBeDisabled();
});
