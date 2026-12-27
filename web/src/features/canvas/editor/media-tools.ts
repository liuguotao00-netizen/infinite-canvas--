import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { nodeMediaPayload } from "../media/domain/media";

/** FullscreenPreview 只支持图片、全景图和视频。音频由节点播放器处理。 */
export function nodeMediaTools(node: CanvasNodeData) {
    const image = node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Panorama;
    const video = node.type === CanvasNodeType.Video;
    const audio = node.type === CanvasNodeType.Audio;
    const config = node.type === CanvasNodeType.Config;
    const text = node.type === CanvasNodeType.Text && node.metadata?.workflowKind !== "character";
    const editable = !node.metadata?.locked && !node.metadata?.fileUpload;
    const hasSource = nodeMediaPayload(node);
    return {
        hasSource,
        preview: hasSource && !audio,
        // 与影策一致：可编辑文本通过“文本生成”打开生成设置；锁定/角色卡不提供该入口。
        settings: image || video || audio || config || (text && editable),
        editable,
    };
}
