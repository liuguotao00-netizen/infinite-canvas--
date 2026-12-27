import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { safeLocalStorage } from "./safe-storage";

describe("safeLocalStorage", () => {
    beforeEach(() => {
        safeLocalStorage.resetFallbackForTest();
        window.localStorage.clear();
    });

    afterEach(() => {
        vi.restoreAllMocks();
        safeLocalStorage.resetFallbackForTest();
    });

    test("正常读写与删除透传 localStorage", () => {
        expect(safeLocalStorage.setItem("k1", "v1")).toBe(true);
        expect(safeLocalStorage.getItem("k1")).toBe("v1");
        expect(window.localStorage.getItem("k1")).toBe("v1");
        safeLocalStorage.removeItem("k1");
        expect(safeLocalStorage.getItem("k1")).toBeNull();
    });

    test("QuotaExceededError 时静默降级内存态并可读回", () => {
        vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
            throw new DOMException("Storage full", "QuotaExceededError");
        });
        expect(safeLocalStorage.setItem("quota-key", "fallback-value")).toBe(false);
        expect(safeLocalStorage.isFallbackActive()).toBe(true);
        expect(safeLocalStorage.getItem("quota-key")).toBe("fallback-value");
        safeLocalStorage.removeItem("quota-key");
        expect(safeLocalStorage.getItem("quota-key")).toBeNull();
    });

    test("SecurityError 时读写删除均不抛异常并降级内存态", () => {
        vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
            throw new DOMException("Blocked", "SecurityError");
        });
        vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
            throw new DOMException("Blocked", "SecurityError");
        });
        vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
            throw new DOMException("Blocked", "SecurityError");
        });

        expect(safeLocalStorage.getItem("sec-key")).toBeNull();
        expect(safeLocalStorage.setItem("sec-key", "mem-only")).toBe(false);
        expect(safeLocalStorage.getItem("sec-key")).toBe("mem-only");
        expect(() => safeLocalStorage.removeItem("sec-key")).not.toThrow();
        expect(safeLocalStorage.getItem("sec-key")).toBeNull();
    });
});
