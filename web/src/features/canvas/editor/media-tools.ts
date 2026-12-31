import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { nodeMediaPayload } from "../media/domain/media";
import { extractNodePrimaryVisual, getNodeSpec } from "./node-registry";

/** FullscreenPreview 只支持具备视觉源或视频源的节点（含锚点卡激活主图）；音频由节点播放器处理。 */
export function nodeMediaTools(node: CanvasNodeData) {
    const spec = getNodeSpec(node.type);
    const editable = !node.metadata?.locked && !node.metadata?.fileUpload;
    const hasVisual = Boolean(extractNodePrimaryVisual(node));
    const hasSource = hasVisual || nodeMediaPayload(node);
    const isGeneratable = spec.capabilities.generationEntry !== "none";
    const isText = node.type === CanvasNodeType.Text;
    return {
        hasSource,
        preview: hasSource && spec.capabilities.preview,
        // 可编辑文本通过“文本生成”打开生成设置；角色卡/商品卡通过专属档案弹窗编辑，不提供通用生成设置。
        settings: isGeneratable && (!isText || editable),
        editable,
    };
}
