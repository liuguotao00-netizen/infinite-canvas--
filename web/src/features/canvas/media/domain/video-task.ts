export type VideoTaskKind = "frames" | "segment" | "enhance" | "depth";
type VideoTaskStatus = "running" | "cancelling" | "succeeded" | "failed" | "cancelled";

/** 画布视频后台任务面板状态（截帧/参考片段/增强/深度共用）。 */
export type CanvasVideoTask = {
    id: string;
    kind: VideoTaskKind;
    title: string;
    status: VideoTaskStatus;
    progress: number;
    detail?: string;
    resultIds: string[];
    nodeId?: string;
    sourceNodeId: string;
};
