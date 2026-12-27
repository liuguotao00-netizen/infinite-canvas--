import { describe, expect, it } from "vitest";

import { readSSEStream } from "./sse-stream";

function createChunkedResponse(chunks: string[]) {
    const encoder = new TextEncoder();
    const stream = new ReadableStream<Uint8Array>({
        start(controller) {
            for (const chunk of chunks) {
                controller.enqueue(encoder.encode(chunk));
            }
            controller.close();
        },
    });
    return new Response(stream, {
        status: 200,
        headers: { "content-type": "text/event-stream" },
    });
}

describe("shared/api/sse-stream 通用 SSE 读取器", () => {
    it("跨分块拼接并按 eventsource-parser 标准派发事件", async () => {
        const events: Array<{ event?: string; id?: string; data: string }> = [];
        const response = createChunkedResponse([
            "id: 1\nevent: delta\ndata: {\"a\":",
            "1}\n\nevent: done\ndata: {\"ok\":true}\n\n",
        ]);
        await readSSEStream(response, {
            onEvent: (message) => {
                events.push({ event: message.event, id: message.id, data: message.data });
            },
        });
        expect(events).toEqual([
            { event: "delta", id: "1", data: '{"a":1}' },
            { event: "done", id: undefined, data: '{"ok":true}' },
        ]);
    });

    it("shouldStop 返回 true 时提前结束流消费", async () => {
        const events: string[] = [];
        let stopped = false;
        const response = createChunkedResponse([
            "event: first\ndata: 1\n\n",
            "event: second\ndata: 2\n\n",
        ]);
        await readSSEStream(response, {
            shouldStop: () => stopped,
            onEvent: (message) => {
                events.push(message.data);
                if (message.event === "first") stopped = true;
            },
        });
        expect(events).toEqual(["1"]);
    });

    it("已取消的 signal 立即抛 AbortError 并取消底层流", async () => {
        const controller = new AbortController();
        controller.abort();
        const response = createChunkedResponse(["data: hello\n\n"]);
        await expect(
            readSSEStream(response, {
                signal: controller.signal,
                onEvent: () => undefined,
            }),
        ).rejects.toMatchObject({ name: "AbortError" });
    });
});
