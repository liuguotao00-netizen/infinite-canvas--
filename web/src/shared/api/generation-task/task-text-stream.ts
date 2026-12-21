import { createParser, type EventSourceMessage } from "eventsource-parser";

/**
 * 文本任务 SSE 事件解析封装（基于 eventsource-parser）：
 * - 不再手写 `data:`/空行/多行字段解析；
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

export function createTaskTextStreamParser(): TaskTextStreamParser {
    const events: TaskTextStreamEvent[] = [];
    let parseError: Error | undefined;
    const parser = createParser({
        onEvent: (message: EventSourceMessage) => {
            if (!message.data) return;
            let parsed: unknown;
            try {
                parsed = JSON.parse(message.data);
            } catch {
                parseError = new Error("任务文本流返回了无效数据");
                return;
            }
            const numericId = message.id !== undefined && /^\d+$/.test(message.id) ? Number(message.id) : undefined;
            events.push({
                event: message.event || "message",
                ...(numericId !== undefined ? { id: numericId } : {}),
                data: parsed,
            });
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
