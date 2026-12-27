/**
 * 浏览器 localStorage 安全封装：
 * - 捕获隐私模式/第三方 iframe 的 SecurityError 与配额耗尽的 QuotaExceededError；
 * - 写入或读取失败时自动降级到进程内内存 Map，绝不因存储不可用崩溃 UI；
 * - SSR 环境下安全返回 null / 静默跳过。
 */

const memoryFallback = new Map<string, string>();
let fallbackActive = false;

function nativeLocalStorage(): Storage | null {
    if (typeof window === "undefined") return null;
    try {
        return window.localStorage;
    } catch {
        fallbackActive = true;
        return null;
    }
}

export const safeLocalStorage = {
    getItem(key: string): string | null {
        const storage = nativeLocalStorage();
        if (storage) {
            try {
                const value = storage.getItem(key);
                if (value !== null) return value;
            } catch {
                fallbackActive = true;
            }
        }
        return memoryFallback.has(key) ? (memoryFallback.get(key) ?? null) : null;
    },

    setItem(key: string, value: string): boolean {
        const serialized = String(value);
        const storage = nativeLocalStorage();
        if (storage) {
            try {
                storage.setItem(key, serialized);
                memoryFallback.delete(key);
                return true;
            } catch {
                fallbackActive = true;
            }
        }
        memoryFallback.set(key, serialized);
        return false;
    },

    removeItem(key: string): void {
        memoryFallback.delete(key);
        const storage = nativeLocalStorage();
        if (!storage) return;
        try {
            storage.removeItem(key);
        } catch {
            fallbackActive = true;
        }
    },

    clear(): void {
        memoryFallback.clear();
        const storage = nativeLocalStorage();
        if (!storage) return;
        try {
            storage.clear();
        } catch {
            fallbackActive = true;
        }
    },

    isFallbackActive(): boolean {
        return fallbackActive;
    },

    /** 仅测试使用：重置内存降级表与降级状态。 */
    resetFallbackForTest(): void {
        memoryFallback.clear();
        fallbackActive = false;
    },
};
