import { afterEach, describe, expect, test, vi } from "vitest";

const requestResponseMock = vi.fn();

vi.mock("@/shared/api/client", () => ({
    requestResponse: (...args: unknown[]) => requestResponseMock(...args),
}));

import { createCodexAgentClient } from "./codex-agent";

function createControllableStream() {
    let controller!: ReadableStreamDefaultController<Uint8Array>;
    const encoder = new TextEncoder();
    const stream = new ReadableStream<Uint8Array>({
        start(ctrl) {
            controller = ctrl;
        },
    });
    return {
        stream,
        push(text: string) {
            controller.enqueue(encoder.encode(text));
        },
        close() {
            controller.close();
        },
    };
}

describe("createCodexAgentClient（Header SSE）", () => {
    afterEach(() => {
        requestResponseMock.mockReset();
    });

    test("通过 x-canvas-agent-token 请求头建连 /events，绝不在 URL query 暴露 token", async () => {
        const sse = createControllableStream();
        const rpcEvents: unknown[] = [];
        const toolEvents: unknown[] = [];
        const cancelledTools: string[] = [];
        const ready = vi.fn(async () => undefined);
        const onError = vi.fn();

        requestResponseMock.mockImplementation(async (url: string, options?: RequestInit) => {
            if (url.includes("/events")) {
                return new Response(sse.stream, {
                    status: 200,
                    headers: { "content-type": "text/event-stream" },
                });
            }
            if (url.endsWith("/connect")) {
                return new Response(JSON.stringify({ serviceId: "svc-header-1" }), {
                    status: 200,
                    headers: { "content-type": "application/json" },
                });
            }
            throw new Error(`unexpected request: ${url} ${JSON.stringify(options)}`);
        });

        const client = createCodexAgentClient(
            { endpoint: "http://127.0.0.1:3210", token: "secret-token-value-123456" },
            "canvas-1",
            [],
            {
                rpc: (event) => rpcEvents.push(event),
                tool: (event) => toolEvents.push(event),
                cancelTool: (requestId) => cancelledTools.push(requestId),
                ready,
                error: onError,
            },
        );

        await vi.waitFor(() => expect(ready).toHaveBeenCalledTimes(1));
        expect(client.connected()).toBe(true);
        expect(client.serviceId).toBe("svc-header-1");

        const eventsCall = requestResponseMock.mock.calls.find(([url]) => String(url).includes("/events"));
        expect(eventsCall).toBeTruthy();
        const [eventsUrl, eventsInit] = eventsCall as [string, RequestInit];
        expect(eventsUrl).not.toContain("secret-token-value-123456");
        expect(eventsUrl).not.toContain("token=");
        expect((eventsInit.headers as Record<string, string>)["x-canvas-agent-token"]).toBe("secret-token-value-123456");
        expect((eventsInit.headers as Record<string, string>).Accept).toBe("text/event-stream");

        // 验证分片 SSE 事件可正常经 eventsource-parser 解析分发
        sse.push('event: rpc\ndata: {"generation":0,"method":"item/delta","params":{"delta":"你');
        sse.push('好"}}\n\n');
        sse.push('event: tool\ndata: {"requestId":"req-1","source":"codex","generation":0,"name":"get_canvas_summary","arguments":{}}\n\n');
        sse.push('event: tool-cancel\ndata: {"requestId":"req-1"}\n\n');

        await vi.waitFor(() => {
            expect(rpcEvents).toHaveLength(1);
            expect(toolEvents).toHaveLength(1);
            expect(cancelledTools).toEqual(["req-1"]);
        });
        expect(rpcEvents[0]).toMatchObject({ method: "item/delta", params: { delta: "你好" } });
        expect(onError).not.toHaveBeenCalled();

        client.close();
        expect(client.connected()).toBe(false);
        expect(client.signal.aborted).toBe(true);
    });
});
