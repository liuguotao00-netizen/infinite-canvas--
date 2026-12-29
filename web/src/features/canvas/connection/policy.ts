import { CanvasNodeType as Type, type CanvasNodeData, type CanvasProject, type ConnectionHandle } from "@/shared/types/canvas";
import { modelCompatibilityError, type ModelInputSummary } from "@/shared/lib/model-selection";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { nodeCanvasGenerationMode, readNodeGenerationSpec } from "../lib/generation-contract";

type Graph = Pick<CanvasProject, "nodes" | "connections">;
type Candidate = { fromNodeId: string; toNodeId: string };
const visual = (node: CanvasNodeData) =>
    node.type === Type.Image || node.type === Type.Panorama || node.type === Type.ColorGrade || node.type === Type.MediaConversion;

/** 对候选边及已有入边统一计数，模型参数和方向以目标节点当前文档为准。 */
function inputError({ nodes, connections }: Graph, source: CanvasNodeData, target: CanvasNodeData, config?: AiConfig) {
    if (source.type === Type.Config || source.type === Type.Director || target.type === Type.Director) return "";
    const capability = target.type === Type.Text ? "text" : visual(target) ? "image" : nodeCanvasGenerationMode(target);
    if (!capability) return "";
    const ids = new Set(connections.filter((edge) => edge.toNodeId === target.id).map((edge) => edge.fromNodeId));
    ids.add(source.id);
    const input: ModelInputSummary = { textCount: 0, imageCount: 0, videoCount: 0, audioCount: 0, characterCount: 0 };
    for (const node of nodes) {
        if (!ids.has(node.id)) continue;
        if (visual(node)) input.imageCount++;
        if (node.type === Type.Audio) input.audioCount++;
        if (node.type === Type.Video) input.videoCount++;
        if (node.type === Type.Text) input.textCount++;
    }
    if (capability === "image" && input.videoCount) return "图片模型不支持参考视频";
    if ((capability === "image" || capability === "text") && input.audioCount) return "当前模型不支持参考音频";
    if (capability === "audio" && input.videoCount) return "音频模型不支持参考视频";
    if (!config || !(input.imageCount || input.videoCount || input.audioCount)) return "";
    let selection;
    try { selection = readNodeGenerationSpec(target)?.modelSelection; }
    catch { return "目标节点的模型配置无效"; }
    const model = (selection?.kind === "logical" ? selection.logicalModelId : selection?.modelKey)
        || target.metadata?.model || config[`${capability}Model`] || config.model;
    if (!model) return "";
    const channel = selection?.kind === "channel" ? selection.channelId : target.metadata?.channelId;
    return modelCompatibilityError(channel ? { ...config, [`${capability}ChannelId`]: channel } : config, model, { capability, input });
}

/** 命中、菜单禁用和提交共用同一判定，不允许非法节点被当成空白。 */
export function connectionPolicy(graph: Graph, handle: ConnectionHandle, id: string, config?: AiConfig): Candidate | string {
    const first = graph.nodes.find((node) => node.id === handle.nodeId);
    const second = graph.nodes.find((node) => node.id === id);
    if (!first || !second) return "连线节点已不存在";
    if (first.id === second.id) return "不能连接节点自身";
    if (first.type === Type.Group || second.type === Type.Group) return "分组节点不能连接";
    if (first.type === Type.Config && second.type === Type.Config) return "配置节点之间不能连接";
    const [source, target] = handle.handleType === "target" && second.type !== Type.Config ? [second, first] : [first, second];
    if (target.type === Type.Director && !visual(source)) return "导演台只接受图片节点连接";
    if (source.type === Type.Director && !visual(target) && target.type !== Type.Video) return "导演台仅支持连接到图片或视频节点";
    const fromNodeId = source.id, toNodeId = target.id;
    if (graph.connections.some((edge) => edge.fromNodeId === fromNodeId && edge.toNodeId === toNodeId)) return "这两个节点已连接";
    return inputError(graph, source, target, config) || { fromNodeId, toNodeId };
}
