import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/shared/api/client";
import { createResourceAccessService } from "@/shared/api/resource-access";
import type { ResourceAccess, ResourceAccessRequestItem, ResourceAccessResult } from "@/shared/api/resources";

function access(resourceId: string, overrides: Partial<ResourceAccess> = {}): ResourceAccess {
    const now = Date.now();
    return {
        resourceId,
        requestedVariant: "original",
        actualVariant: "original",
        url: `https://cdn.example.com/${resourceId}?sign=1`,
        delivery: "origin",
        issuedAt: new Date(now).toISOString(),
        expiresAt: new Date(now + 60_000).toISOString(),
        refreshAt: new Date(now + 30_000).toISOString(),
        revision: "r1",
        ...overrides,
    };
}

function storageKey(id: string) {
    return `resource:${id}`;
}

describe("shared/api/resource-access", () => {
    beforeEach(() => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date("2026-01-01T00:00:00.000Z"));
    });

    afterEach(() => {
        vi.useRealTimers();
    });

    it("合批并在 16ms 窗口内对同一资源去重", async () => {
        const transport = vi.fn(async (items: ResourceAccessRequestItem[]): Promise<ResourceAccessResult[]> =>
            items.map((item) => ({ resourceId: item.resourceId, access: access(item.resourceId) })),
        );
        const service = createResourceAccessService({ transport, scope: () => "user-a" });

        const first = service.getAccess(storageKey("res-1"));
        const second = service.getAccess(storageKey("res-1"));
        const third = service.getAccess(storageKey("res-2"));

        expect(transport).not.toHaveBeenCalled();

        await vi.advanceTimersByTimeAsync(16);
        const [v1, v2, v3] = await Promise.all([first, second, third]);
        expect(v1.url).toContain("res-1");
        expect(v2.url).toBe(v1.url);
        expect(v3.url).toContain("res-2");
        expect(transport).toHaveBeenCalledTimes(1);
        expect(transport.mock.calls[0][0].map((item) => item.resourceId)).toEqual(["res-1", "res-2"]);
    });

    it("单批最多 100 条，剩余条目进入下一批", async () => {
        const transport = vi.fn(async (items: ResourceAccessRequestItem[]): Promise<ResourceAccessResult[]> =>
            items.map((item) => ({ resourceId: item.resourceId, access: access(item.resourceId) })),
        );
        const service = createResourceAccessService({ transport, scope: () => "user-a" });
        const requests = Array.from({ length: 101 }, (_, index) => service.getAccess(storageKey(`res-${index}`)));

        await vi.advanceTimersByTimeAsync(16);
        expect(transport).toHaveBeenCalledTimes(1);
        expect(transport.mock.calls[0][0]).toHaveLength(100);

        await vi.advanceTimersByTimeAsync(16);
        expect(transport).toHaveBeenCalledTimes(2);
        expect(transport.mock.calls[1][0]).toHaveLength(1);
        await Promise.all(requests);
    });

    it("缓存命中与过期后重新请求，forceRefresh 可强制刷新", async () => {
        const transport = vi.fn(async (items: ResourceAccessRequestItem[]): Promise<ResourceAccessResult[]> =>
            items.map((item) => ({
                resourceId: item.resourceId,
                access: access(item.resourceId, {
                    expiresAt: new Date(Date.now() + 60_000).toISOString(),
                    refreshAt: new Date(Date.now() + 10_000).toISOString(),
                }),
            })),
        );
        const service = createResourceAccessService({ transport, scope: () => "user-a" });

        const first = service.getAccess(storageKey("res-1"));
        await vi.advanceTimersByTimeAsync(16);
        await first;
        expect(transport).toHaveBeenCalledTimes(1);

        const cached = service.getAccess(storageKey("res-1"));
        await expect(cached).resolves.toMatchObject({ resourceId: "res-1" });
        expect(transport).toHaveBeenCalledTimes(1);

        const forced = service.getAccess(storageKey("res-1"), "display", "original", "", { forceRefresh: true });
        await vi.advanceTimersByTimeAsync(16);
        await forced;
        expect(transport).toHaveBeenCalledTimes(2);

        vi.setSystemTime(new Date(Date.now() + 11_000));
        const expired = service.getAccess(storageKey("res-1"));
        await vi.advanceTimersByTimeAsync(16);
        await expired;
        expect(transport).toHaveBeenCalledTimes(3);
    });

    it("账号切换 clear 会拒绝未完成批次，并丢弃迟到响应且不写缓存", async () => {
        let resolveTransport!: (results: ResourceAccessResult[]) => void;
        let callCount = 0;
        const transport = vi.fn((items: ResourceAccessRequestItem[]): Promise<ResourceAccessResult[]> => {
            callCount += 1;
            if (callCount === 1) {
                return new Promise<ResourceAccessResult[]>((resolve) => {
                    resolveTransport = resolve;
                });
            }
            return Promise.resolve(items.map((item) => ({ resourceId: item.resourceId, access: access(item.resourceId) })));
        });
        const service = createResourceAccessService({ transport, scope: () => "user-a" });

        const pending = service.getAccess(storageKey("res-1"));
        const pendingAssertion = expect(pending).rejects.toMatchObject({ name: "AbortError" });
        await vi.advanceTimersByTimeAsync(16);
        expect(transport).toHaveBeenCalledTimes(1);

        service.clear();
        await pendingAssertion;
        resolveTransport([{ resourceId: "res-1", access: access("res-1") }]);
        await Promise.resolve();

        const afterClear = service.getAccess(storageKey("res-1"));
        await vi.advanceTimersByTimeAsync(16);
        await expect(afterClear).resolves.toMatchObject({ resourceId: "res-1" });
        expect(transport).toHaveBeenCalledTimes(2);
    });

    it("scope 变化后未显式 clear 的旧请求也会被判定失效", async () => {
        let currentScope = "user-a";
        let resolveTransport!: (results: ResourceAccessResult[]) => void;
        const transport = vi.fn(
            () =>
                new Promise<ResourceAccessResult[]>((resolve) => {
                    resolveTransport = resolve;
                }),
        );
        const service = createResourceAccessService({ transport, scope: () => currentScope });
        const pending = service.getAccess(storageKey("res-1"));
        const assertion = expect(pending).rejects.toMatchObject({ name: "AbortError" });
        await vi.advanceTimersByTimeAsync(16);

        currentScope = "user-b";
        resolveTransport([{ resourceId: "res-1", access: access("res-1") }]);
        await assertion;
    });

    it("后端单项错误按原始错误消息拒绝，不产生缓存", async () => {
        const transport = vi.fn(async (): Promise<ResourceAccessResult[]> => [
            { resourceId: "res-1", error: { code: 403, reason: "forbidden", msg: "无权访问该资源" } },
        ]);
        const service = createResourceAccessService({ transport, scope: () => "user-a" });
        const pending = service.getAccess(storageKey("res-1"));
        const assertion = expect(pending).rejects.toThrow("无权访问该资源");
        await vi.advanceTimersByTimeAsync(16);
        await assertion;
    });

    it("瞬时传输失败做有限退避重试后成功", async () => {
        let calls = 0;
        const transport = vi.fn(async (items: ResourceAccessRequestItem[]): Promise<ResourceAccessResult[]> => {
            calls += 1;
            if (calls <= 2) throw new Error("network down");
            return items.map((item) => ({ resourceId: item.resourceId, access: access(item.resourceId) }));
        });
        const service = createResourceAccessService({
            transport,
            scope: () => "user-a",
            maxRetries: 2,
            retryBaseDelayMs: 150,
        });
        const pending = service.getAccess(storageKey("res-1"));

        await vi.advanceTimersByTimeAsync(16);
        expect(transport).toHaveBeenCalledTimes(1);
        await vi.advanceTimersByTimeAsync(150);
        expect(transport).toHaveBeenCalledTimes(2);
        await vi.advanceTimersByTimeAsync(300);
        expect(transport).toHaveBeenCalledTimes(3);
        await expect(pending).resolves.toMatchObject({ resourceId: "res-1" });
    });

    it("重试次数耗尽后按最后一次错误拒绝", async () => {
        const transport = vi.fn(async (): Promise<ResourceAccessResult[]> => {
            throw new Error("still down");
        });
        const service = createResourceAccessService({
            transport,
            scope: () => "user-a",
            maxRetries: 1,
            retryBaseDelayMs: 50,
        });
        const pending = service.getAccess(storageKey("res-1"));
        const assertion = expect(pending).rejects.toThrow("still down");

        await vi.advanceTimersByTimeAsync(16);
        await vi.advanceTimersByTimeAsync(50);
        await assertion;
        expect(transport).toHaveBeenCalledTimes(2);
    });

    it("非瞬时 API 错误不重试", async () => {
        const transport = vi.fn(async (): Promise<ResourceAccessResult[]> => {
            throw new ApiError("无权访问", 403, "forbidden");
        });
        const service = createResourceAccessService({
            transport,
            scope: () => "user-a",
            maxRetries: 2,
            retryBaseDelayMs: 50,
        });
        const pending = service.getAccess(storageKey("res-1"));
        const assertion = expect(pending).rejects.toThrow("无权访问");

        await vi.advanceTimersByTimeAsync(16);
        await assertion;
        expect(transport).toHaveBeenCalledTimes(1);
    });

    it("退避期间账号切换立即中止且不再发出重试请求", async () => {
        const transport = vi.fn(async (): Promise<ResourceAccessResult[]> => {
            throw new Error("temporary");
        });
        const service = createResourceAccessService({
            transport,
            scope: () => "user-a",
            maxRetries: 2,
            retryBaseDelayMs: 100,
        });
        const pending = service.getAccess(storageKey("res-1"));
        const assertion = expect(pending).rejects.toMatchObject({ name: "AbortError" });

        await vi.advanceTimersByTimeAsync(16);
        expect(transport).toHaveBeenCalledTimes(1);
        service.clear();
        await assertion;
        await vi.advanceTimersByTimeAsync(500);
        expect(transport).toHaveBeenCalledTimes(1);
    });
});
