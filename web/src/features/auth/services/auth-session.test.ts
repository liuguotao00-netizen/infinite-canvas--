import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { HttpResponse, http } from "msw";
import { setupServer } from "msw/node";

import { currentAccountId, setAuthUserSnapshot } from "@/shared/auth/session-snapshot";
import { applyRefreshedSession, invalidateLocalSession } from "@/shared/auth/auth-session";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { AuthUser } from "@/shared/api/auth";

const server = setupServer();

const user: AuthUser = {
    id: "user-auth-test",
    username: "tester",
    role: "user",
} as AuthUser;

describe("stores/auth-session", () => {
    beforeAll(() => server.listen());
    afterAll(() => server.close());
    beforeEach(() => server.resetHandlers());
    afterEach(() => {
        vi.restoreAllMocks();
        localStorage.clear();
        setAuthUserSnapshot(null);
        useUserStore.setState({ user: null, status: "guest", isReady: true, isLoading: false });
    });

    it("刷新用户会话只更新内存与快照，不把 token 写入 localStorage", async () => {
        await applyRefreshedSession(user);

        expect(useUserStore.getState().status).toBe("authenticated");
        expect(currentAccountId()).toBe("user-auth-test");
        const stored = localStorage.getItem("mfncanvas-user-store-v3") ?? "";
        expect(stored).not.toContain("token");
        expect(stored).not.toContain("user-auth-test");
    });

    it("本地失效不发起 logout/refresh 网络请求", () => {
        const requestSpy = vi.fn();
        server.use(
            http.post("*/api/auth/logout", () => { requestSpy("logout"); return HttpResponse.json({ code: 0, data: true }); }),
            http.post("*/api/auth/refresh", () => { requestSpy("refresh"); return HttpResponse.json({ code: 0, data: {} }); }),
        );
        useUserStore.setState({ user, status: "authenticated", isReady: true, isLoading: false });
        setAuthUserSnapshot(user);

        invalidateLocalSession();

        expect(requestSpy).not.toHaveBeenCalled();
        expect(useUserStore.getState().user).toBeNull();
        expect(useUserStore.getState().status).toBe("guest");
        expect(currentAccountId()).toBe("");
    });

    it("显式登出调用 Cookie logout 后清理本地会话", async () => {
        let logoutCalls = 0;
        server.use(
            http.post("*/api/auth/logout", () => {
                logoutCalls += 1;
                return HttpResponse.json({ code: 0, data: true });
            }),
        );
        useUserStore.setState({ user, status: "authenticated", isReady: true, isLoading: false });
        setAuthUserSnapshot(user);

        await useUserStore.getState().clearSession();

        expect(logoutCalls).toBe(1);
        expect(useUserStore.getState().user).toBeNull();
        expect(useUserStore.getState().status).toBe("guest");
        expect(currentAccountId()).toBe("");
    });

    it("登出失败保留登录态并抛出错误，供用户重试", async () => {
        server.use(http.post("*/api/auth/logout", () => HttpResponse.json({ code: 1, msg: "服务暂不可用", reason: "unavailable" }, { status: 503 })));
        useUserStore.setState({ user, status: "authenticated", isReady: true, isLoading: false });
        setAuthUserSnapshot(user);

        await expect(useUserStore.getState().clearSession()).rejects.toThrow("服务暂不可用");
        expect(useUserStore.getState().user?.id).toBe("user-auth-test");
        expect(useUserStore.getState().status).toBe("authenticated");
        expect(currentAccountId()).toBe("user-auth-test");
    });

    it("/me 返回 guest 时 single-flight 调 refresh，成功恢复 authenticated", async () => {
        vi.resetModules();
        localStorage.clear();
        server.use(
            http.get("*/api/auth/me", () => HttpResponse.json({ code: 0, data: { id: "", username: "guest", role: "guest" } })),
            http.post("*/api/auth/refresh", () => HttpResponse.json({ code: 0, data: user })),
        );
        const storeModule = await import("@/shared/stores/use-user-store");
        const sessionModule = await import("@/shared/auth/auth-session");
        storeModule.bindAccountSessionCoordinator(() => undefined);

        await sessionModule.bootstrapAuthSession();
        expect(storeModule.useUserStore.getState().status).toBe("authenticated");
        expect(storeModule.useUserStore.getState().user?.id).toBe("user-auth-test");
    });

    it("/me guest 且 refresh 503 时保留 offlineError 且不清本地会话", async () => {
        vi.resetModules();
        localStorage.clear();
        server.use(
            http.get("*/api/auth/me", () => HttpResponse.json({ code: 0, data: { id: "", username: "guest", role: "guest" } })),
            http.post("*/api/auth/refresh", () => HttpResponse.json({ code: 1, msg: "认证服务不可用", reason: "unavailable" }, { status: 503 })),
        );
        const storeModule = await import("@/shared/stores/use-user-store");
        const sessionModule = await import("@/shared/auth/auth-session");
        storeModule.bindAccountSessionCoordinator(() => undefined);
        storeModule.useUserStore.setState({ user, status: "authenticated", isReady: true, isLoading: false });
        setAuthUserSnapshot(user);

        await sessionModule.bootstrapAuthSession();
        expect(storeModule.useUserStore.getState().status).toBe("offlineError");
        expect(storeModule.useUserStore.getState().user?.id).toBe("user-auth-test");
        expect(storeModule.useUserStore.getState().isReady).toBe(true);
    });

    it("/me 401 且 refresh 401 时进入 guest 并清空本地会话", async () => {
        vi.resetModules();
        localStorage.clear();
        server.use(
            http.get("*/api/auth/me", () => HttpResponse.json({ code: 1, msg: "未登录", reason: "unauthorized" }, { status: 401 })),
            http.post("*/api/auth/refresh", () => HttpResponse.json({ code: 1, msg: "登录状态已失效", reason: "unauthorized" }, { status: 401 })),
        );
        const storeModule = await import("@/shared/stores/use-user-store");
        const sessionModule = await import("@/shared/auth/auth-session");
        storeModule.bindAccountSessionCoordinator(() => undefined);

        await sessionModule.bootstrapAuthSession();
        expect(storeModule.useUserStore.getState().status).toBe("guest");
        expect(storeModule.useUserStore.getState().user).toBeNull();
    });
});
