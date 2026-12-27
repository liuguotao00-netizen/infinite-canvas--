import { lazy } from "react";

/**
 * 画布路由页与首页入口公共出口：
 * 与 features/canvas/index.ts（轻状态/同步端口）解耦，避免首屏主包被画布 UI 与编辑器依赖拖胖，
 * 同时禁止 app/ 层深层穿透 workspace/services 内部目录。
 */
export const CanvasLibraryPage = lazy(() => import("./workspace/canvas-library-page"));
export const CanvasPageClient = lazy(() => import("./workspace/[id]/canvas-page-client"));
export const SharedCanvasPage = lazy(() => import("./workspace/shared-canvas-page"));

export { CanvasAssistantComposer } from "./workspace/components/canvas-assistant-composer";
export { canvasResourceLabel } from "./workspace/utils/canvas-resource-references";
