/** 画布 feature 公共出口：画布/插件/技能状态（后续画布页面拆分继续在此聚合）。 */
export { DEFAULT_CANVAS_SIDE_PANEL, DEFAULT_CANVAS_AGENT_PANEL, CANVAS_STORE_KEY, flushCanvasStorePersistence, retryCanvasStorePersistence, useCanvasStore, canvasStatePort } from "./stores/use-canvas-store";
export type { CanvasProject, CanvasProjectSaveStatus } from "./stores/use-canvas-store";



export { repairMissingCanvasAssets } from "./services/canvas-asset-repair";
export { isCanvasGenerationDurableAckError, createCanvasGenerationLiveProjectAdapter, createCanvasGenerationPersistencePort } from "./services/generation/canvas-generation-persistence-adapter";

export { createUserDataSync } from "./services/user-data-sync";











export { createGenerationTaskAssets, type GenerationTaskAssetsService } from "./services/generation/generation-task-assets";
export { materializeEffectKey, type MaterializeOutput, type MaterializeTask } from "./services/generation/generation-task-materializer";
export { retryCanvasAssetSyncAfterRateLimit } from "./services/generation/generation-task-asset-helpers";

export { CanvasNodeMaskEditDialog } from "./components/canvas-node-mask-edit-dialog";
export type { CanvasImageMaskEditPayload } from "./components/canvas-node-mask-edit-dialog";
