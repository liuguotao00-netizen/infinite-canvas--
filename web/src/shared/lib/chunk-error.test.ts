// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
    CHUNK_RELOAD_COOLDOWN_MS,
    claimChunkReloadAttempt,
    clearChunkReloadAttemptIfReady,
    installVitePreloadErrorHandler,
    isChunkLoadError,
} from "./chunk-error";

function createMemoryStorage() {
    const data = new Map<string, string>();
    return {
        data,
        getItem: (key: string) => data.get(key) ?? null,
        setItem: (key: string, value: string) => {
            data.set(key, value);
        },
        removeItem: (key: string) => {
            data.delete(key);
        },
    };
}

describe("chunk-error 冷却窗与 vite:preloadError 防死循环", () => {
    beforeEach(() => {
        sessionStorage.clear();
    });

    it("精准识别动态导入 chunk 加载错误", () => {
        expect(isChunkLoadError(new Error("Failed to fetch dynamically imported module: /static/a.js"))).toBe(true);
        expect(isChunkLoadError(new Error("Importing a module script failed."))).toBe(true);
        expect(isChunkLoadError(new Error("ChunkLoadError: Loading chunk 12 failed"))).toBe(true);
        expect(isChunkLoadError(new Error("普通业务异常"))).toBe(false);
    });

    it("同一路径在 30 秒冷却窗内禁止重复自动刷新，超过 30 秒或切换路径后放行", () => {
        const storage = createMemoryStorage();
        const t0 = 1_700_000_000_000;

        expect(claimChunkReloadAttempt("/canvas/c1", storage, t0)).toBe(true);
        expect(claimChunkReloadAttempt("/canvas/c1", storage, t0 + 1_000)).toBe(false);
        expect(claimChunkReloadAttempt("/canvas/c1", storage, t0 + CHUNK_RELOAD_COOLDOWN_MS - 1)).toBe(false);
        // 超过冷却窗后允许再次恢复。
        expect(claimChunkReloadAttempt("/canvas/c1", storage, t0 + CHUNK_RELOAD_COOLDOWN_MS)).toBe(true);
        // 切换到其他路径允许独立恢复。
        expect(claimChunkReloadAttempt("/canvas/c2", storage, t0 + CHUNK_RELOAD_COOLDOWN_MS + 100)).toBe(true);
    });

    it("clearChunkReloadAttemptIfReady 在冷却期内保留标记，过期或切换路径时才清理", () => {
        const storage = createMemoryStorage();
        const t0 = 1_700_000_000_000;

        claimChunkReloadAttempt("/canvas/c1?tab=1", storage, t0);
        // 冷却期内挂载同路径：不得删除，返回剩余冷却时间。
        expect(clearChunkReloadAttemptIfReady("/canvas/c1?tab=1", storage, t0 + 5_000)).toBe(CHUNK_RELOAD_COOLDOWN_MS - 5_000);
        expect(claimChunkReloadAttempt("/canvas/c1?tab=1", storage, t0 + 6_000)).toBe(false);

        // 超过冷却窗：自动清理标记。
        expect(clearChunkReloadAttemptIfReady("/canvas/c1?tab=1", storage, t0 + CHUNK_RELOAD_COOLDOWN_MS)).toBeNull();
        expect(storage.data.size).toBe(0);

        // 路径变化且无加载错：立即清理旧路径标记。
        claimChunkReloadAttempt("/canvas/c1?tab=1", storage, t0);
        expect(clearChunkReloadAttemptIfReady("/assets", storage, t0 + 1_000)).toBeNull();
        expect(storage.data.size).toBe(0);
    });

    it("vite:preloadError 首次触发 preventDefault + 自动重载，冷却期内再次触发不重载且不吞错", () => {
        const reload = vi.fn();
        let currentTime = 1_700_000_000_000;
        const dispose = installVitePreloadErrorHandler(window, {
            reload,
            now: () => currentTime,
        });

        try {
            const firstEvent = new Event("vite:preloadError", { cancelable: true });
            window.dispatchEvent(firstEvent);
            expect(firstEvent.defaultPrevented).toBe(true);
            expect(reload).toHaveBeenCalledTimes(1);

            currentTime += 5_000;
            const secondEvent = new Event("vite:preloadError", { cancelable: true });
            window.dispatchEvent(secondEvent);
            expect(secondEvent.defaultPrevented).toBe(false);
            expect(reload).toHaveBeenCalledTimes(1);

            // 冷却窗过后再次发版失败可重新触发一次重载。
            currentTime += CHUNK_RELOAD_COOLDOWN_MS;
            const thirdEvent = new Event("vite:preloadError", { cancelable: true });
            window.dispatchEvent(thirdEvent);
            expect(thirdEvent.defaultPrevented).toBe(true);
            expect(reload).toHaveBeenCalledTimes(2);
        } finally {
            dispose();
        }
    });
});
