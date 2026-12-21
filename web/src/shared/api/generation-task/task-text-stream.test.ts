import { describe, expect, it } from "vitest";

import { consumeTaskTextStream, createTaskTextStreamParser, type TaskTextStreamEvent } from "./task-text-stream";

function collect(chunks: string[], flush = false) {
    const parser = createTaskTextStreamParser();
    const events: TaskTextStreamEvent[] = [];
    chunks.forEach((chunk, index) => {
        consumeTaskTextStream(parser, chunk, (event) => events.push(event), flush && index === chunks.length - 1);
    });
    return { parser, events };
}

describe("task-text-stream（eventsource-parser 标准行为）", () => {
    it("按 SSE 空行分帧派发事件，跨 chunk 拼接完整事件", () => {
        const { events } = collect(['event: delta\ndata: {"text":"a"}\n', '\nevent: done\ndata: {"text":"b"}\n\n']);
        expect(events).toEqual([
            { event: "delta", data: { text: "a" } },
            { event: "done", data: { text: "b" } },
        ]);
    });

    it("未以空行闭合的尾部事件不会误派发，flush 后残留数据被清空", () => {
        const parser = createTaskTextStreamParser();
        const events: TaskTextStreamEvent[] = [];
        consumeTaskTextStream(parser, 'event: delta\ndata: {"text":"tail"}', (event) => events.push(event));
        expect(events).toEqual([]);
        consumeTaskTextStream(parser, "", (event) => events.push(event), true);
        expect(events).toEqual([]);
        // 残留 data 不会串入下一个事件。
        consumeTaskTextStream(parser, 'data: {"text":"next"}\n\n', (event) => events.push(event));
        expect(events).toEqual([{ event: "message", data: { text: "next" } }]);
    });

    it("空行结尾后追加下一事件可正常解析", () => {
        const { events } = collect(['event: delta\ndata: {"text":"tail"}\n\n', 'data: {"text":"ok"}\n\n']);
        expect(events).toEqual([
            { event: "delta", data: { text: "tail" } },
            { event: "message", data: { text: "ok" } },
        ]);
    });

    it("非 JSON data 在 drain 时抛业务错误", () => {
        const parser = createTaskTextStreamParser();
        parser.feed("data: not-json\n\n");
        expect(parser.error).toBeInstanceOf(Error);
        expect(() => parser.drain(() => undefined)).toThrow("任务文本流返回了无效数据");
    });

    it("忽略空 data 与注释行", () => {
        const { events } = collect([": keepalive\ndata:\n\nevent: ping\ndata: {\"ok\":true}\n\n"]);
        expect(events).toEqual([{ event: "ping", data: { ok: true } }]);
    });
});
