import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { imageLayerDecompositionAvailability } from "./image-layer-plan";
import { imageTextEditAvailability } from "./image-text-edit";

type ImageToolReasonId = "textEdit" | "layerDecomposition";

/** 图片工具入口禁用原因：领域能力/节点状态统一判定，工具栏与右键菜单共用，点击前不会先弹 toast。 */
export function imageNodeToolReasons(node: CanvasNodeData | null | undefined, config: AiConfig): Partial<Record<ImageToolReasonId, string>> {
    if (!node) return {};
    const reasons: Partial<Record<ImageToolReasonId, string>> = {};
    const textEdit = imageTextEditAvailability(node, config);
    if (!textEdit.available) reasons.textEdit = textEdit.reason;
    const layerDecomposition = imageLayerDecompositionAvailability(node, config);
    if (!layerDecomposition.available) reasons.layerDecomposition = layerDecomposition.reason;
    return reasons;
}
