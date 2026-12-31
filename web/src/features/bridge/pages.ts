import { lazy } from "react";

/**
 * 本地连接路由页懒加载公共出口：供 app/router.tsx 按需分包加载。
 */
export const BridgePage = lazy(() => import("./workspace/page"));
export const BridgeAuthorizePage = lazy(() => import("./workspace/authorize-page"));
