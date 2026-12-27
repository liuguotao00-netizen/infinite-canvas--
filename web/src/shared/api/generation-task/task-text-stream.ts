import { createParser, type EventSourceMessage } from "eventsource-parser";

import { consumeSSEStream } from "@/shared/api/sse-stream";

/**
 * 文本任务 SSE 事件解析与消费封装：
 * - 底层流读取统一复用 @/shared/api/sse-stream（getReader + TextDecoder + eventsource-parser + abort 清理）；
 * - 保留原有 `TaskTextStreamEvent` 输出结构（event/id/data 已 JSON.parse）；
 * - 遇到非 JSON data 时抛出业务错误，交由调用方兜底轮询收终态。
 */
export type TaskTextStreamEvent = {
    event: string;
    id?: number;
    data?: unknown;
};

type TaskTextStreamParser = {
    feed(chunk: string): void;
    flush(): void;
    drain(onEvent: (event: TaskTextStreamEvent) => void): void;
    error?: Error;
};

function parseTaskTextEventMessage(message: EventSourceMessage): TaskTextStreamEvent | null {
    if (!message.data) return null;
    let parsed: unknown;
    try {
        parsed = JSON.parse(message.data);
    } catch {
        throw new Error("任务文本流返回了无效数据");
    }
    const numericId = message.id !== undefined && /^\d+$/.test(message.id) ? Number(message.id) : undefined;
    return {
        event: message.event || "message",
        ...(numericId !== undefined ? { id: numericId } : {}),
        data: parsed,
    };
}

export function createTaskTextStreamParser(): TaskTextStreamParser {
    const events: TaskTextStreamEvent[] = [];
    let parseError: Error | undefined;
    const parser = createParser({
        onEvent: (message: EventSourceMessage) => {
            if (!message.data) return;
            try {
                const parsed = parseTaskTextEventMessage(message);
                if (parsed) events.push(parsed);
            } catch (error) {
                parseError = error instanceof Error ? error : new Error("任务文本流返回了无效数据");
            }
        },
    });
    const drain = (onEvent: (event: TaskTextStreamEvent) => void) => {
        if (parseError) {
            const error = parseError;
            parseError = undefined;
            throw error;
        }
        while (events.length) onEvent(events.shift()!);
    };
    return {
        feed: (chunk: string) => parser.feed(chunk),
        flush: () => parser.reset({ consume: true }),
        drain,
        get error() {
            return parseError;
        },
    };
}

/** 向解析器喂 chunk（flush 时消费残留）并派发已解析事件。 */
export function consumeTaskTextStream(
    parser: TaskTextStreamParser,
    chunk: string,
    onEvent: (event: TaskTextStreamEvent) => void,
    flush = false,
) {
    if (chunk) parser.feed(chunk);
    if (flush) parser.flush();
    parser.drain(onEvent);
}

/** 消费任务文本 SSE 事件流（统一经 shared/api/sse-stream 通用读取器）。 */
export async function streamTaskTextEvents(
    url: string,
    options: {
        signal?: AbortSignal;
        onEvent: (event: TaskTextStreamEvent) => void;
        shouldStop?: () => boolean;
    },
): Promise<void> {
    await consumeSSEStream(url, {
        signal: options.signal,
        shouldStop: options.shouldStop,
        onEvent: (message) => {
            const parsed = parseTaskTextEventMessage(message);
            if (parsed) options.onEvent(parsed);
        },
    });
}
