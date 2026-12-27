/**
 * 节点浮动工具条 / ⋯ 菜单（仅本仓库已有能力，对齐影策重叠部分）。
 *
 * | 节点        | 主工具条（有源/典型）                    | ⋯ 菜单要点 |
 * |-------------|----------------------------------------|------------|
 * | Image       | 编辑类、工具、下载、预览、重试           | 无源时主条「上传」；有源时 ⋯「替换」 |
 * | Panorama    | 同图（无替换/旋转/宽高比锁）             | 无替换图、无锁定宽高比 |
 * | Video       | 截帧/片段/增强/深度、分离音频、下载、预览 | 无源主条上传；有源 ⋯ 替换、字幕等 |
 * | Audio       | 无源主条上传；有源人声/截取/下载         | 有源 ⋯ 替换；无生成设置/存素材 |
 * | Text        | 放大编辑、生图、文本生成                 | 生成设置不在 ⋯；可存素材/复制正文 |
 * | Config      | 生成配置                               | 生成配置不在 ⋯ |
 * | Director    | 无媒体条                               | 节点管理 + 移除 |
 * | Group       | 无媒体条                               | 节点管理 + 移除 |
 * | Text(角色)  | 无编辑/生图                            | 节点信息为主 |
 */
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { isCanvasImageNodeType, isPanoramaNodeType } from "../utils/canvas-panorama";
import { nodeMediaTools } from "@/features/canvas/editor/media-tools";

function isEditableCanvasText(node: CanvasNodeData) {
    return node.type === CanvasNodeType.Text && node.metadata?.workflowKind !== "character";
}

/** 文本 / Config：生成入口在主工具条 */
export function generationEntryOnPrimaryToolbar(node: CanvasNodeData) {
    return isEditableCanvasText(node) || node.type === CanvasNodeType.Config;
}

/** 图 / 全景 / 视频：生成设置在 ⋯「生成信息」（影策不放音频） */
export function generationEntryInMoreMenu(node: CanvasNodeData) {
    if (generationEntryOnPrimaryToolbar(node)) return false;
    if (node.type === CanvasNodeType.Audio || node.type === CanvasNodeType.Director || node.type === CanvasNodeType.Group) {
        return false;
    }
    if (node.type === CanvasNodeType.Video) return true;
    return isCanvasImageNodeType(node.type);
}

/** 主条「文本生成 / 生成配置」——图/视/音的生成设置在 ⋯ */
export function shouldShowGenerationToolbarButton(node: CanvasNodeData) {
    return generationEntryOnPrimaryToolbar(node) || isEditableCanvasText(node);
}

export function moreMenuAspectLock(node: CanvasNodeData) {
    return isCanvasImageNodeType(node.type) && !isPanoramaNodeType(node.type);
}

export function moreMenuReplaceImage(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    return isCanvasImageNodeType(node.type) && !isPanoramaNodeType(node.type) && hasSource;
}

/** 影策：无媒体源时「上传」在主工具条；有源时「替换」在 ⋯ */
export function mediaUploadOnPrimaryToolbar(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    if (node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio) {
        return !hasSource;
    }
    if (isCanvasImageNodeType(node.type) && !isPanoramaNodeType(node.type)) {
        return !hasSource;
    }
    return false;
}

export function mediaReplaceInMoreMenu(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    if (!hasSource) return false;
    if (node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio) return true;
    return moreMenuReplaceImage(node);
}

export function moreMenuReversePrompt(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    return isCanvasImageNodeType(node.type) && hasSource && !isPanoramaNodeType(node.type);
}

/** 与影策 saveAsset 一致：图 / 视频 / 可编辑文本；不含音频节点 */
export function moreMenuSaveToAsset(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    if (isEditableCanvasText(node)) return true;
    if (node.type === CanvasNodeType.Video) return hasSource;
    if (isCanvasImageNodeType(node.type)) return hasSource;
    return false;
}

export function primaryToolbarPreview(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    if (node.type === CanvasNodeType.Video && hasSource) return true;
    if (isCanvasImageNodeType(node.type) && hasSource) return true;
    return false;
}

export function primaryToolbarDownload(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    return (
        (isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio) &&
        hasSource
    );
}