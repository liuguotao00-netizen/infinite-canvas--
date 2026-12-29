import type { EventSourceMessage } from "eventsource-parser";

import { requestResponse } from "@/shared/api/client";
import { readSSEStream } from "@/shared/api/sse-stream";
import { mergeAbortSignals } from "@/shared/lib/abort";
import { safeRandomUUID } from "@/shared/lib/safe-random-uuid";

export type CodexConnection = { endpoint: string; token: string };
export type CodexRpcEvent = {
    id?: string | number;
    generation: number;
    method: string;
    params: Record<string, unknown> & {
        threadId?: string; turnId?: string; itemId?: string; delta?: string; summaryIndex?: number; contentIndex?: number;
        tokenUsage?: { last: { totalTokens: number }; modelContextWindow: number | null };
        item?: { id: string; type: string; text?: string; summary?: string[]; content?: string[] };
        suggestions?: string[];
        turn?: { id: string; status: string; error?: { message: string } };
    };
};
export type CodexToolEvent = { requestId: string; source: "codex" | "external"; generation: number; name: string; arguments: Record<string, unknown> };
export type CodexModel = {
    model: string; displayName: string; defaultReasoningEffort: string; isDefault: boolean;
    supportedReasoningEfforts: Array<{ reasoningEffort: string; description: string }>;
};
export function normalizeCodexEndpoint(endpoint: string) {
    try {
        const url = new URL(endpoint);
        if (url.protocol !== "http:" || !["127.0.0.1", "localhost"].includes(url.hostname) || url.username || url.password || url.pathname !== "/" || url.search || url.hash) throw new Error();
        return url.origin;
    } catch { throw new Error("本地 Agent 地址必须为 http://127.0.0.1:端口"); }
}
function formatCodexFetchError(error: unknown, fallback: string): Error {
    const raw = error instanceof Error ? error.message : String(error || "");
    if (/failed to fetch|networkerror|load failed/i.test(raw)) {
        const origin = typeof window !== "undefined" && window.location?.origin ? window.location.origin : "";
        const originHint = origin
            ? `若本地 Agent 已启动仍被浏览器拦截，请使用 --origin ${origin} 参数重启本地服务`
            : "若本地 Agent 已启动仍被浏览器拦截，请检查启动参数中的 --origin 是否与当前页面域名一致";
        return new Error(`${fallback}（${originHint}）`);
    }
    return error instanceof Error ? error : new Error(fallback);
}

export async function readCodexAgentConfig(endpoint: string): Promise<{ url: string; hasToken: boolean }> {
    const url = normalizeCodexEndpoint(endpoint);
    let response: Response;
    try { response = await requestResponse(url + "/config", { timeoutMs: 5_000 }); }
    catch (error) { throw formatCodexFetchError(error, "未连接到本地 Agent，请先启动服务，再使用插件自动连接"); }
    const result = await response.json();
    if (!response.ok) throw new Error(result.error || "无法读取本地 Agent 状态");
    return result;
}
export function createCodexAgentClient(
    connection: CodexConnection,
    canvasId: string,
    tools: unknown[],
    handlers: { rpc: (event: CodexRpcEvent) => void; tool: (event: CodexToolEvent) => void; cancelTool: (requestId: string) => void; ready: () => Promise<void>; error: (error: Error) => void },
) {
    const clientId = safeRandomUUID();
    const endpoint = normalizeCodexEndpoint(connection.endpoint);
    const lifetime = new AbortController();
    let codexGeneration = 0;
    let serviceId = "";
    let sseConnected = false;
    let failed = false;
    const syncCodexGeneration = (generation: number, message: string) => {
        if (!(generation > codexGeneration)) return;
        const previous = codexGeneration;
        codexGeneration = generation;
        handlers.rpc({ generation: previous, method: "bridge/disconnected", params: { message } });
    };
    const request = async <T>(path: string, body: Record<string, unknown>): Promise<T> => {
        const response = await requestResponse(endpoint + path, {
            method: "POST",
            headers: { "content-type": "application/json", "x-canvas-agent-token": connection.token },
            body: JSON.stringify({ clientId, ...body }),
            signal: path === "/rpc" ? lifetime.signal : mergeAbortSignals(lifetime.signal, AbortSignal.timeout(30_000)),
        });
        const result = await response.json();
        if (path === "/rpc") syncCodexGeneration(Number(response.headers.get("x-canvas-agent-generation")), result?.error || "Codex 连接已断开");
        if (!response.ok && !(path === "/result" && response.status === 409)) throw new Error(result.error || result.msg || "本地 Codex 请求失败");
        return result as T;
    };
    const rpc = async <T>(method: string, params: Record<string, unknown> = {}): Promise<T> => {
        const generation = codexGeneration;
        let result: T | undefined;
        try { result = await request<T>("/rpc", { method, params, generation }); }
        catch (error) { if (generation === codexGeneration) throw error; }
        if (generation !== codexGeneration) throw new DOMException("Codex 请求已停止", "AbortError");
        return result as T;
    };
    const fail = (error: unknown) => {
        sseConnected = false;
        if (failed || lifetime.signal.aborted) return;
        failed = true;
        handlers.error(formatCodexFetchError(error, "本地 Agent 连接已断开，请检查服务和连接配置"));
    };
    const handleSseMessage = (message: EventSourceMessage) => {
        if (!message.data) return;
        try {
            if (message.event === "rpc") {
                const event = JSON.parse(message.data) as CodexRpcEvent;
                if (event.generation !== codexGeneration) return;
                if (event.method === "bridge/disconnected") syncCodexGeneration(event.generation + 1, String(event.params?.message || "Codex 连接已断开"));
                else handlers.rpc({ ...event, params: event.params || {} });
                return;
            }
            if (message.event === "tool") {
                const event = JSON.parse(message.data) as CodexToolEvent;
                if (event.source === "external" || event.generation === codexGeneration) handlers.tool(event);
                return;
            }
            if (message.event === "tool-cancel") {
                const { requestId } = JSON.parse(message.data) as { requestId: string };
                handlers.cancelTool(requestId);
            }
        } catch (error) {
            fail(error);
        }
    };

    // 使用 fetch + x-canvas-agent-token 请求头建连 SSE，禁止在 URL query 暴露敏感连接 Token。
    void (async () => {
        try {
            const response = await requestResponse(endpoint + "/events?" + new URLSearchParams({ clientId }), {
                method: "GET",
                headers: {
                    Accept: "text/event-stream",
                    "x-canvas-agent-token": connection.token,
                },
                signal: lifetime.signal,
            });
            if (!response.ok || !response.body) {
                const payload = (await response.json().catch(() => null)) as { error?: string } | null;
                throw new Error(payload?.error || "本地 Agent 连接已断开，请检查服务和连接配置");
            }
            sseConnected = true;
            void request<{ serviceId: string }>("/connect", { canvasId, tools, videoMedia: true })
                .then((result) => {
                    serviceId = result.serviceId;
                    return handlers.ready();
                })
                .catch(fail);

            await readSSEStream(response, {
                signal: lifetime.signal,
                onEvent: handleSseMessage,
            });
            if (!lifetime.signal.aborted) {
                fail(new Error("本地 Agent 连接已断开，请检查服务和连接配置"));
            }
        } catch (error) {
            if (!lifetime.signal.aborted) {
                fail(error instanceof Error ? error : new Error("本地 Agent 连接已断开，请检查服务和连接配置"));
            }
        }
    })();

    return {
        rpc,
        uploadVideo: (requestId: string, video: Blob | string, signal: AbortSignal) => {
            const remote = typeof video === "string";
            const path = remote ? "/result" : "/result?" + new URLSearchParams({ clientId, requestId });
            return requestResponse(endpoint + path, {
                method: "POST",
                headers: { "content-type": remote ? "application/json" : "application/octet-stream", "x-canvas-agent-token": connection.token },
                body: remote ? JSON.stringify({ clientId, requestId, videoUrl: video }) : video,
                signal,
            });
        },
        stop: () => { codexGeneration += 1; return rpc("bridge/stop"); },
        get serviceId() { return serviceId; },
        reply: (event: CodexRpcEvent, result?: unknown, error?: { code: number; message: string }) => request("/reply", { id: event.id, generation: event.generation, result, error }),
        result: (requestId: string, result?: unknown, error?: string) => request("/result", { requestId, result, error }),
        connected: () => sseConnected && !lifetime.signal.aborted,
        signal: lifetime.signal,
        close: () => { sseConnected = false; lifetime.abort(); },
    };
}
