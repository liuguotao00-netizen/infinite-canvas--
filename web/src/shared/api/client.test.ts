import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { HttpResponse, http } from "msw";
import { setupServer } from "msw/node";

import { apiGet, ApiError, apiPost, refreshCookieSession, isAbortError, queryErrorMessage, registerSessionHandlers, requestBlob, requestJSON, requestStream, uploadWithProgress } from "./client";

const server = setupServer();

function envelope(body: unknown, status = 200) {
    return HttpResponse.json(body as Record<string, unknown>, { status });
}

describe("shared/api/client（msw 统一 HTTP mock）", () => {
    beforeAll(() => server.listen());
    afterAll(() => server.close());
    beforeEach(() => {
        registerSessionHandlers({});
        server.resetHandlers();
        localStorage.clear();
    });
    afterEach(() => {
        vi.restoreAllMocks();
    });

    it("refreshCookieSession 遇到 409 refresh_in_progress 时重试而不是判定会话失效", async () => {
        let calls = 0;
        server.use(
            http.post("/api/auth/refresh", () => {
                calls += 1;
                if (calls === 1) return envelope({ code: 1, reason: "refresh_in_progress", msg: "登录状态正在刷新，请稍后重试", retryable: true }, 409);
                return envelope({ code: 0, data: { id: "u1" }, msg: "ok" });
            }),
        );
        const onRefreshed = vi.fn();
        registerSessionHandlers({ onRefreshed });
        await refreshCookieSession();
        expect(calls).toBe(2);
        expect(onRefreshed).toHaveBeenCalledTimes(1);
    });

    it("isAbortError 识别 AbortSignal 取消错误并统一取消文案", async () => {
        expect(isAbortError(new DOMException("signal is aborted without reason", "AbortError"))).toBe(true);
        expect(isAbortError(Object.assign(new Error("signal is aborted without reason"), { name: "AbortError" }))).toBe(true);
        expect(isAbortError(new Error("signal is aborted without reason"))).toBe(true);
        expect(isAbortError(Object.assign(new Error("cancelled"), { name: "CancelledError" }))).toBe(true);
        expect(isAbortError(new Error("wrapped", { cause: new DOMException("aborted", "AbortError") }))).toBe(true);
        expect(isAbortError(new DOMException("The operation was aborted due to timeout", "TimeoutError"))).toBe(false);
        expect(isAbortError(new ApiError("客户端已取消", 499, "client_canceled"))).toBe(true);
        expect(isAbortError(new ApiError("客户端断连", 499))).toBe(true);
        expect(isAbortError(new ApiError("取消", 400, "client_canceled"))).toBe(true);
        expect(queryErrorMessage(new ApiError("客户端已取消", 499, "client_canceled"), "加载失败")).toBe("");
        expect(isAbortError(new ApiError("失败", 500))).toBe(false);
        expect(isAbortError(null)).toBe(false);
        expect(queryErrorMessage(new DOMException("signal is aborted without reason", "AbortError"), "加载失败")).toBe("");
        expect(queryErrorMessage(new ApiError("真实错误", 500), "加载失败")).toBe("真实错误");

        server.use(http.get("*/api/v1/canceled-499", () => envelope({ code: 1, reason: "client_canceled", msg: "请求已取消" }, 499)));
        await expect(apiGet("/api/v1/canceled-499")).rejects.toMatchObject({
            name: "AbortError",
            message: "请求已取消",
        });

        const controller = new AbortController();
        controller.abort();
        await expect(apiGet("/api/v1/aborted", undefined, controller.signal)).rejects.toMatchObject({
            name: "AbortError",
            message: "请求已取消",
        });

        vi.spyOn(globalThis, "fetch").mockRejectedValueOnce(new DOMException("signal is aborted without reason", "AbortError"));
        await expect(apiGet("/api/v1/aborted-by-browser")).rejects.toMatchObject({
            name: "AbortError",
            message: "请求已取消",
        });
    });

    it("同源 API 请求携带 Cookie 且不写入 Authorization", async () => {
        let seenAuthorization: string | null = "unset";
        server.use(
            http.get("*/api/v1/demo", ({ request }) => {
                seenAuthorization = request.headers.get("authorization");
                return HttpResponse.json({ ok: true });
            }),
        );

        await expect(requestJSON<{ ok: boolean }>("/api/v1/demo")).resolves.toEqual({ ok: true });
        expect(seenAuthorization).toBeNull();
    });

    it("401 使用 Cookie 刷新单飞并重试一次", async () => {
        let refreshCalls = 0;
        let demoCalls = 0;
        const onRefreshed = vi.fn();
        const onExpired = vi.fn();
        registerSessionHandlers({ onRefreshed, onExpired });
        server.use(
            http.post("*/api/auth/refresh", async () => {
                refreshCalls += 1;
                await new Promise((resolve) => setTimeout(resolve, 5));
                return envelope({ code: 0, data: { id: "user-1" } });
            }),
            http.get("*/api/v1/demo", () => {
                demoCalls += 1;
                if (demoCalls <= 2) return envelope({ code: 401, msg: "未登录" }, 401);
                return envelope({ code: 0, data: { value: "ok" } });
            }),
        );

        const [first, second] = await Promise.all([
            apiGet<{ value: string }>("/api/v1/demo"),
            apiGet<{ value: string }>("/api/v1/demo"),
        ]);

        expect(first.value).toBe("ok");
        expect(second.value).toBe("ok");
        expect(refreshCalls).toBe(1);
        expect(onRefreshed).toHaveBeenCalledTimes(1);
        expect(onExpired).not.toHaveBeenCalled();
    });

    it("显式 Authorization 的 401 不触发 Cookie 刷新或过期处理", async () => {
        const onExpired = vi.fn();
        const refresh = vi.fn();
        registerSessionHandlers({ onExpired });
        server.use(
            http.post("*/api/auth/refresh", () => {
                refresh();
                return envelope({ code: 0, data: {} });
            }),
            http.get("*/api/v1/machine", () => envelope({ code: 401, msg: "token 无效", reason: "unauthorized" }, 401)),
        );

        await expect(
            requestJSON("/api/v1/machine", { headers: { Authorization: "Bearer external-token" } }),
        ).rejects.toBeInstanceOf(ApiError);
        expect(refresh).not.toHaveBeenCalled();
        expect(onExpired).not.toHaveBeenCalled();
    });

    it("刷新阶段瞬时网络错误不注销本地会话", async () => {
        const onExpired = vi.fn();
        registerSessionHandlers({ onExpired });
        server.use(
            http.post("*/api/auth/refresh", () => HttpResponse.error()),
            http.get("*/api/v1/demo", () => envelope({ code: 401, msg: "未登录" }, 401)),
        );

        await expect(apiGet("/api/v1/demo")).rejects.toBeInstanceOf(ApiError);
        expect(onExpired).not.toHaveBeenCalled();
    });

    it("刷新失败通知会话过期但不自动 POST logout", async () => {
        const onExpired = vi.fn();
        const logout = vi.fn();
        registerSessionHandlers({ onExpired });
        server.use(
            http.post("*/api/auth/refresh", () => envelope({ code: 401, msg: "刷新失败" }, 401)),
            http.post("*/api/auth/logout", () => {
                logout();
                return envelope({ code: 0, data: true });
            }),
            http.get("*/api/v1/demo", () => envelope({ code: 401, msg: "未登录" }, 401)),
        );

        await expect(apiGet("/api/v1/demo")).rejects.toBeInstanceOf(ApiError);
        expect(onExpired).toHaveBeenCalledTimes(1);
        expect(logout).not.toHaveBeenCalled();
    });

    it("401 刷新后重试仍 401 时原样抛出重试响应，不重复刷新", async () => {
        let refreshCalls = 0;
        let demoCalls = 0;
        const onExpired = vi.fn();
        registerSessionHandlers({ onExpired });
        server.use(
            http.post("*/api/auth/refresh", () => {
                refreshCalls += 1;
                return envelope({ code: 0, data: { id: "user-1" } });
            }),
            http.get("*/api/v1/demo", () => {
                demoCalls += 1;
                return envelope({ code: 1, msg: "重试仍未登录", reason: "unauthorized" }, 401);
            }),
        );

        await expect(apiGet("/api/v1/demo")).rejects.toMatchObject({ status: 401, reason: "unauthorized", message: "重试仍未登录" });
        expect(refreshCalls).toBe(1);
        expect(demoCalls).toBe(2);
    });

    it("刷新请求返回 503 时抛出刷新错误而不是旧 401 响应", async () => {
        const onExpired = vi.fn();
        registerSessionHandlers({ onExpired });
        server.use(
            http.post("*/api/auth/refresh", () => envelope({ code: 1, msg: "认证服务暂不可用", reason: "unavailable", retryable: true }, 503)),
            http.get("*/api/v1/demo", () => envelope({ code: 1, msg: "未登录", reason: "unauthorized" }, 401)),
        );

        await expect(apiGet("/api/v1/demo")).rejects.toMatchObject({ status: 503, reason: "unavailable", retryable: true });
        expect(onExpired).not.toHaveBeenCalled();
    });

    it("/api/auth/me 允许 401 刷新，登录端点不触发刷新", async () => {
        let refreshCalls = 0;
        server.use(
            http.post("*/api/auth/refresh", () => {
                refreshCalls += 1;
                return envelope({ code: 0, data: { id: "user-1" } });
            }),
            http.get("*/api/auth/me", () => envelope({ code: 1, msg: "未登录", reason: "unauthorized" }, 401)),
            http.post("*/api/auth/login", () => envelope({ code: 1, msg: "账号或密码错误", reason: "invalid_credentials" }, 401)),
        );

        await expect(apiGet("/api/auth/me")).rejects.toMatchObject({ status: 401 });
        expect(refreshCalls).toBe(1);
        refreshCalls = 0;
        await expect(apiPost("/api/auth/login", { username: "a", password: "b" })).rejects.toMatchObject({ status: 401, reason: "invalid_credentials" });
        expect(refreshCalls).toBe(0);
    });

    it("响应体读取期间取消保留 AbortError 而不是转成 ApiError", async () => {
        const stream = new ReadableStream<Uint8Array>({
            pull(controller) {
                controller.error(new DOMException("signal is aborted", "AbortError"));
            },
        });
        vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(new Response(stream, { status: 200, headers: { "Content-Type": "application/json" } }));

        await expect(apiGet("/api/v1/abort-body")).rejects.toMatchObject({ name: "AbortError", message: "请求已取消" });
    });

    it("余额不足按顶层 reason 触发充值引导，不解析中文 msg", async () => {
        const onCreditInsufficient = vi.fn();
        const { registerCreditInsufficientHandler } = await import("./client");
        registerCreditInsufficientHandler(onCreditInsufficient);
        server.use(
            http.post("*/api/v1/pay", () => envelope({ code: 1, msg: "算力点不足", reason: "other_reason" }, 400)),
            http.post("*/api/v1/pay2", () => envelope({ code: 1, msg: "余额不足", reason: "insufficient_pool_credits" }, 402)),
        );
        await expect(apiPost("/api/v1/pay", {})).rejects.toMatchObject({ reason: "other_reason", retryable: false });
        expect(onCreditInsufficient).not.toHaveBeenCalled();
        await expect(apiPost("/api/v1/pay2", {})).rejects.toMatchObject({ reason: "insufficient_pool_credits", status: 402 });
        expect(onCreditInsufficient).toHaveBeenCalledTimes(1);
        registerCreditInsufficientHandler(null);
    });

    it("流式响应在消费完成前保持可用并正确释放", async () => {
        const encoder = new TextEncoder();
        server.use(
            http.get("*/api/v1/stream", () =>
                new HttpResponse(
                    new ReadableStream({
                        start(controller) {
                            controller.enqueue(encoder.encode("data: 1\n\n"));
                            controller.close();
                        },
                    }),
                    { status: 200, headers: { "Content-Type": "text/event-stream" } },
                ),
            ),
        );

        const response = await requestStream("/api/v1/stream");
        await expect(response.text()).resolves.toBe("data: 1\n\n");
    });

    it("CSRF 校验失败以 ApiError 抛出后端顶层 reason 信息", async () => {
        server.use(http.post("*/api/v1/demo", () => envelope({ code: 403, reason: "csrf_invalid", msg: "CSRF 校验失败", data: { errorCode: "legacy_ignored" } }, 403)));

        await expect(apiPost("/api/v1/demo", { a: 1 })).rejects.toMatchObject({
            name: "ApiError",
            status: 403,
            reason: "csrf_invalid",
            message: "CSRF 校验失败",
        });
    });

    it("requestBlob 返回二进制并在非 2xx 时抛出后端错误", async () => {
        server.use(
            http.get("*/api/v1/blob", () => new HttpResponse(new Uint8Array([1, 2, 3]), { status: 200 })),
            http.get("*/api/v1/missing", () => envelope({ code: 404, msg: "资源不存在", reason: "not_found" }, 404)),
        );

        const blob = await requestBlob("/api/v1/blob");
        expect(Array.from(new Uint8Array(await blob.arrayBuffer()))).toEqual([1, 2, 3]);
        await expect(requestBlob("/api/v1/missing")).rejects.toMatchObject({ status: 404, reason: "not_found", message: "资源不存在" });
    });

    it("uploadWithProgress 通过 XHR 携带 Cookie 并上报真实进度", async () => {
        const instances: FakeUploadXhr[] = [];
        class FakeUploadXhr {
            status = 200;
            statusText = "OK";
            response = new Blob([JSON.stringify({ code: 0, data: { ok: true } })]);
            withCredentials = false;
            responseType = "";
            upload: { onprogress: ((event: { lengthComputable: boolean; loaded: number; total: number }) => void) | null } = { onprogress: null };
            onload: (() => void) | null = null;
            onerror: (() => void) | null = null;
            onabort: (() => void) | null = null;
            ontimeout: (() => void) | null = null;
            opened: { method: string; url: string } | null = null;
            sent: FormData | null = null;
            aborted = false;
            constructor() { instances.push(this); }
            open(method: string, url: string) { this.opened = { method, url }; }
            setRequestHeader() { /* 测试不校验 multipart 头 */ }
            getAllResponseHeaders() { return "content-type: application/json\r\n"; }
            send(body: FormData) {
                this.sent = body;
                this.upload.onprogress?.({ lengthComputable: true, loaded: 50, total: 100 });
                this.onload?.();
            }
            abort() { this.aborted = true; }
        }
        vi.stubGlobal("XMLHttpRequest", FakeUploadXhr);
        const progress: number[] = [];
        const form = new FormData();
        form.append("file", new Blob(["hello"]), "hello.txt");

        const response = await uploadWithProgress("/api/v1/upload", form, { onProgress: (value) => progress.push(value) });

        expect(progress).toEqual([0, 0.5]);
        expect(response.status).toBe(200);
        expect(instances[0]?.withCredentials).toBe(true);
        expect(instances[0]?.opened).toEqual({ method: "POST", url: "/api/v1/upload" });
        expect(instances[0]?.responseType).toBe("blob");
        expect(instances[0]?.sent).toBe(form);
    });

    it("uploadWithProgress 刷新阶段瞬时网络错误不注销本地会话且不返回旧 401", async () => {
        const onExpired = vi.fn();
        registerSessionHandlers({ onExpired });
        class Fake401Xhr {
            status = 401;
            statusText = "Unauthorized";
            response = new Blob([JSON.stringify({ code: 401, msg: "未登录" })]);
            withCredentials = false;
            responseType = "";
            upload: { onprogress: ((event: { lengthComputable: boolean; loaded: number; total: number }) => void) | null } = { onprogress: null };
            onload: (() => void) | null = null;
            onerror: (() => void) | null = null;
            onabort: (() => void) | null = null;
            ontimeout: (() => void) | null = null;
            open() { /* noop */ }
            setRequestHeader() { /* noop */ }
            getAllResponseHeaders() { return "content-type: application/json\r\n"; }
            send() { this.onload?.(); }
            abort() { this.onabort?.(); }
        }
        vi.stubGlobal("XMLHttpRequest", Fake401Xhr);
        server.use(http.post("*/api/auth/refresh", () => HttpResponse.error()));

        const form = new FormData();
        form.append("file", new Blob(["hello"]), "hello.txt");
        await expect(uploadWithProgress("/api/v1/upload", form)).rejects.toBeInstanceOf(ApiError);
        expect(onExpired).not.toHaveBeenCalled();
    });
});
