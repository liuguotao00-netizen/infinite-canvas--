const CHUNK_RELOAD_KEY = "mfncanvas:chunk-reload-path";
export const CHUNK_RELOAD_COOLDOWN_MS = 30_000;

type ChunkReloadRecord = {
    path: string;
    timestamp: number;
};

type ChunkReloadStorage = Pick<Storage, "getItem" | "setItem">;
type ChunkReloadCleanupStorage = Pick<Storage, "getItem" | "removeItem">;

/** 判断错误是否来自动态 import chunk 加载失败（版本更新/弱网导致旧 chunk 失效）。 */
export function isChunkLoadError(error: unknown) {
    const message = error instanceof Error ? error.message : typeof error === "string" ? error : "";
    return /Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module|Loading chunk [\w-]+ failed|ChunkLoadError/i.test(message);
}

function readChunkReloadRecord(storage: Pick<Storage, "getItem">): ChunkReloadRecord | null {
    const raw = storage.getItem(CHUNK_RELOAD_KEY);
    if (!raw) return null;
    try {
        const parsed = JSON.parse(raw) as Partial<ChunkReloadRecord>;
        if (typeof parsed?.path === "string" && typeof parsed?.timestamp === "number" && Number.isFinite(parsed.timestamp)) {
            return { path: parsed.path, timestamp: parsed.timestamp };
        }
    } catch {
        // 兼容历史纯路径字符串，避免升级过渡期立即放行二次刷新。
    }
    return { path: raw, timestamp: Number.POSITIVE_INFINITY };
}

/** 同一路径在 30 秒冷却窗内只允许一次自动 chunk 重载，避免资源持续不可用时无限刷新。 */
export function claimChunkReloadAttempt(
    pathKey: string,
    storage?: ChunkReloadStorage,
    now = Date.now(),
) {
    try {
        const target = storage ?? window.sessionStorage;
        const previous = readChunkReloadRecord(target);
        if (previous && previous.path === pathKey) {
            if (previous.timestamp === Number.POSITIVE_INFINITY) return false;
            if (now >= previous.timestamp && now - previous.timestamp < CHUNK_RELOAD_COOLDOWN_MS) {
                return false;
            }
        }
        const record: ChunkReloadRecord = { path: pathKey, timestamp: now };
        target.setItem(CHUNK_RELOAD_KEY, JSON.stringify(record));
        return true;
    } catch {
        return false;
    }
}

/**
 * 仅在路由已切换至其他路径，或当前路径已稳定度过 30 秒冷却窗后才清理重载标记。
 * 若仍在当前路径冷却期内，返回剩余毫秒数供调用方延后清理，绝不在挂载首帧立刻清除。
 */
export function clearChunkReloadAttemptIfReady(
    currentPathKey: string,
    storage?: ChunkReloadCleanupStorage,
    now = Date.now(),
): number | null {
    try {
        const target = storage ?? window.sessionStorage;
        const record = readChunkReloadRecord(target);
        if (!record) return null;
        if (record.path !== currentPathKey) {
            target.removeItem(CHUNK_RELOAD_KEY);
            return null;
        }
        if (record.timestamp === Number.POSITIVE_INFINITY) {
            return CHUNK_RELOAD_COOLDOWN_MS;
        }
        const elapsed = now - record.timestamp;
        if (elapsed < 0 || elapsed >= CHUNK_RELOAD_COOLDOWN_MS) {
            target.removeItem(CHUNK_RELOAD_KEY);
            return null;
        }
        return CHUNK_RELOAD_COOLDOWN_MS - elapsed;
    } catch {
        return null;
    }
}

type VitePreloadTarget = Pick<Window, "addEventListener" | "removeEventListener" | "location" | "sessionStorage">;

/**
 * 监听 Vite 动态导入预加载错误事件（vite:preloadError），统一走冷却窗防死循环自动重载。
 * 冷却窗内再次失败时不再触发刷新，放行错误交由 RouteErrorPage 展示手动刷新兜底页。
 */
export function installVitePreloadErrorHandler(
    targetWindow: VitePreloadTarget = window,
    options?: { reload?: () => void; now?: () => number },
) {
    const reload = options?.reload ?? (() => targetWindow.location.reload());
    const now = options?.now ?? (() => Date.now());
    const handlePreloadError = (event: Event) => {
        const pathKey = `${targetWindow.location.pathname}${targetWindow.location.search}`;
        if (!claimChunkReloadAttempt(pathKey, targetWindow.sessionStorage, now())) {
            return;
        }
        event.preventDefault();
        reload();
    };
    targetWindow.addEventListener("vite:preloadError", handlePreloadError);
    return () => {
        targetWindow.removeEventListener("vite:preloadError", handlePreloadError);
    };
}
