/**
 * 节点浮动工具条 / ⋯ 菜单。
 *
 * | 节点        | 主工具条（有源/典型）                    | ⋯ 菜单要点 |
 * |-------------|----------------------------------------|------------|
 * | Image       | 编辑类、工具、下载、预览、重试           | 无源时主条「上传」；有源时 ⋯「替换」 |
 * | Panorama    | 同图（无替换/旋转/宽高比锁）             | 无替换图、无锁定宽高比 |
 * | Video       | 截帧/片段/增强/深度、分离音频、下载、预览 | 无源主条上传；有源 ⋯ 替换、字幕等 |
 * | Audio       | 无源主条上传/朗读；有源人声/截取/朗读/下载 | 有源 ⋯ 替换、存素材；主条提供朗读生成 |
 * | Text        | 放大编辑、生图、文本生成                 | 生成设置不在 ⋯；可存素材/复制正文 |
 * | Config      | 生成配置                               | 生成配置不在 ⋯ |
 * | Director    | 无媒体条                               | 节点管理 + 移除 |
 * | Group       | 无媒体条                               | 节点管理 + 移除 |
 * | Character   | 编辑档案、存入/更新卡库、同步最新       | 编辑档案、存入/更新卡库、同步最新、节点管理 + 移除 |
 * | Product     | 编辑档案、存入/更新卡库、同步最新       | 编辑档案、存入/更新卡库、同步最新、节点管理 + 移除 |
 */
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CANVAS_NODE_REGISTRY } from "@/features/canvas/editor/node-registry";
import { nodeMediaTools } from "@/features/canvas/editor/media-tools";

function isEditableCanvasText(node: CanvasNodeData) {
    return node.type === CanvasNodeType.Text;
}

/** 判断是否为一等锚点卡节点（角色卡 / 商品卡）。 */
export function isAnchorCardNode(node: CanvasNodeData) {
    return node.type === CanvasNodeType.Character || node.type === CanvasNodeType.Product;
}

/** 文本 / Config / Audio：生成入口在主工具条。 */
export function generationEntryOnPrimaryToolbar(node: CanvasNodeData) {
    if (CANVAS_NODE_REGISTRY[node.type].capabilities.generationEntry !== "primary-toolbar") return false;
    return node.type === CanvasNodeType.Text ? isEditableCanvasText(node) : true;
}

/** 图 / 全景 / 视频：生成设置在 ⋯「生成信息」（不包含音频）。 */
export function generationEntryInMoreMenu(node: CanvasNodeData) {
    return CANVAS_NODE_REGISTRY[node.type].capabilities.generationEntry === "more-menu";
}

/** 主条「文本生成 / 生成配置」——图/视/音的生成设置在 ⋯ */
export function shouldShowGenerationToolbarButton(node: CanvasNodeData) {
    return generationEntryOnPrimaryToolbar(node) || isEditableCanvasText(node);
}

export function moreMenuAspectLock(node: CanvasNodeData) {
    return CANVAS_NODE_REGISTRY[node.type].capabilities.aspectLock;
}

export function moreMenuReplaceImage(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    return node.type === CanvasNodeType.Image && CANVAS_NODE_REGISTRY[node.type].capabilities.uploadReplace && hasSource;
}

/** 无媒体源时「上传」在主工具条；有源时「替换」在 ⋯ */
export function mediaUploadOnPrimaryToolbar(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    return CANVAS_NODE_REGISTRY[node.type].capabilities.uploadReplace && !hasSource;
}

export function mediaReplaceInMoreMenu(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    return CANVAS_NODE_REGISTRY[node.type].capabilities.uploadReplace && hasSource;
}

export function moreMenuReversePrompt(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    return CANVAS_NODE_REGISTRY[node.type].capabilities.reversePrompt && hasSource;
}

/** 可保存到我的素材：图 / 全景 / 视频 / 音频 / 预处理 / 可编辑文本 */
export function moreMenuSaveToAsset(node: CanvasNodeData) {
    const policy = CANVAS_NODE_REGISTRY[node.type].capabilities.saveToAsset;
    if (policy === "editable-text") return isEditableCanvasText(node);
    if (policy === "when-has-source") return nodeMediaTools(node).hasSource;
    return false;
}

export function primaryToolbarPreview(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    return CANVAS_NODE_REGISTRY[node.type].capabilities.preview && hasSource;
}

export function primaryToolbarDownload(node: CanvasNodeData) {
    const { hasSource } = nodeMediaTools(node);
    return CANVAS_NODE_REGISTRY[node.type].capabilities.download && hasSource;
}