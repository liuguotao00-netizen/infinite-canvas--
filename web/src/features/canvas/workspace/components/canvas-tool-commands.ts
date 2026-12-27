import type { CommandAvailability, CommandDefinition, ToolPresentation, ToolbarLayout } from "@/features/canvas/editor/tool-registry";

/** 节点悬浮工具栏/右键菜单共享的命令元数据：定义、展示、布局与统一可用性分离。 */
type NodeToolCommandSpec = {
    definition: CommandDefinition;
    presentation: ToolPresentation;
    layout: ToolbarLayout;
};

const NODE_COMMAND_SPECS: Record<string, NodeToolCommandSpec> = {
    info: { definition: { id: "node.info", title: "查看节点信息", category: "view" }, presentation: { label: "信息", priority: 90 }, layout: { group: "inspect", order: 10 } },
    saveAsset: { definition: { id: "node.saveAsset", title: "加入我的素材", category: "view" }, presentation: { label: "存素材", priority: 80 }, layout: { group: "asset", order: 10 } },
    download: { definition: { id: "node.download", title: "下载", category: "view" }, presentation: { label: "下载", priority: 85 }, layout: { group: "asset", order: 20 } },
    preview: { definition: { id: "node.preview", title: "全屏预览", category: "view" }, presentation: { label: "预览", priority: 30 }, layout: { group: "view", order: 10 } },
    lock: { definition: { id: "node.lock", title: "锁定/解锁节点", category: "edit" }, presentation: { label: "锁定", priority: 50 }, layout: { group: "mutate", order: 10 } },
    delete: { definition: { id: "node.delete", title: "移除节点", category: "edit", shortcut: "Delete" }, presentation: { label: "删除", priority: 60 }, layout: { group: "mutate", order: 20 } },
    retry: { definition: { id: "node.retry", title: "重新生成", category: "create" }, presentation: { label: "重试", priority: 10 }, layout: { group: "generate", order: 10 } },
    failures: { definition: { id: "node.failures", title: "查看失败项", category: "view" }, presentation: { label: "失败", priority: 5 }, layout: { group: "generate", order: 5 } },
    generateImage: { definition: { id: "node.generateImage", title: "用文本生图", category: "create" }, presentation: { label: "生图", priority: 20 }, layout: { group: "generate", order: 20 } },
    config: { definition: { id: "node.config", title: "生成设置", category: "create" }, presentation: { label: "生成设置", priority: 15 }, layout: { group: "generate", order: 15 } },
    editText: { definition: { id: "node.editText", title: "放大编辑文本", category: "edit" }, presentation: { label: "放大编辑", priority: 40 }, layout: { group: "edit", order: 10 } },
    extractAudio: { definition: { id: "node.extractAudio", title: "分离音频", category: "edit" }, presentation: { label: "分离音频", priority: 40 }, layout: { group: "media", order: 10 } },
    separateAudio: { definition: { id: "node.separateAudio", title: "人声/伴奏分离", category: "edit" }, presentation: { label: "人声/伴奏", priority: 40 }, layout: { group: "media", order: 20 } },
    trimAudio: { definition: { id: "node.trimAudio", title: "截取音频", category: "edit" }, presentation: { label: "截取", priority: 40 }, layout: { group: "media", order: 30 } },
    reversePrompt: { definition: { id: "node.reversePrompt", title: "反推提示词", category: "create" }, presentation: { label: "反推提示词", priority: 30 }, layout: { group: "image", order: 10 } },
    replace: { definition: { id: "node.replace", title: "替换图片", category: "edit" }, presentation: { label: "替换图片", priority: 30 }, layout: { group: "image", order: 20 } },
    maskEdit: { definition: { id: "node.maskEdit", title: "局部编辑", category: "edit" }, presentation: { label: "局部编辑", priority: 35 }, layout: { group: "image", order: 30 } },
    textEdit: { definition: { id: "node.textEdit", title: "文字编辑", category: "edit" }, presentation: { label: "文字编辑", priority: 35 }, layout: { group: "image", order: 40 } },
    layerDecomposition: { definition: { id: "node.layerDecomposition", title: "分解图层", category: "create" }, presentation: { label: "分解图层", priority: 35 }, layout: { group: "image", order: 50 } },
    upscale: { definition: { id: "node.upscale", title: "放大图片", category: "edit" }, presentation: { label: "放大", priority: 40 }, layout: { group: "image", order: 60 } },
    angle: { definition: { id: "node.angle", title: "多角度", category: "create" }, presentation: { label: "多角度", priority: 40 }, layout: { group: "image", order: 70 } },
    crop: { definition: { id: "node.crop", title: "裁剪", category: "edit" }, presentation: { label: "裁剪", priority: 45 }, layout: { group: "image-tools", order: 10 } },
    resize: { definition: { id: "node.resize", title: "锁定/自由比例", category: "edit" }, presentation: { label: "比例", priority: 45 }, layout: { group: "image-tools", order: 20 } },
    split: { definition: { id: "node.split", title: "切图", category: "edit" }, presentation: { label: "切图", priority: 45 }, layout: { group: "image-tools", order: 30 } },
    view: { definition: { id: "node.view", title: "查看大图", category: "view" }, presentation: { label: "查看大图", priority: 45 }, layout: { group: "image-tools", order: 40 } },
    rotateClockwise: { definition: { id: "node.rotateClockwise", title: "向右转 90°", category: "edit" }, presentation: { label: "向右转", priority: 45 }, layout: { group: "image-tools", order: 50 } },
    rotateCounterclockwise: { definition: { id: "node.rotateCounterclockwise", title: "向左转 90°", category: "edit" }, presentation: { label: "向左转", priority: 45 }, layout: { group: "image-tools", order: 60 } },
    restoreImageOrientation: { definition: { id: "node.restoreImageOrientation", title: "恢复原始方向", category: "edit" }, presentation: { label: "恢复方向", priority: 45 }, layout: { group: "image-tools", order: 70 } },
    frames: { definition: { id: "node.video.frames", title: "提取画面", category: "edit" }, presentation: { label: "提取画面", priority: 40 }, layout: { group: "video", order: 10 } },
    captureFirstFrame: { definition: { id: "node.video.captureFirstFrame", title: "截取首帧", category: "create" }, presentation: { label: "截取首帧", priority: 35 }, layout: { group: "video", order: 4 } },
    captureLastFrame: { definition: { id: "node.video.captureLastFrame", title: "截取尾帧", category: "create" }, presentation: { label: "截取尾帧", priority: 35 }, layout: { group: "video", order: 5 } },
    captureCurrentFrame: { definition: { id: "node.video.captureCurrentFrame", title: "截取当前帧", category: "create" }, presentation: { label: "截取当前帧", priority: 35 }, layout: { group: "video", order: 6 } },
    openTextEditor: { definition: { id: "node.openTextEditor", title: "放大编辑文本", category: "edit" }, presentation: { label: "放大编辑", priority: 40 }, layout: { group: "edit", order: 10 } },
    regionEdit: { definition: { id: "node.regionEdit", title: "区域编辑", category: "edit" }, presentation: { label: "区域编辑", priority: 36 }, layout: { group: "image", order: 25 } },
    segment: { definition: { id: "node.video.segment", title: "参考片段", category: "edit" }, presentation: { label: "参考片段", priority: 40 }, layout: { group: "video", order: 20 } },
    enhance: { definition: { id: "node.video.enhance", title: "画质增强", category: "create" }, presentation: { label: "画质增强", priority: 40 }, layout: { group: "video", order: 30 } },
    depth: { definition: { id: "node.video.depth", title: "相对深度", category: "create" }, presentation: { label: "相对深度", priority: 40 }, layout: { group: "video", order: 40 } },
    subtitles: { definition: { id: "node.video.subtitles", title: "下载字幕", category: "view" }, presentation: { label: "字幕", priority: 40 }, layout: { group: "video", order: 50 } },
    extractFrames: { definition: { id: "node.video.frames", title: "提取画面", category: "edit" }, presentation: { label: "提取画面", priority: 40 }, layout: { group: "video", order: 10 } },
    trimVideo: { definition: { id: "node.video.segment", title: "参考片段", category: "edit" }, presentation: { label: "参考片段", priority: 40 }, layout: { group: "video", order: 20 } },
    enhanceVideo: { definition: { id: "node.video.enhance", title: "画质增强", category: "create" }, presentation: { label: "画质增强", priority: 40 }, layout: { group: "video", order: 30 } },
    depthVideo: { definition: { id: "node.video.depth", title: "相对深度", category: "create" }, presentation: { label: "相对深度", priority: 40 }, layout: { group: "video", order: 40 } },
    downloadSubtitles: { definition: { id: "node.video.subtitles", title: "下载字幕", category: "view" }, presentation: { label: "字幕", priority: 40 }, layout: { group: "video", order: 50 } },
    uploadImage: { definition: { id: "node.uploadImage", title: "上传图片", category: "edit" }, presentation: { label: "上传图片", priority: 30 }, layout: { group: "upload", order: 10 } },
    uploadVideo: { definition: { id: "node.uploadVideo", title: "上传/替换视频", category: "edit" }, presentation: { label: "上传视频", priority: 30 }, layout: { group: "upload", order: 20 } },
    uploadAudio: { definition: { id: "node.uploadAudio", title: "上传/替换音频", category: "edit" }, presentation: { label: "上传音频", priority: 30 }, layout: { group: "upload", order: 30 } },
    decomposeLayers: { definition: { id: "node.layerDecomposition", title: "分解图层", category: "create" }, presentation: { label: "分解图层", priority: 35 }, layout: { group: "image", order: 50 } },
};

/** 读取命令定义/展示/布局；未知 id 使用回退文案生成稳定元数据，不阻断现有入口。 */
export function nodeToolCommand(id: string, fallbackLabel: string, fallbackTitle?: string): NodeToolCommandSpec {
    const known = NODE_COMMAND_SPECS[id];
    if (known) return { definition: { ...known.definition }, presentation: { ...known.presentation }, layout: { ...known.layout } };
    return {
        definition: { id: `node.${id}`, title: fallbackTitle || fallbackLabel, category: "edit" },
        presentation: { label: fallbackLabel, priority: 50, ...(fallbackTitle ? { tooltip: fallbackTitle } : {}) },
        layout: { group: "more", order: 100 },
    };
}

/** 统一可用性：原因存在时禁用执行，但允许在入口打开说明（canOpen）区分“缺模型/缺数据”。 */
export function nodeToolAvailability(input: { disabledReason?: string; canOpen?: boolean; visible?: boolean }): CommandAvailability {
    const reason = (input.disabledReason || "").trim();
    return {
        visible: input.visible ?? true,
        canOpen: input.canOpen ?? Boolean(reason),
        canExecute: !reason,
        disabledReason: reason,
    };
}
