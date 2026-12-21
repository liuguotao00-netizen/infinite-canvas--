import type { CanvasPageState } from "./hooks/use-canvas-page-state";
import type { CanvasNodeTasksModel } from "./hooks/use-canvas-node-tasks";
import type { CanvasHistoryModel } from "./hooks/use-canvas-history";
import type { CanvasProjectRestoreModel } from "./hooks/use-canvas-project-restore";
import type { CanvasRenderDataModel } from "./hooks/use-canvas-render-data";
import type { CanvasViewportModel } from "./hooks/use-canvas-viewport";
import type { CanvasNodeActionsModel } from "./hooks/use-canvas-node-actions";
import type { CanvasNodeLayoutModel } from "./hooks/use-canvas-node-layout-actions";
import type { CanvasDirectorReferenceModel } from "./hooks/use-canvas-director-reference-actions";
import type { CanvasImportsModel } from "./hooks/use-canvas-imports";
import type { CanvasAudioTrimModel } from "./hooks/use-canvas-audio-trim";
import type { CanvasMediaActionsModel } from "./hooks/use-canvas-media-actions";
import type { CanvasImageEditModel } from "./hooks/use-canvas-image-edit-actions";
import type { CanvasAgentActionModel } from "./hooks/use-canvas-agent-action";
import type { CanvasInteractionsModel } from "./hooks/use-canvas-interactions";

/**
 * 画布主页面视图模型：按领域分组承载状态与动作，不再把 15 个 hook 的返回值平铺合并。
 * 每个领域独立命名空间，避免同名键静默覆盖。
 */
export type CanvasPageModel = {
    state: CanvasPageState;
    tasks: CanvasNodeTasksModel;
    history: CanvasHistoryModel;
    projectRestore: CanvasProjectRestoreModel;
    renderData: CanvasRenderDataModel;
    viewport: CanvasViewportModel;
    nodeActions: CanvasNodeActionsModel;
    nodeLayout: CanvasNodeLayoutModel;
    directorReference: CanvasDirectorReferenceModel;
    imports: CanvasImportsModel;
    audioTrim: CanvasAudioTrimModel;
    mediaActions: CanvasMediaActionsModel;
    imageEdit: CanvasImageEditModel;
    agent: CanvasAgentActionModel;
    interactions: CanvasInteractionsModel;
};
