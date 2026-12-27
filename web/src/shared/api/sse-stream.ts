import { createParser, type EventSourceMessage } from "eventsource-parser";

import { ApiError, createAbortError, isAbortError, requestStream, type RawRequestOptions } from "@/shared/api/client";

type ReadSSEStreamOptions = {
    signal?: AbortSignal;
    onEvent: (message: EventSourceMessage) => void;
    /** 每次读取前检查是否已达业务终态；返回 true 时主动优雅结束流。 */
    shouldStop?: () => boolean;
};

/**
 * 唯一通用 SSE 响应流读取器（getReader + TextDecoder + eventsource-parser + abort 清理）：
 * - 统一所有 SSE 流的读取循环、分块解码、事件分帧与流关闭清理；
 * - 信号中断或消费方抛错时保证 cancel reader 并释放锁，不残留悬挂连接。
 */
export async function readSSEStream(response: Response, options: ReadSSEStreamOptions): Promise<void> {
    if (!response.body) {
        throw new ApiError("SSE 事件流不可用", 0);
    }
    if (options.signal?.aborted) {
        await response.body.cancel().catch(() => undefined);
        throw createAbortError();
    }

    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    const parser = createParser({ onEvent: options.onEvent });

    const onAbort = () => {
        void reader.cancel().catch(() => undefined);
    };
    options.signal?.addEventListener("abort", onAbort, { once: true });

    try {
        for (;;) {
            if (options.shouldStop?.() || options.signal?.aborted) break;
            const { done, value } = await reader.read();
            if (done) break;
            if (value?.byteLength) {
                parser.feed(decoder.decode(value, { stream: true }));
            }
        }
        if (!options.shouldStop?.() && !options.signal?.aborted) {
            const tail = decoder.decode();
            if (tail) parser.feed(tail);
            parser.reset({ consume: true });
        }
    } catch (error) {
        if (options.signal?.aborted || isAbortError(error)) throw createAbortError();
        throw error;
    } finally {
        options.signal?.removeEventListener("abort", onAbort);
        await reader.cancel().catch(() => undefined);
    }
}

type StreamSSEOptions = RawRequestOptions & {
    onOpen?: (response: Response) => void;
    onEvent: (message: EventSourceMessage) => void;
    shouldStop?: () => boolean;
    /** 非 2xx 响应的自定义错误构造（默认抛出 ApiError）。 */
    onResponseError?: (response: Response) => Promise<Error> | Error;
};

/** 发起 SSE 请求并消费整个事件流（统一经 shared/api/client 的 requestStream）。 */
export async function consumeSSEStream(url: string, options: StreamSSEOptions): Promise<void> {
    const { onOpen, onEvent, shouldStop, onResponseError, ...requestOptions } = options;
    const response = await requestStream(url, requestOptions);
    if (!response.ok) {
        if (onResponseError) throw await onResponseError(response);
        let message = `事件流连接失败（HTTP ${response.status}）`;
        try {
            const payload = (await response.json()) as { msg?: string; message?: string; error?: string };
            message = payload.msg || payload.message || payload.error || message;
        } catch {
            /* 非 JSON 错误体 */
        }
        throw new ApiError(message, response.status);
    }
    onOpen?.(response);
    await readSSEStream(response, { signal: requestOptions.signal ?? undefined, onEvent, shouldStop });
}
