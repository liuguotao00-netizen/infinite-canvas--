import { lazy } from "react";

/** 素材库路由页懒加载公共出口，避免 app/ 深层穿透 feature 内部组件目录。 */
export const AssetsLibraryPage = lazy(() => import("./components/assets-library-page"));
