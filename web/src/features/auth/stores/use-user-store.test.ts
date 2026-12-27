import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { HttpResponse, http } from "msw";
import { setupServer } from "msw/node";

import { currentAccountId, setAuthUserSnapshot } from "@/shared/auth/session-snapshot";
import { bindAccountSessionCoordinator, useUserStore } from "@/shared/stores/use-user-store";
import type { AuthUser } from "@/shared/api/auth";

const server = setupServer();

const user: AuthUser = {
    id: "user-store-test",
    username: "tester",
    role: "user",
} as AuthUser;

describe("features/auth/stores/use-user-store", () => {
    beforeAll(() => server.listen());
    afterAll(() => server.close());
    beforeEach(() => server.resetHandlers());
    afterEach(() => {
        vi.restoreAllMocks();
        localStorage.clear();
        setAuthUserSnapshot(null);
        bindAccountSessionCoordinator(() => undefined);
        useUserStore.setState({ user: null, status: "guest", isReady: true, isLoading: false });
    });

    it("refreshUserSession 同账号刷新不重复触发 establish", () => {
        const handler = vi.fn();
        bindAccountSessionCoordinator(handler);
        useUserStore.setState({ user, status: "authenticated", isReady: true, isLoading: false });
        handler.mockClear();

        useUserStore.getState().refreshUserSession({ ...user, credits: 99, updatedAt: "2026-01-02T00:00:00.000Z" } as AuthUser);

        expect(useUserStore.getState().user?.credits).toBe(99);
        expect(handler).not.toHaveBeenCalled();
    });

    it("setSession 只写内存/快照并通知账号会话，不把用户或 token 持久化到 localStorage", () => {
        const handler = vi.fn();
        bindAccountSessionCoordinator(handler);

        useUserStore.getState().setSession(user);

        expect(useUserStore.getState().user?.id).toBe("user-store-test");
        expect(useUserStore.getState().status).toBe("authenticated");
        expect(currentAccountId()).toBe("user-store-test");
        expect(handler).toHaveBeenCalledWith("establish", "user-store-test", undefined);

        const serialized = JSON.stringify(localStorage);
        expect(serialized).not.toContain("user-store-test");
        expect(serialized).not.toContain("token");
    });

    it("clearLocalSession 仅清本地状态并触发 clear 会话编排，不调用 logout 接口", () => {
        const requestSpy = vi.fn();
        server.use(
            http.post("*/api/auth/logout", () => {
                requestSpy();
                return HttpResponse.json({ code: 0, data: true });
            }),
        );
        const handler = vi.fn();
        bindAccountSessionCoordinator(handler);
        useUserStore.setState({ user, status: "authenticated", isReady: true, isLoading: false });
        setAuthUserSnapshot(user);

        useUserStore.getState().clearLocalSession();

        expect(requestSpy).not.toHaveBeenCalled();
        expect(useUserStore.getState().user).toBeNull();
        expect(useUserStore.getState().status).toBe("guest");
        expect(currentAccountId()).toBe("");
        expect(handler.mock.calls[0]?.[0]).toBe("clear");
    });

    it("clearSession 先调用 Cookie logout 再清理本地", async () => {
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
    });

    it("clearSession 网络报错时仍在 finally 中无条件清空本地登录态", async () => {
        const handler = vi.fn();
        bindAccountSessionCoordinator(handler);
        server.use(http.post("*/api/auth/logout", () => HttpResponse.error()));
        useUserStore.setState({ user, status: "authenticated", isReady: true, isLoading: false });
        setAuthUserSnapshot(user);

        await expect(useUserStore.getState().clearSession()).rejects.toThrow();

        expect(useUserStore.getState().user).toBeNull();
        expect(useUserStore.getState().status).toBe("guest");
        expect(currentAccountId()).toBe("");
        expect(handler).toHaveBeenCalledWith("clear", undefined, "logout");
    });

    it("登录失败重置 loading 状态并透传错误", async () => {
        server.use(http.post("*/api/auth/login", () => HttpResponse.json({ code: 1, msg: "账号或密码错误", reason: "invalid_credentials" }, { status: 400 })));

        await expect(useUserStore.getState().login({ username: "tester", password: "bad" })).rejects.toThrow("账号或密码错误");
        expect(useUserStore.getState().isLoading).toBe(false);
        expect(useUserStore.getState().user).toBeNull();
    });

    it("冷启动通过 /api/auth/me 恢复会话（Cookie 会话，无 token 持久化）", async () => {
        vi.resetModules();
        localStorage.clear();
        setAuthUserSnapshot(null);
        server.use(http.get("*/api/auth/me", () => HttpResponse.json({ code: 0, data: user })));
        const storeModule = await import("@/shared/stores/use-user-store");
        const sessionModule = await import("@/shared/auth/auth-session");
        storeModule.bindAccountSessionCoordinator(() => undefined);

        await sessionModule.bootstrapAuthSession();

        expect(storeModule.useUserStore.getState().user?.id).toBe("user-store-test");
        expect(storeModule.useUserStore.getState().status).toBe("authenticated");
        expect(JSON.stringify(localStorage)).not.toContain("user-store-test");
    });

    it("冷启动 /me 网络失败进入 offlineError，不清除本地已保存用户快照", async () => {
        vi.resetModules();
        localStorage.clear();
        server.use(http.get("*/api/auth/me", () => HttpResponse.error()));
        const storeModule = await import("@/shared/stores/use-user-store");
        const sessionModule = await import("@/shared/auth/auth-session");
        storeModule.bindAccountSessionCoordinator(() => undefined);
        storeModule.useUserStore.setState({ user, status: "authenticated", isReady: true, isLoading: false });
        setAuthUserSnapshot(user);

        await sessionModule.bootstrapAuthSession();
        expect(storeModule.useUserStore.getState().status).toBe("offlineError");
        expect(storeModule.useUserStore.getState().user?.id).toBe("user-store-test");
    });
});
