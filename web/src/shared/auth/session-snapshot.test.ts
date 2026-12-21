import { afterEach, describe, expect, it, vi } from "vitest";

import { currentAccountId, getAuthUserSnapshot, setAuthUserSnapshot, subscribeAuthUserSnapshot } from "@/shared/auth/session-snapshot";

describe("shared/auth/session-snapshot", () => {
    afterEach(() => {
        setAuthUserSnapshot(null);
    });

    it("写入与清理快照时同步当前账号 ID，并只通知有效变化", () => {
        const listener = vi.fn();
        const unsubscribe = subscribeAuthUserSnapshot(listener);

        setAuthUserSnapshot({ id: "user-1", role: "user" });
        expect(getAuthUserSnapshot()).toMatchObject({ id: "user-1", role: "user" });
        expect(currentAccountId()).toBe("user-1");
        expect(listener).toHaveBeenCalledTimes(1);

        // 相同内容重复写入不应触发订阅者重渲染。
        setAuthUserSnapshot({ id: "user-1", role: "user" });
        expect(listener).toHaveBeenCalledTimes(1);

            setAuthUserSnapshot({ id: "user-1", role: "admin" });
        expect(listener).toHaveBeenCalledTimes(2);

        setAuthUserSnapshot(null);
        expect(currentAccountId()).toBe("");
        expect(getAuthUserSnapshot()).toBeNull();
        expect(listener).toHaveBeenCalledTimes(3);

        unsubscribe();
        setAuthUserSnapshot({ id: "user-2", role: "admin" });
        expect(listener).toHaveBeenCalledTimes(3);
    });
});
