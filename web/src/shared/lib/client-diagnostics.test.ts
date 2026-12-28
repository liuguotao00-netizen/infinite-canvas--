// @vitest-environment jsdom
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { HttpResponse, http } from "msw";
import { setupServer } from "msw/node";

import { apiGet } from "@/shared/api/client";
import {
    buildClientDiagnosticsReport,
    clearClientDiagnostics,
    downloadClientDiagnosticsReport,
    initializeClientDiagnostics,
    listClientDiagnostics,
    MAX_DIAGNOSTIC_EVENTS,
    recordClientDiagnostic,
    sanitizeDiagnosticUrl,
    submitClientDiagnosticsReport,
    subscribeClientDiagnostics,
    type ClientDiagnosticCategory,
    type ClientDiagnosticLevel,
} from "./client-diagnostics";

const server = setupServer();

describe("shared/lib/client-diagnostics", () => {
    let disposeDiagnostics: (() => void) | null = null;

    beforeAll(() => server.listen());
    afterAll(() => server.close());

    beforeEach(() => {
        server.resetHandlers();
        clearClientDiagnostics();
        disposeDiagnostics?.();
        disposeDiagnostics = null;
    });

    afterEach(() => {
        disposeDiagnostics?.();
        disposeDiagnostics = null;
        clearClientDiagnostics();
        vi.restoreAllMocks();
    });

    it("维护 300 条 FIFO 环形缓冲并保持订阅通知与快照引用语义", () => {
        const listener = vi.fn();
        const unsubscribe = subscribeClientDiagnostics(listener);
        const initialSnapshot = listClientDiagnostics();

        const total = MAX_DIAGNOSTIC_EVENTS + 20;
        for (let i = 1; i <= total; i += 1) {
            recordClientDiagnostic({
                level: "info" satisfies ClientDiagnosticLevel,
                category: "runtime" satisfies ClientDiagnosticCategory,
                message: `event-${i}`,
            });
        }

        const events = listClientDiagnostics();
        expect(events).not.toBe(initialSnapshot);
        expect(events).toHaveLength(MAX_DIAGNOSTIC_EVENTS);
        expect(events[0]?.message).toBe("event-21");
        expect(events[events.length - 1]?.message).toBe(`event-${total}`);
        expect(listener).toHaveBeenCalledTimes(total);

        // 无变更时保持快照引用一致（兼容 useSyncExternalStore）
        expect(listClientDiagnostics()).toBe(events);

        unsubscribe();
        clearClientDiagnostics();
        expect(listClientDiagnostics()).toHaveLength(0);
        expect(listener).toHaveBeenCalledTimes(total);
    });

    it("剥离 URL 的 userinfo / query / fragment 并截断 1500 字符堆栈与脱敏敏感凭据", () => {
        expect(sanitizeDiagnosticUrl("https://alice:s3cr3t@example.com/api/v1/files?token=abc&sig=xyz#section")).toBe(
            "https://example.com/api/v1/files",
        );
        expect(sanitizeDiagnosticUrl("/api/v1/tasks/123?X-Amz-Signature=secret#top")).toBe("/api/v1/tasks/123");

        const longStack = `Error at https://bob:pwd@cdn.example.com/a.js?token=secret123 Authorization: Bearer mySecretTokenValue123 ${"x".repeat(2000)}`;
        const event = recordClientDiagnostic({
            level: "error",
            category: "canvas",
            code: "node_render_error",
            route: "/canvas/proj-1?invite=secret-token",
            message: "渲染失败 password=supersecret /api/v1/x?token=abc",
            detail: longStack,
        });

        expect(event.route).toBe("/canvas/proj-1");
        expect(event.message).not.toContain("supersecret");
        expect(event.message).not.toContain("token=abc");
        expect(event.detail).toBeDefined();
        expect(event.detail!.length).toBeLessThanOrEqual(1500);
        expect(event.detail).not.toContain("bob:pwd");
        expect(event.detail).not.toContain("token=secret123");
        expect(event.detail).not.toContain("mySecretTokenValue123");

        const report = buildClientDiagnosticsReport({
            projectId: "proj-1",
            route: "/canvas/proj-1?debug=1",
            context: {
                safeField: "ok",
                password: "raw-password",
                prompt: "user private prompt",
                cookie: "sid=123",
            },
        });
        expect(report.route).toBe("/canvas/proj-1");
        expect(report.context?.safeField).toBe("ok");
        expect(report.context?.password).toBe("[REDACTED]");
        expect(report.context?.prompt).toBe("[REDACTED]");
        expect(report.context?.cookie).toBe("[REDACTED]");
    });

    it("downloadClientDiagnosticsReport 导出命名规范 JSON 后立刻 revokeObjectURL", () => {
        recordClientDiagnostic({ level: "warning", category: "sync", code: "sync_retry", message: "同步重试中" });

        const createObjectURL = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:diag-test");
        const revokeObjectURL = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined);
        const clicked: Array<{ href: string; download: string }> = [];
        const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
            clicked.push({ href: this.href, download: this.download });
        });

        downloadClientDiagnosticsReport({ projectId: "proj-export", summary: "手工导出测试" });

        expect(createObjectURL).toHaveBeenCalledTimes(1);
        expect(clickSpy).toHaveBeenCalledTimes(1);
        expect(clicked[0]?.href).toBe("blob:diag-test");
        expect(clicked[0]?.download).toMatch(/^mfncanvas-diagnostics-\d{4}-\d{2}-\d{2}T.+\.json$/);
        expect(revokeObjectURL).toHaveBeenCalledWith("blob:diag-test");
    });

    it("submitClientDiagnosticsReport 按后端精确 DTO 契约 POST 上报并返回回执", async () => {
        recordClientDiagnostic({
            level: "error",
            category: "canvas",
            code: "node_render_error",
            projectId: "proj-42",
            nodeId: "node-9",
            message: "Canvas node boom",
        });

        const captured: { body: Record<string, unknown> | null } = { body: null };
        server.use(
            http.post("*/api/v1/diagnostics/client-reports", async ({ request }) => {
                captured.body = (await request.json()) as Record<string, unknown>;
                return HttpResponse.json(
                    {
                        code: 0,
                        data: {
                            id: "diag_001",
                            fingerprint: "a1b2c3d4e5f60708",
                            createdAt: "2026-12-27T12:00:00Z",
                        },
                        msg: "ok",
                    },
                    { status: 201 },
                );
            }),
        );

        const result = await submitClientDiagnosticsReport({
            projectId: "proj-42",
            route: "/canvas/proj-42?token=should-strip",
            summary: "画布节点渲染异常",
        });

        expect(result).toEqual({
            id: "diag_001",
            fingerprint: "a1b2c3d4e5f60708",
            createdAt: "2026-12-27T12:00:00Z",
        });
        expect(captured.body).not.toBeNull();
        expect(captured.body?.projectId).toBe("proj-42");
        expect(captured.body?.route).toBe("/canvas/proj-42");
        expect(captured.body?.summary).toBe("画布节点渲染异常");
        expect(Array.isArray(captured.body?.events)).toBe(true);
        expect((captured.body?.events as Array<Record<string, unknown>>)[0]?.nodeId).toBe("node-9");
    });

    it("initializeClientDiagnostics 幂等接入请求错误/慢请求且忽略取消与诊断上报自身防递归", async () => {
        disposeDiagnostics = initializeClientDiagnostics();
        // 第二次调用应幂等，不重复注册监听器
        const secondDispose = initializeClientDiagnostics();
        expect(secondDispose).toBe(disposeDiagnostics);

        server.use(
            http.get("*/api/v1/broken", () =>
                HttpResponse.json(
                    {
                        code: 1,
                        reason: "upstream_failed",
                        msg: "上游服务不可用",
                        requestId: "req-502",
                    },
                    { status: 502 },
                ),
            ),
            http.post("*/api/v1/diagnostics/client-reports", () =>
                HttpResponse.json({ code: 1, reason: "rate_limited", msg: "上报过于频繁" }, { status: 429 }),
            ),
        );

        await expect(apiGet("/api/v1/broken?secret=123")).rejects.toThrow("上游服务不可用");

        const controller = new AbortController();
        controller.abort();
        await expect(apiGet("/api/v1/broken", undefined, controller.signal)).rejects.toMatchObject({ name: "AbortError" });

        // 诊断上报端点自身失败不得递归写入环缓
        await expect(submitClientDiagnosticsReport({ summary: "触发 429" })).rejects.toThrow("上报过于频繁");

        const events = listClientDiagnostics();
        expect(events).toHaveLength(1);
        expect(events[0]).toMatchObject({
            level: "error",
            category: "request",
            code: "upstream_failed",
            httpStatus: 502,
            requestId: "req-502",
            route: "/api/v1/broken",
        });
    });

    it("采集 durationMs > 3000 的慢请求以及 window.error / unhandledrejection 事件", async () => {
        disposeDiagnostics = initializeClientDiagnostics();
        let now = 1000;
        vi.spyOn(performance, "now").mockImplementation(() => now);
        server.use(
            http.get("*/api/v1/slow-endpoint", () => {
                now += 3500;
                return HttpResponse.json({ code: 0, data: { ok: true }, msg: "ok" }, { headers: { "X-Request-ID": "req-slow-1" } });
            }),
        );

        await expect(apiGet<{ ok: boolean }>("/api/v1/slow-endpoint?token=hidden")).resolves.toEqual({ ok: true });

        window.dispatchEvent(
            new ErrorEvent("error", {
                message: "Unexpected failure",
                filename: "https://user:pass@cdn.example.com/app.js?token=abc",
                lineno: 12,
                colno: 34,
            }),
        );

        const events = listClientDiagnostics();
        expect(events).toHaveLength(2);
        expect(events[0]).toMatchObject({
            level: "warning",
            category: "request",
            code: "slow_request",
            httpStatus: 200,
            durationMs: 3500,
            requestId: "req-slow-1",
            route: "/api/v1/slow-endpoint",
        });
        expect(events[1]).toMatchObject({
            level: "error",
            category: "runtime",
            code: "window_error",
            message: "Unexpected failure",
        });
        expect(events[1]?.detail).toContain("https://cdn.example.com/app.js:12:34");
        expect(events[1]?.detail).not.toContain("token=abc");
        expect(events[1]?.detail).not.toContain("user:pass");
    });
});
