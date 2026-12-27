import type { AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { videoSegmentModels } from "./video-clip";
import { normalizeSubtitleEntries } from "./video-subtitle";
import { videoDepthMaxSourceSeconds, videoDepthSourceError, videoEnhanceProfile, videoEnhanceSourceError, videoProcessingModels } from "./video-processing";

export type VideoToolId = "frames" | "segment" | "enhance" | "depth" | "subtitles";

/** 入口禁用原因映射：缺省表示可用；节点类型/锁定/运行状态/模型能力都在领域层统一判定。 */
export function videoNodeToolReasons(node: CanvasNodeData | null | undefined, config: AiConfig): Partial<Record<VideoToolId, string>> {
    if (!node) return { frames: "未选择视频节点", segment: "未选择视频节点", enhance: "未选择视频节点", depth: "未选择视频节点", subtitles: "未选择视频节点" };
    if (node.type !== CanvasNodeType.Video) return { frames: "仅视频节点支持", segment: "仅视频节点支持", enhance: "仅视频节点支持", depth: "仅视频节点支持", subtitles: "仅视频节点支持" };
    const reasons: Partial<Record<VideoToolId, string>> = {};
    const metadata = node.metadata || {};
    const hasSource = Boolean(metadata.content?.trim() || metadata.storageKey?.trim());
    const loading = metadata.status === "loading" || metadata.status === "stopping";
    const locked = Boolean(metadata.locked);
    const baseReason = locked ? "节点已锁定，请先解锁" : loading ? "视频仍在生成中，请稍候" : !hasSource ? "视频节点为空，请先上传或生成视频" : "";
    if (baseReason) {
        reasons.frames = baseReason;
        reasons.segment = baseReason;
        reasons.enhance = baseReason;
        reasons.depth = baseReason;
    }
    if (!reasons.segment && !videoSegmentModels(config).length) reasons.segment = "没有可用的视频参考生成模型";
    if (!reasons.enhance) {
        const models = videoProcessingModels(config, "enhance");
        if (!models.length) reasons.enhance = "管理员尚未配置可用的画质增强模型";
        else {
            const profile = videoEnhanceProfile(config, models[0]);
            const sourceError = videoEnhanceSourceError(node, profile.maxSourceSeconds);
            if (sourceError) reasons.enhance = sourceError;
        }
    }
    if (!reasons.depth) {
        const models = videoProcessingModels(config, "depth");
        if (!models.length) reasons.depth = "管理员尚未配置可用的相对深度模型";
        else {
            const sourceError = videoDepthSourceError(node, videoDepthMaxSourceSeconds(config, models[0]));
            if (sourceError) reasons.depth = sourceError;
        }
    }
    if (!normalizeSubtitleEntries(metadata.subtitleEntries)?.length) reasons.subtitles = "当前视频没有字幕数据";
    return reasons;
}
