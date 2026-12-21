const CHUNK_RELOAD_KEY = "mfncanvas:chunk-reload-path";

/** 判断错误是否来自动态 import chunk 加载失败（版本更新/弱网导致旧 chunk 失效）。 */
export function isChunkLoadError(error: unknown) {
    const message = error instanceof Error ? error.message : typeof error === "string" ? error : "";
    return /Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module|Loading chunk [\w-]+ failed|ChunkLoadError/i.test(message);
}

/** 同一路径只允许一次自动 chunk 重载，避免资源持续不可用时无限刷新。 */
export function claimChunkReloadAttempt(
    pathKey: string,
    storage?: Pick<Storage, "getItem" | "setItem">,
) {
    try {
        const target = storage ?? window.sessionStorage;
        if (target.getItem(CHUNK_RELOAD_KEY) === pathKey) return false;
        target.setItem(CHUNK_RELOAD_KEY, pathKey);
        return true;
    } catch {
        return false;
    }
}
