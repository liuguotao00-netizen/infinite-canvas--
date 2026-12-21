/** 路由懒加载/render 错误的统一兜底页面：识别 chunk 加载失败并仅自动重载一次。 */
import { useEffect, useState } from "react";
import { isRouteErrorResponse, useRouteError } from "react-router";

import { claimChunkReloadAttempt, isChunkLoadError } from "@/shared/lib/chunk-error";

export { claimChunkReloadAttempt, isChunkLoadError } from "@/shared/lib/chunk-error";

export function RouteErrorPage() {
    const error = useRouteError();
    const chunkFailed = isChunkLoadError(error);
    const [recovering, setRecovering] = useState(false);
    const message = isRouteErrorResponse(error)
        ? `${error.status} ${error.statusText}`
        : error instanceof Error
          ? error.message
          : "页面加载失败，请稍后重试";

    useEffect(() => {
        if (!chunkFailed || typeof window === "undefined") return;
        const pathKey = window.location.pathname + window.location.search;
        if (!claimChunkReloadAttempt(pathKey)) return;
        setRecovering(true);
        window.location.reload();
    }, [chunkFailed]);

    return (
        <div role="alert" className="flex min-h-dvh flex-col items-center justify-center gap-3 p-6 text-center">
            <h1 className="text-lg font-semibold">{recovering ? "应用已更新，正在重新加载" : "页面加载失败"}</h1>
            <p className="max-w-lg break-words text-sm text-zinc-500 dark:text-zinc-400">{recovering ? "正在重新获取最新页面资源…" : message}</p>
            <button
                type="button"
                className="rounded-md border border-zinc-300 px-3 py-1.5 text-sm transition hover:bg-zinc-100 dark:border-zinc-700 dark:hover:bg-zinc-800"
                onClick={() => window.location.reload()}
            >
                刷新页面
            </button>
        </div>
    );
}
