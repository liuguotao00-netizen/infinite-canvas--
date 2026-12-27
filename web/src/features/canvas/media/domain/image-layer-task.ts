type CanvasImageLayerTaskStatus = "running" | "cancelling" | "succeeded" | "failed" | "cancelled";
export type CanvasImageLayerTaskStage = "planning" | "extract";

/** 图层拆分后台任务状态：点击开始拆分后弹窗立即关闭，由画布进度条承载实时进展与操作。 */
export type CanvasImageLayerTask = {
    id: string;
    sourceNodeId: string;
    title: string;
    status: CanvasImageLayerTaskStatus;
    progress: number;
    stage?: CanvasImageLayerTaskStage;
    detail?: string;
    resultIds: string[];
};
