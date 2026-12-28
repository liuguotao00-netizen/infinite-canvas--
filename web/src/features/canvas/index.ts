/** 画布 feature 公共出口：画布/插件/技能状态（后续画布页面拆分继续在此聚合）。 */
export {
    DEFAULT_CANVAS_SIDE_PANEL,
    DEFAULT_CANVAS_AGENT_PANEL,
    CANVAS_STORE_KEY,
    flushCanvasStorePersistence,
    retryCanvasStorePersistence,
    hasMaterialCanvasProjectContent,
    selectCanvasProject,
    isCanvasDraftProject,
    canvasDraftNavigationState,
    ensureCanvasDraftProject,
    useCanvasStore,
    useCanvasNode,
    canvasStatePort,
} from "./stores/use-canvas-store";
export type { CanvasProject, CanvasProjectSaveStatus } from "./stores/use-canvas-store";



export { createCanvasMediaAssetService, installCanvasMediaAssetService } from "./services/canvas-media-assets";
export { isCanvasGenerationDurableAckError, createCanvasGenerationLiveProjectAdapter, createCanvasGenerationPersistencePort } from "./services/generation/canvas-generation-persistence-adapter";

export { createUserDataSync } from "./services/user-data-sync";
export { clearAllUploadPreviews } from "./services/canvas-upload-preview";
export { clearCanvasVideoPreviewCache } from "./services/canvas-video-preview";
export { clearAllCanvasTransientState } from "./workspace/[id]/hooks/use-canvas-generation-store";
export { configureCanvasEditLeaseTransport } from "./services/canvas-edit-leases";
export { createCanvasRemoteHttpAdapter } from "./services/adapters/canvas-remote-http";











export { createGenerationTaskAssets, type GenerationTaskAssetsService } from "./services/generation/generation-task-assets";
export type { MaterializeOutput, MaterializeTask } from "./services/generation/generation-task-materializer";
export { retryCanvasAssetSyncAfterRateLimit } from "./services/generation/generation-task-asset-helpers";
