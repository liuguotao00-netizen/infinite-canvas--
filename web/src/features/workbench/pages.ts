import { lazy } from "react";

/** 工作台路由页懒加载公共出口，避免 app/ 深层穿透 feature 内部目录。 */
export const ImagePage = lazy(() => import("./image/page"));
export const VideoPage = lazy(() => import("./video/page"));
