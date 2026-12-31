import type { CanvasPageState } from "./hooks/use-canvas-page-state";
import type { CanvasNodeTasksModel } from "./hooks/use-canvas-node-tasks";
import type { CanvasHistoryModel } from "./hooks/use-canvas-history";
import type { CanvasProjectRestoreModel } from "./hooks/use-canvas-project-restore";
import type { CanvasRenderDataModel } from "./hooks/use-canvas-render-data";
import type { CanvasViewportModel } from "./hooks/use-canvas-viewport";
import type { CanvasNodeActionsModel } from "./hooks/use-canvas-node-actions";
import type { CanvasStackActionsModel } from "./hooks/use-canvas-stack-actions";
import type { CanvasNodeLayoutModel } from "./hooks/use-canvas-node-layout-actions";
import type { CanvasDirectorReferenceModel } from "./hooks/use-canvas-director-reference-actions";
import type { CanvasImportsModel } from "./hooks/use-canvas-imports";
import type { CanvasAudioTrimModel } from "./hooks/use-canvas-audio-trim";
import type { CanvasAudioStemModel } from "./hooks/use-canvas-audio-stem";
import type { CanvasMediaActionsModel } from "./hooks/use-canvas-media-actions";
import type { CanvasVideoActionsModel } from "./hooks/use-canvas-video-actions";
import type { CanvasImageEditModel } from "./hooks/use-canvas-image-edit-actions";
import type { CanvasImageTextEditModel } from "./hooks/use-canvas-image-text-edit";
import type { CanvasImageLayerDecompositionModel } from "./hooks/use-canvas-image-layer-decomposition";
import type { CanvasImageRegionEditModel } from "./hooks/use-canvas-image-region-edit";
import type { CanvasImageAnnotationModel } from "./hooks/use-canvas-image-annotation";
import type { CanvasInteractionsModel } from "./hooks/use-canvas-interactions";
import type { CanvasExtraToolsModel } from "./hooks/use-canvas-extra-tools";
import type { CanvasVideoMergeModel } from "./hooks/use-canvas-video-merge";
import type { CanvasAnchorCardActions } from "./hooks/use-canvas-anchor-card-actions";

/**
 * 画布主页面视图模型：按领域分组承载状态与动作，不再把 15 个 hook 的返回值平铺合并。
 * 每个领域独立命名空间，避免同名键静默覆盖。
 */
export type CanvasPageModel = {
    state: CanvasPageState;
    tasks: CanvasNodeTasksModel;
    editor: import("../../editor/canvas-editor").CanvasEditor;
    media: import("./hooks/use-canvas-editor").CanvasSession["media"];
    collageRenderers: import("./hooks/use-canvas-editor").CanvasSession["collageRenderers"];
    loadAnnotationSourceImage: import("./hooks/use-canvas-editor").CanvasSession["loadAnnotationSourceImage"];
    history: CanvasHistoryModel;
    projectRestore: CanvasProjectRestoreModel;
    renderData: CanvasRenderDataModel;
    viewport: CanvasViewportModel;
    nodeActions: CanvasNodeActionsModel;
    stackActions: CanvasStackActionsModel;
    nodeLayout: CanvasNodeLayoutModel;
    directorReference: CanvasDirectorReferenceModel;
    imports: CanvasImportsModel;
    audioTrim: CanvasAudioTrimModel;
    audioStem: CanvasAudioStemModel;
    mediaActions: CanvasMediaActionsModel;
    video: CanvasVideoActionsModel;
    imageEdit: CanvasImageEditModel;
    imageTextEdit: CanvasImageTextEditModel;
    imageLayerDecomposition: CanvasImageLayerDecompositionModel;
    imageRegionEdit: CanvasImageRegionEditModel;
    imageAnnotation: CanvasImageAnnotationModel;
    interactions: CanvasInteractionsModel;
    extraTools: CanvasExtraToolsModel;
    videoMerge: CanvasVideoMergeModel;
    anchorCards: CanvasAnchorCardActions;
};
