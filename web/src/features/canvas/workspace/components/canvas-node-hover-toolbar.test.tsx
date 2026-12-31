import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    buildHoverToolbarCacheKey,
    CanvasNodeHoverToolbar,
    resolveHoverToolbarEffectiveBudget,
    resolveHoverToolbarOverflow,
    resolveToolbarToolPriority,
} from "./canvas-node-hover-toolbar";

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
            onRegionEdit={noop}
            onTextEdit={noop}
            onAnnotation={noop}
            onAnnotationEdit={noop}
            onLayerDecomposition={noop}
            onCrop={noop}
            onSplit={noop}
            onUpscale={noop}
            onAngle={noop}
            onLighting={noop}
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
            onRegionEdit={vi.fn()}
            onTextEdit={vi.fn()}
            onAnnotation={vi.fn()}
            onAnnotationEdit={vi.fn()}
            onLayerDecomposition={vi.fn()}
            onCrop={vi.fn()}
            onSplit={vi.fn()}
            onUpscale={vi.fn()}
            onAngle={vi.fn()}
            onLighting={vi.fn()}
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

test("图片节点悬停提供文字编辑，并在「画面调整」分组提供人像/光影/主体（含分解图层）入口", () => {
    const image = node(CanvasNodeType.Image, { storageKey: "resource:img", content: "https://cdn.example/a.png" });
    const onTextEdit = vi.fn();
    const onLayerDecomposition = vi.fn();
    const onEmotion = vi.fn();
    const onPortraitTexture = vi.fn();
    renderToolbar(image, [image], { onTextEdit, onLayerDecomposition, onEmotion, onPortraitTexture });
    const textEdit = screen.getByRole("button", { name: "识别图片文字并修改" });
    expect(textEdit.textContent).toContain("文字编辑");
    fireEvent.click(textEdit);
    expect(onTextEdit).toHaveBeenCalledWith(image);

    // 画面调整分组：人像（表情精调 / 人像质感）、光影（AI 打光）、主体（分解图层）
    fireEvent.click(screen.getByRole("button", { name: "画面调整" }));
    expect(screen.getByText("人像")).toBeTruthy();
    expect(screen.getByText("光影")).toBeTruthy();
    expect(screen.getByText("主体")).toBeTruthy();
    fireEvent.click(screen.getByTitle("AI 拆分图片图层"));
    expect(onLayerDecomposition).toHaveBeenCalledWith(image);
    fireEvent.click(screen.getByRole("button", { name: "画面调整" }));
    fireEvent.click(screen.getByTitle("微调人物面部表情与眼神情绪"));
    expect(onEmotion).toHaveBeenCalledWith(image);
    fireEvent.click(screen.getByRole("button", { name: "画面调整" }));
    fireEvent.click(screen.getByTitle("精细调节人景融合、光影、肤质、纹理与锐度"));
    expect(onPortraitTexture).toHaveBeenCalledWith(image);
    cleanup();

    renderToolbar(image, [image], {
        onTextEdit,
        onLayerDecomposition,
        imageToolReasons: { textEdit: "所选文字模型未配置识图能力", layerDecomposition: "未配置支持图层拆分的图片模型" },
    });
    const disabledText = screen.getByRole("button", { name: "识别图片文字并修改" });
    expect(disabledText).toBeDisabled();
    expect(disabledText).toHaveAttribute("title", "所选文字模型未配置识图能力");
    fireEvent.click(screen.getByRole("button", { name: "画面调整" }));
    const disabledLayers = screen.getByTitle("未配置支持图层拆分的图片模型");
    expect(disabledLayers).toBeDisabled();
    fireEvent.click(disabledText);
    expect(onTextEdit).toHaveBeenCalledTimes(1);
    cleanup();

    const locked = node(CanvasNodeType.Image, { storageKey: "resource:img", locked: true });
    renderToolbar(locked, [locked], { onTextEdit, onLayerDecomposition });
    expect(screen.getByRole("button", { name: "识别图片文字并修改" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "画面调整" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "镜头" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "工具" })).toBeTruthy();
});

test("图片主工具条平铺区域标注、标注编辑与文字编辑且不再出现局部编辑；工具菜单拆分与标记仅保留标注、切图与查看大图", () => {
    const image = node(CanvasNodeType.Image, { storageKey: "resource:img-region", content: "https://cdn.example/r.png" });
    const onRegionEdit = vi.fn();
    const onAnnotationEdit = vi.fn();
    const onTextEdit = vi.fn();
    const onAnnotation = vi.fn();
    const onSplit = vi.fn();
    const onViewImage = vi.fn();
    renderToolbar(image, [image], { onRegionEdit, onAnnotationEdit, onTextEdit, onAnnotation, onSplit, onViewImage });

    // 主悬浮工具条顺序：区域标注 -> 标注编辑 -> 文字编辑，不再包含旧局部编辑
    const primaryIds = Array.from(document.querySelectorAll<HTMLElement>("[data-hover-toolbar-item]")).map(
        (el) => el.dataset.hoverToolbarItem,
    );
    const regionIdx = primaryIds.indexOf("regionEdit");
    const annotationEditIdx = primaryIds.indexOf("annotationEdit");
    const textEditIdx = primaryIds.indexOf("textEdit");
    expect(regionIdx).toBeGreaterThanOrEqual(0);
    expect(annotationEditIdx).toBe(regionIdx + 1);
    expect(textEditIdx).toBe(annotationEditIdx + 1);
    expect(screen.queryByRole("button", { name: "对图片进行局部修改" })).toBeNull();
    expect(screen.queryByText("局部编辑")).toBeNull();

    const regionButton = screen.getByRole("button", { name: "框选图片多个区域并用 @区域 精准修改" });
    expect(regionButton.textContent).toContain("区域标注");
    fireEvent.click(regionButton);
    expect(onRegionEdit).toHaveBeenCalledWith(image);

    const annotationEditButton = screen.getByRole("button", { name: "用多色涂鸦标记区域并让 AI 按标注改图" });
    expect(annotationEditButton.textContent).toContain("标注编辑");
    fireEvent.click(annotationEditButton);
    expect(onAnnotationEdit).toHaveBeenCalledWith(image);

    const textEditButton = screen.getByRole("button", { name: "识别图片文字并修改" });
    expect(textEditButton.textContent).toContain("文字编辑");
    fireEvent.click(textEditButton);
    expect(onTextEdit).toHaveBeenCalledWith(image);

    // 二级菜单「拆分与标记」仅保留纯本地的标注、切图与查看大图，不再包含标注编辑
    fireEvent.click(screen.getByRole("button", { name: "工具" }));
    const groupHeading = screen.getByText("拆分与标记");
    const groupContainer = groupHeading.parentElement!;
    const groupButtonLabels = Array.from(groupContainer.querySelectorAll("button")).map((btn) => btn.textContent?.trim());
    expect(groupButtonLabels).toEqual(["标注", "切图", "查看大图"]);

    const annotationButton = screen.getByTitle("用多色画笔涂鸦标注并保存为新图片节点");
    fireEvent.click(annotationButton);
    expect(onAnnotation).toHaveBeenCalledWith(image);

    fireEvent.click(screen.getByRole("button", { name: "工具" }));
    fireEvent.click(screen.getByTitle("按行列切分图片"));
    expect(onSplit).toHaveBeenCalledWith(image);

    fireEvent.click(screen.getByRole("button", { name: "工具" }));
    fireEvent.click(screen.getByTitle("查看图片详情"));
    expect(onViewImage).toHaveBeenCalledWith(image);
    cleanup();
});

test("空视频节点仅保留上传视频与更多操作，不展示依赖视频源的后处理按钮", () => {
    const emptyVideo = node(CanvasNodeType.Video, {});
    renderToolbar(emptyVideo, [emptyVideo], {
        onExtractVideoFrames: vi.fn(),
        onExtendVideo: vi.fn(),
        onTrimVideoSegment: vi.fn(),
        onExtractVideoAudioSample: vi.fn(),
        onEnhanceVideo: vi.fn(),
        onDepthVideo: vi.fn(),
    });
    expect(screen.getByRole("button", { name: "上传视频" })).toBeInTheDocument();
    for (const id of ["frames", "extend", "segment", "audioSample", "enhance", "depth"]) {
        expect(document.querySelector(`[data-hover-toolbar-item="${id}"]`)).toBeNull();
    }
    cleanup();

    const emptyText = node(CanvasNodeType.Text, { content: "   " });
    renderToolbar(emptyText, [emptyText], { onGenerateAudio: vi.fn() });
    expect(document.querySelector('[data-hover-toolbar-item="editText"]')).not.toBeNull();
    expect(document.querySelector('[data-hover-toolbar-item="generateImage"]')).toBeNull();
    expect(document.querySelector('[data-hover-toolbar-item="generateAudio"]')).toBeNull();
    cleanup();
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
    const frameButton = document.querySelector<HTMLButtonElement>('[data-hover-toolbar-item="frames"]');
    expect(frameButton).toHaveAttribute("data-command-id", "node.video.frames");
    expect(frameButton).toHaveAttribute("data-command-group", "video");
    expect(frameButton).toHaveAttribute("data-command-available", "false");
    expect(frameButton?.disabled).toBe(true);
    cleanup();

    const image = node(CanvasNodeType.Image, { storageKey: "resource:img-hover", content: "https://cdn.example/a.png" });
    renderToolbar(image, [image]);
    const toolsBtn = document.querySelector('[data-hover-toolbar-item="tools"]');
    expect(toolsBtn).toHaveAttribute("title", expect.stringContaining("裁剪"));
    expect(toolsBtn?.getAttribute("title")).not.toContain("比例");
    expect(toolsBtn?.getAttribute("title")).not.toContain("超分");
    // 仅存在唯一三点菜单按钮，不并排出现两个三点按钮；主工具条不再重复渲染 resize
    expect(screen.getAllByRole("button", { name: "节点更多操作" })).toHaveLength(1);
    expect(document.querySelector('[data-hover-toolbar-item="resize"]')).toBeNull();
    fireEvent.click(toolsBtn!);
    expect(document.querySelector(".canvas-node-tools-menu")).toBeNull();
    expect(document.querySelector(".canvas-node-hover-toolbar")).not.toBeNull();
    cleanup();

    const lockedImage = node(CanvasNodeType.Image, { storageKey: "resource:img-locked", content: "https://cdn.example/a.png", locked: true });
    renderToolbar(lockedImage, [lockedImage]);
    fireEvent.click(screen.getByRole("button", { name: "节点更多操作" }));
    expect(screen.getByRole("button", { name: "移除节点" })).toBeDisabled();
});

test("锁定宽高比归口 ⋯ 菜单唯一入口，全景图在主工具条与 ⋯ 菜单均不露出", () => {
    const onToggleFreeResize = vi.fn();
    const image = node(CanvasNodeType.Image, { storageKey: "resource:img-aspect", content: "https://cdn.example/a.png" });
    renderToolbar(image, [image], { onToggleFreeResize });
    expect(document.querySelector('[data-hover-toolbar-item="resize"]')).toBeNull();
    expect(screen.queryByText("锁定比例")).toBeNull();
    expect(screen.queryByText("自由比例")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "节点更多操作" }));
    const aspectBtn = screen.getByRole("button", { name: "锁定宽高比" });
    fireEvent.click(aspectBtn);
    expect(onToggleFreeResize).toHaveBeenCalledWith(image);
    cleanup();

    const panorama = node(CanvasNodeType.Panorama, { storageKey: "resource:pano-aspect", content: "https://cdn.example/p.jpg" });
    renderToolbar(panorama, [panorama], { onToggleFreeResize });
    expect(document.querySelector('[data-hover-toolbar-item="resize"]')).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "节点更多操作" }));
    expect(screen.queryByRole("button", { name: "锁定宽高比" })).toBeNull();
    cleanup();
});

test("悬浮工具条按容器宽度渐进溢出：桌面宽屏全部展开，仅在窄容器时逐项收进 ⋯ 菜单", () => {
    expect(resolveToolbarToolPriority("config")).toBe("primary");
    expect(resolveToolbarToolPriority("frames")).toBe("primary");
    expect(resolveToolbarToolPriority("enhance")).toBe("secondary");
    expect(resolveToolbarToolPriority("depth")).toBe("secondary");
    expect(resolveToolbarToolPriority("subtitles")).toBe("secondary");
    expect(resolveToolbarToolPriority("annotationEdit")).toBe("secondary");
    expect(resolveToolbarToolPriority("customTool", "overflow")).toBe("overflow");

    // 预算仅受画布容器安全区约束，不再被节点屏幕宽度裁切
    expect(resolveHoverToolbarEffectiveBudget(1200)).toBe(1200);
    expect(resolveHoverToolbarEffectiveBudget(80)).toBe(120);

    const tools = [
        { id: "resize", priority: "primary" as const },
        { id: "annotationEdit", priority: "secondary" as const },
        { id: "textEdit", priority: "secondary" as const },
        { id: "tools", priority: "primary" as const },
        { id: "download", priority: "secondary" as const },
        { id: "preview", priority: "secondary" as const },
        { id: "more", priority: "primary" as const },
    ];
    const widths = { resize: 80, annotationEdit: 80, textEdit: 80, tools: 64, download: 60, preview: 60, more: 32 };
    // 全量展开总宽 = 16 + (80+3)*3 + (64+3) + (60+3)*2 + (32+3) = 493

    // 容器够宽（桌面端）：0 折叠，所有主条工具直接展示
    expect(resolveHoverToolbarOverflow(tools, widths, 900)).toEqual({ collapsedIds: [], layoutLevel: 0 });
    expect(resolveHoverToolbarOverflow(tools, widths, 493)).toEqual({ collapsedIds: [], layoutLevel: 0 });

    // 容器略窄（例如 440px）：只把最右侧装不下的 1 个 secondary（preview）收进 ⋯，其余继续保留在外层
    expect(resolveHoverToolbarOverflow(tools, widths, 440)).toEqual({
        collapsedIds: ["preview"],
        layoutLevel: 1,
    });

    // 临界展开迟滞：已折叠 preview 时，493px 不足 493+16=509px，保持折叠防闪烁；到达 509px 才恢复展开
    expect(resolveHoverToolbarOverflow(tools, widths, 500, new Set(["preview"]))).toEqual({
        collapsedIds: ["preview"],
        layoutLevel: 1,
    });
    expect(resolveHoverToolbarOverflow(tools, widths, 509, new Set(["preview"]))).toEqual({
        collapsedIds: [],
        layoutLevel: 0,
    });

    // 极窄容器（例如 140px）：secondary 全收完仍不够时，才把 primary（resize）也收进 ⋯，仅留 tools 与 ⋯
    expect(resolveHoverToolbarOverflow(tools, widths, 140)).toEqual({
        collapsedIds: ["preview", "download", "textEdit", "annotationEdit", "resize"],
        layoutLevel: 2,
    });

    // 显式 priority: "overflow" 始终收进 ⋯，不计入主条超宽降级
    expect(
        resolveHoverToolbarOverflow(
            [
                { id: "config", priority: "primary" },
                { id: "customTool", priority: "overflow" },
                { id: "more", priority: "primary" },
            ],
            { config: 80, customTool: 90, more: 32 },
            500,
        ),
    ).toEqual({ collapsedIds: ["customTool"], layoutLevel: 0 });

    // 测量缓存签名按节点类型 + 可见工具文案严格隔离，杜绝宽按钮跨节点污染
    const textKey = buildHoverToolbarCacheKey(CanvasNodeType.Text, [
        { id: "config", label: "文本生成", priority: "primary" },
        { id: "more", label: "更多", priority: "primary" },
    ]);
    const imageBatchRetryKey = buildHoverToolbarCacheKey(CanvasNodeType.Image, [
        { id: "retry", label: "仅重试失败项", priority: "primary" },
        { id: "more", label: "更多", priority: "primary" },
    ]);
    const imageSingleRetryKey = buildHoverToolbarCacheKey(CanvasNodeType.Image, [
        { id: "retry", label: "重试", priority: "primary" },
        { id: "more", label: "更多", priority: "primary" },
    ]);
    expect(textKey).not.toBe(imageBatchRetryKey);
    expect(imageBatchRetryKey).not.toBe(imageSingleRetryKey);
});

test("图片主工具条提供「镜头」下拉菜单，以「视角」分组收敛多角度与全景图，锁定后禁用", () => {
    const image = node(CanvasNodeType.Image, { storageKey: "resource:img-angle", content: "https://cdn.example/a.png" });
    const onAngle = vi.fn();
    const onPanorama = vi.fn();
    renderToolbar(image, [image], { onAngle, onPanorama });

    // 主条不再直接平铺独立「多角度」按钮，而是展示「镜头」Popover 入口
    expect(document.querySelector('[data-hover-toolbar-item="angle"]')).toBeNull();
    const angleMenuBtn = document.querySelector<HTMLButtonElement>('[data-hover-toolbar-item="angleMenu"]');
    expect(angleMenuBtn).not.toBeNull();
    expect(angleMenuBtn?.textContent).toContain("镜头");

    // 打开「镜头」菜单：分组标题为「视角」，内含多角度与全景图，底部说明栏随悬停实时更新
    fireEvent.click(angleMenuBtn!);
    const heading = screen.getByText("视角");
    const groupButtons = Array.from(heading.parentElement!.querySelectorAll("button")).map((btn) => btn.textContent?.trim());
    expect(groupButtons).toEqual(["多角度", "全景图"]);
    const detailBar = document.querySelector("[data-toolbar-menu-detail]");
    expect(detailBar?.textContent).toContain("多角度与全景图视角参考");
    fireEvent.mouseEnter(screen.getByTitle("以当前图片为参考创建全景图节点"));
    expect(detailBar?.textContent).toContain("以当前图片为参考创建全景图节点");

    fireEvent.click(screen.getByTitle("生成多角度视角"));
    expect(onAngle).toHaveBeenCalledWith(image);

    fireEvent.click(angleMenuBtn!);
    fireEvent.click(screen.getByTitle("以当前图片为参考创建全景图节点"));
    expect(onPanorama).toHaveBeenCalledWith(image);
    cleanup();

    // 锁定节点时「视角」内全部禁用
    const locked = node(CanvasNodeType.Image, { storageKey: "resource:img-angle-locked", content: "https://cdn.example/a.png", locked: true });
    renderToolbar(locked, [locked], { onAngle, onPanorama });
    fireEvent.click(document.querySelector<HTMLButtonElement>('[data-hover-toolbar-item="angleMenu"]')!);
    const lockedHeading = screen.getByText("视角");
    const lockedButtons = Array.from(lockedHeading.parentElement!.querySelectorAll("button"));
    expect(lockedButtons).toHaveLength(2);
    for (const btn of lockedButtons) {
        expect(btn).toBeDisabled();
    }
    cleanup();
});

test("工具菜单传入 onQuickSplit 时，点击切图展开快捷宫格拆分浮层，支持 4/9/16/25 宫格、5×5 自定义格子与自由分割线弹窗", () => {
    const image = node(CanvasNodeType.Image, { storageKey: "resource:img-qsplit", content: "https://cdn.example/a.png" });
    const onSplit = vi.fn();
    const onQuickSplit = vi.fn();
    renderToolbar(image, [image], { onSplit, onQuickSplit });

    // 打开「工具」菜单并点击「切图」，在侧边弹出快捷宫格浮层而不直接开大弹窗
    fireEvent.click(screen.getByRole("button", { name: "工具" }));
    fireEvent.click(screen.getByTitle("按行列切分图片"));
    expect(onSplit).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog", { name: "快捷宫格拆图" })).toBeTruthy();

    // 一键点击 9 宫格 (3×3) 秒拆
    fireEvent.click(screen.getByRole("button", { name: "9宫格 (3×3)" }));
    expect(onQuickSplit).toHaveBeenCalledWith(image, { rows: 3, columns: 3 });

    // 再次打开并展开 5×5 自定义选格面板，点击 3 × 2 格子秒拆
    fireEvent.click(screen.getByRole("button", { name: "工具" }));
    fireEvent.click(screen.getByTitle("按行列切分图片"));
    fireEvent.click(screen.getByRole("button", { name: "自定义网格" }));
    fireEvent.click(screen.getByRole("button", { name: "3 × 2" }));
    expect(onQuickSplit).toHaveBeenCalledWith(image, { rows: 2, columns: 3 });

    // 再次打开并点击「自由分割线…」仍可打开原自由拖线切图弹窗
    fireEvent.click(screen.getByRole("button", { name: "工具" }));
    fireEvent.click(screen.getByTitle("按行列切分图片"));
    fireEvent.click(screen.getByRole("button", { name: "自由分割线…" }));
    expect(onSplit).toHaveBeenCalledWith(image);
    cleanup();
});

test("角色卡与商品卡显示专属悬浮工具条与 ⋯ 菜单，并支持图片在 ⋯ 一键转为锚点卡", () => {
    const onEditAnchorCard = vi.fn();
    const onSaveAnchorCardToLibrary = vi.fn();
    const onSyncAnchorCardFromLibrary = vi.fn();
    const onViewImage = vi.fn();

    // 1. 角色卡（有定妆照、未入库）：显示编辑档案、存入卡库、预览，不显示同步最新与生成按钮
    const character = node(CanvasNodeType.Character, {
        characterCard: {
            name: "林岚",
            selectedOutfitId: "o1",
            outfits: [{ id: "o1", label: "默认造型", storageKey: "resource:char-1" }],
        },
    });
    renderToolbar(character, [character], {
        onEditAnchorCard,
        onSaveAnchorCardToLibrary,
        onSyncAnchorCardFromLibrary,
        onViewImage,
    });
    fireEvent.click(screen.getByRole("button", { name: "编辑卡片详细档案" }));
    expect(onEditAnchorCard).toHaveBeenCalledWith(character);
    fireEvent.click(screen.getByRole("button", { name: "将当前卡片存入跨画布卡库" }));
    expect(onSaveAnchorCardToLibrary).toHaveBeenCalledWith(character);
    expect(screen.queryByRole("button", { name: "从卡库拉取最新版本覆盖当前画布快照" })).toBeNull();
    // P0-19：有激活主图的角色卡支持直接全屏预览
    fireEvent.click(screen.getByRole("button", { name: "全屏预览" }));
    expect(onViewImage).toHaveBeenCalledWith(character);
    cleanup();

    // 2. 商品卡（已入库、无图）：显示编辑档案、更新卡库、同步最新，无预览；⋯ 含档案与卡库分组且无保存到素材库
    const product = node(CanvasNodeType.Product, {
        sourceCardId: "card-prod-1",
        sourceCardRevision: 2,
        productCard: {
            name: "便携咖啡机",
            sellingPoints: ["30秒萃取"],
            activeImageIds: [],
            images: [],
        },
    });
    renderToolbar(product, [product], {
        onEditAnchorCard,
        onSaveAnchorCardToLibrary,
        onSyncAnchorCardFromLibrary,
    });
    expect(screen.queryByRole("button", { name: "全屏预览" })).toBeNull();
    const updateBtn = screen.getByRole("button", { name: "将当前卡片更新至跨画布卡库" });
    expect(updateBtn.textContent).toContain("更新卡库");
    const syncBtn = screen.getByRole("button", { name: "从卡库拉取最新版本覆盖当前画布快照" });
    expect(syncBtn.textContent).toContain("同步最新");
    fireEvent.click(syncBtn);
    expect(onSyncAnchorCardFromLibrary).toHaveBeenCalledWith(product);
    fireEvent.click(screen.getByRole("button", { name: "节点更多操作" }));
    expect(screen.getByText("档案与卡库")).toBeTruthy();
    expect(screen.getByRole("button", { name: "同步卡库最新" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "保存到素材库" })).toBeNull();
    cleanup();

    // 3. 锁定商品卡：写操作按钮禁用
    const lockedProduct = node(CanvasNodeType.Product, {
        locked: true,
        sourceCardId: "card-prod-1",
        productCard: {
            name: "便携咖啡机",
            sellingPoints: [],
            activeImageIds: [],
            images: [],
        },
    });
    renderToolbar(lockedProduct, [lockedProduct], {
        onEditAnchorCard,
        onSaveAnchorCardToLibrary,
        onSyncAnchorCardFromLibrary,
    });
    expect(screen.getByRole("button", { name: "编辑卡片详细档案" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "将当前卡片更新至跨画布卡库" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "从卡库拉取最新版本覆盖当前画布快照" })).toBeDisabled();
    cleanup();

    // 4. 普通有图图片节点在 ⋯ 菜单露出「转为角色卡」「转为商品卡」
    const image = node(CanvasNodeType.Image, { storageKey: "resource:img-1", content: "https://cdn.example/p.png" });
    const onConvertImageToCharacterCard = vi.fn();
    const onConvertImageToProductCard = vi.fn();
    renderToolbar(image, [image], {
        onConvertImageToCharacterCard,
        onConvertImageToProductCard,
    });
    fireEvent.click(screen.getByRole("button", { name: "节点更多操作" }));
    fireEvent.click(screen.getByRole("button", { name: "转为角色卡" }));
    expect(onConvertImageToCharacterCard).toHaveBeenCalledWith(image);
    fireEvent.click(screen.getByRole("button", { name: "节点更多操作" }));
    fireEvent.click(screen.getByRole("button", { name: "转为商品卡" }));
    expect(onConvertImageToProductCard).toHaveBeenCalledWith(image);
    cleanup();
});
