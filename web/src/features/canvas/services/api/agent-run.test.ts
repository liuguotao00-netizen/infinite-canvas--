import { beforeEach, describe, expect, test, vi } from "vitest";

const client = vi.hoisted(() => ({
    requestStream: vi.fn(),
    apiDelete: vi.fn(),
    apiPost: vi.fn(),
}));

vi.mock("@/shared/api/client", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/shared/api/client")>();
    return {
        ...actual,
        requestStream: client.requestStream,
        apiDelete: (...args: unknown[]) => client.apiDelete(...args),
        apiPost: (...args: unknown[]) => client.apiPost(...args),
    };
});

import { ApiError } from "@/shared/api/client";
import {
    deleteCanvasAgentConversation,
    subscribeCanvasAgentRunEvents,
    undoAgentCanvasStep,
    type AgentEphemeralDelta,
    type AgentRunEvent,
    type AgentRunSnapshot,
} from "./agent-run";
import type { CanvasAgentProtocolIssue } from "@/shared/types/canvas-agent";

function streamResponse(chunks: string[]) {
    const encoder = new TextEncoder();
    const body = new ReadableStream<Uint8Array>({
        start(controller) {
            for (const chunk of chunks) controller.enqueue(encoder.encode(chunk));
            controller.close();
        },
    });
    return new Response(body, { status: 200, headers: { "Content-Type": "text/event-stream" } });
}

const snapshot = (status: string): AgentRunSnapshot => ({
    id: "run-1", projectId: "p1", conversationId: "c1", status: status as AgentRunSnapshot["status"],
    revision: 1, latestEventSeq: 1,
});

describe("agent-run SSE 订阅", () => {
    beforeEach(() => client.requestStream.mockReset());

    test("断线后携带 after/Last-Event-ID 指数退避重连并在终态停止", async () => {
        client.requestStream
            .mockResolvedValueOnce(streamResponse([
                "event: run_snapshot\ndata: " + JSON.stringify(snapshot("running")) + "\n\n",
                "id: 1\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 1, kind: "message_delta", payload: { messageId: "m1", delta: "a" } }) + "\n\n",
            ]))
            .mockResolvedValueOnce(streamResponse([
                "event: run_snapshot\ndata: " + JSON.stringify({ ...snapshot("completed"), latestEventSeq: 2 }) + "\n\n",
                "id: 2\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 2, kind: "run_completed", payload: { text: "done" } }) + "\n\n",
            ]));
        const events: AgentRunEvent[] = [];
        const snapshots: AgentRunSnapshot[] = [];
        await subscribeCanvasAgentRunEvents({
            runId: "run-1", after: 0,
            onEvent: (event) => events.push(event),
            onSnapshot: (value) => snapshots.push(value),
        });
        expect(client.requestStream).toHaveBeenCalledTimes(2);
        const firstUrl = String(client.requestStream.mock.calls[0]?.[0]);
        const secondUrl = String(client.requestStream.mock.calls[1]?.[0]);
        expect(firstUrl).toContain("/api/v1/agent/runs/run-1/events");
        expect(secondUrl).toContain("?after=1");
        const secondOptions = client.requestStream.mock.calls[1]?.[1] as { headers?: Record<string, string> };
        expect(secondOptions.headers?.["Last-Event-ID"]).toBe("1");
        expect(events.map((item) => item.sequence)).toEqual([1, 2]);
        expect(snapshots.map((item) => item.status)).toEqual(["running", "completed"]);
    });

    test("首字节前 404 不重连并返回错误", async () => {
        client.requestStream.mockResolvedValue(new Response(JSON.stringify({ msg: "Run 不存在" }), { status: 404, headers: { "Content-Type": "application/json" } }));
        await expect(subscribeCanvasAgentRunEvents({ runId: "missing" })).rejects.toThrow("Run 不存在");
        expect(client.requestStream).toHaveBeenCalledTimes(1);
    });

    test.each([400, 410])("首字节前 %d 永久错误立即停止而不重试 1000 次", async (status) => {
        client.requestStream.mockResolvedValue(new Response(JSON.stringify({ msg: "永久错误" }), { status, headers: { "Content-Type": "application/json" } }));
        await expect(subscribeCanvasAgentRunEvents({ runId: "run-1" })).rejects.toThrow("永久错误");
        expect(client.requestStream).toHaveBeenCalledTimes(1);
    });

    test("429 限流尊重 Retry-After 后重连并正常收尾", async () => {
        vi.useFakeTimers();
        try {
            client.requestStream
                .mockResolvedValueOnce(new Response(JSON.stringify({ msg: "限流" }), { status: 429, headers: { "Content-Type": "application/json", "Retry-After": "1" } }))
                .mockResolvedValueOnce(streamResponse([
                    "id: 1\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 1, kind: "run_completed", payload: { text: "ok" } }) + "\n\n",
                ]));
            const events: AgentRunEvent[] = [];
            const running = subscribeCanvasAgentRunEvents({ runId: "run-1", after: 0, onEvent: (event) => events.push(event) });
            await vi.advanceTimersByTimeAsync(3000);
            await running;
            expect(client.requestStream).toHaveBeenCalledTimes(2);
            expect(events.map((item) => item.kind)).toEqual(["run_completed"]);
        } finally {
            vi.useRealTimers();
        }
    });

    test("旧 tool_completed + waiting_approval 事件被拒绝并显式上报待核对，不进入 onEvent", async () => {
        client.requestStream.mockResolvedValueOnce(streamResponse([
            "id: 1\nevent: agent_event\ndata: " + JSON.stringify({
                runId: "run-1", sequence: 1, kind: "tool_completed",
                payload: { callId: "c1", name: "generate_image", result: { ok: false, code: "waiting_approval" } },
            }) + "\n\n",
            "event: run_snapshot\ndata: " + JSON.stringify({ ...snapshot("completed"), latestEventSeq: 1 }) + "\n\n",
        ]));
        const events: AgentRunEvent[] = [];
        const issues: CanvasAgentProtocolIssue[] = [];
        await subscribeCanvasAgentRunEvents({
            runId: "run-1", after: 0,
            onEvent: (event) => events.push(event),
            onInvalidEvent: (issue) => issues.push(issue),
        });
        expect(events).toEqual([]);
        expect(issues[0]).toMatchObject({ code: "invalid_event", sequence: 1, kind: "tool_completed", toolCallId: "c1", toolName: "generate_image" });
        expect(client.requestStream).toHaveBeenCalledTimes(1);
    });

    test("事件序列缺口不推进游标并回读补齐", async () => {
        vi.useFakeTimers();
        try {
            client.requestStream
                .mockResolvedValueOnce(streamResponse([
                    "id: 2\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 2, kind: "message_delta", payload: { messageId: "m1", delta: "b" } }) + "\n\n",
                ]))
                .mockResolvedValueOnce(streamResponse([
                    "id: 1\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 1, kind: "message_delta", payload: { messageId: "m1", delta: "a" } }) + "\n\n",
                    "id: 2\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 2, kind: "message_delta", payload: { messageId: "m1", delta: "b" } }) + "\n\n",
                    "event: run_snapshot\ndata: " + JSON.stringify({ ...snapshot("completed"), latestEventSeq: 2 }) + "\n\n",
                ]));
            const events: AgentRunEvent[] = [];
            const gaps: Array<{ expected: number; received: number }> = [];
            const running = subscribeCanvasAgentRunEvents({
                runId: "run-1", after: 0,
                onEvent: (event) => events.push(event),
                onSequenceGap: (gap) => gaps.push(gap),
            });
            await vi.advanceTimersByTimeAsync(2000);
            await running;
            expect(gaps).toEqual([{ expected: 1, received: 2 }]);
            expect(events.map((item) => item.sequence)).toEqual([2, 1, 2]);
            expect(client.requestStream).toHaveBeenCalledTimes(2);
            expect(String(client.requestStream.mock.calls[1]?.[0])).not.toContain("after=");
        } finally {
            vi.useRealTimers();
        }
    });
});

describe("deleteCanvasAgentConversation", () => {
    beforeEach(() => client.apiDelete.mockReset());

    test("按编码后的会话 ID 与 projectId 调用 DELETE 接口且不再携带 sessionVersion", async () => {
        client.apiDelete.mockResolvedValue({ projectId: "p/1", conversationId: "conv/a", deletedRuns: 2 });
        const result = await deleteCanvasAgentConversation("p/1", "conv/a");
        expect(client.apiDelete).toHaveBeenCalledWith("/api/v1/agent/conversations/conv%2Fa?projectId=p%2F1", undefined);
        expect(result).toEqual({ projectId: "p/1", conversationId: "conv/a", deletedRuns: 2 });
    });

    test("透传 signal 且删除失败时抛出错误不静默成功", async () => {
        const controller = new AbortController();
        client.apiDelete.mockRejectedValueOnce(new Error("删除会话失败"));
        await expect(deleteCanvasAgentConversation("p1", "conv-1", controller.signal)).rejects.toThrow("删除会话失败");
        expect(client.apiDelete).toHaveBeenCalledWith("/api/v1/agent/conversations/conv-1?projectId=p1", controller.signal);
    });
});

describe("undoAgentCanvasStep", () => {
    const validHash = "b".repeat(64);
    const nextHash = "c".repeat(64);

    beforeEach(() => client.apiPost.mockReset());

    test("按编码后的 runId 请求 POST /agent/runs/:id/undo 并严格校验响应体", async () => {
        const controller = new AbortController();
        const response = {
            accepted: true,
            canvasId: "canvas-1",
            stepId: "step-1",
            snapshotHash: nextHash,
            revision: 12,
        };
        client.apiPost.mockResolvedValueOnce(response);

        const result = await undoAgentCanvasStep(
            "run/1",
            { stepId: "step-1", expectedSnapshotHash: validHash, reason: "恢复上一步" },
            controller.signal,
        );
        expect(client.apiPost).toHaveBeenCalledWith(
            "/api/v1/agent/runs/run%2F1/undo",
            { stepId: "step-1", expectedSnapshotHash: validHash, reason: "恢复上一步" },
            controller.signal,
        );
        expect(result).toEqual(response);
    });

    test("响应格式不合契约时拒绝，409 冲突 ApiError 原样透传", async () => {
        client.apiPost.mockResolvedValueOnce({ accepted: true, canvasId: "canvas-1", stepId: "step-1", snapshotHash: "bad", revision: 1 });
        await expect(undoAgentCanvasStep("run-1", { stepId: "step-1", expectedSnapshotHash: validHash })).rejects.toThrow(/响应格式无效/);

        const conflict = new ApiError("画布已有后续变更", 409, "canvas_snapshot_conflict");
        client.apiPost.mockRejectedValueOnce(conflict);
        await expect(undoAgentCanvasStep("run-1", { stepId: "step-1", expectedSnapshotHash: validHash })).rejects.toBe(conflict);
    });
});

describe("agent-run SSE 游标与终态语义", () => {
    beforeEach(() => client.requestStream.mockReset());

    test("终态快照先到不提前停止，继续消费剩余正文至终态水位", async () => {
        client.requestStream.mockResolvedValueOnce(streamResponse([
            "event: run_snapshot\ndata: " + JSON.stringify({ ...snapshot("completed"), latestEventSeq: 2 }) + "\n\n",
            "id: 1\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 1, kind: "message_delta", payload: { messageId: "m1", delta: "正文" } }) + "\n\n",
            "id: 2\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 2, kind: "run_completed", payload: { text: "正文" } }) + "\n\n",
        ]));
        const events: AgentRunEvent[] = [];
        const snapshots: AgentRunSnapshot[] = [];
        await subscribeCanvasAgentRunEvents({
            runId: "run-1", after: 0,
            onEvent: (event) => events.push(event),
            onSnapshot: (value) => snapshots.push(value),
        });
        expect(client.requestStream).toHaveBeenCalledTimes(1);
        expect(snapshots).toHaveLength(1);
        expect(events.map((item) => item.sequence)).toEqual([1, 2]);
    });

    test("紧邻游标的可信坏事件同步游标并跳过坏载荷，不重复应用后续事件", async () => {
        client.requestStream.mockResolvedValueOnce(streamResponse([
            "id: 1\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 1, kind: "context_usage", payload: { tokens: 1, contextWindow: 128000 } }) + "\n\n",
            "id: 2\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 2, kind: "message_delta", payload: { messageId: "m1", delta: "ok" } }) + "\n\n",
            "event: run_snapshot\ndata: " + JSON.stringify({ ...snapshot("completed"), latestEventSeq: 2 }) + "\n\n",
        ]));
        const events: AgentRunEvent[] = [];
        const issues: CanvasAgentProtocolIssue[] = [];
        await subscribeCanvasAgentRunEvents({
            runId: "run-1", after: 0,
            onEvent: (event) => events.push(event),
            onInvalidEvent: (issue) => issues.push(issue),
        });
        expect(issues[0]).toMatchObject({ code: "invalid_event", sequence: 1, kind: "context_usage" });
        expect(events.map((item) => item.sequence)).toEqual([2]);
        expect(client.requestStream).toHaveBeenCalledTimes(1);
    });

    test("其他 Run 的事件身份不可信时不推进游标", async () => {
        client.requestStream.mockResolvedValueOnce(streamResponse([
            "id: 1\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-other", sequence: 1, kind: "message_delta", payload: { messageId: "m1", delta: "x" } }) + "\n\n",
            "event: run_snapshot\ndata: " + JSON.stringify({ ...snapshot("completed"), latestEventSeq: 0 }) + "\n\n",
        ]));
        const events: AgentRunEvent[] = [];
        const issues: CanvasAgentProtocolIssue[] = [];
        await subscribeCanvasAgentRunEvents({
            runId: "run-1", after: 0,
            onEvent: (event) => events.push(event),
            onInvalidEvent: (issue) => issues.push(issue),
        });
        expect(events).toEqual([]);
        expect(issues[0]?.code).toBe("invalid_event");
    });

    test("收到含 projection 的快照后按 watermark 续发不触发虚假缺口重连，且连续回放不丢正文", async () => {
        const projectionSnapshot = {
            ...snapshot("running"),
            latestEventSeq: 5,
            projection: { version: 2, eventWatermark: 5, tools: [], waitingCall: null, contextUsage: [] },
        };
        client.requestStream.mockResolvedValueOnce(streamResponse([
            "event: run_snapshot\ndata: " + JSON.stringify(projectionSnapshot) + "\n\n",
            "id: 6\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 6, kind: "run_completed", payload: { text: "续发完成" } }) + "\n\n",
        ]));
        const events: AgentRunEvent[] = [];
        const gaps: Array<{ expected: number; received: number }> = [];
        await subscribeCanvasAgentRunEvents({
            runId: "run-1", after: 0,
            onEvent: (event) => events.push(event),
            onSequenceGap: (gap) => gaps.push(gap),
        });
        expect(gaps).toEqual([]);
        expect(events.map((item) => item.sequence)).toEqual([6]);
        expect(client.requestStream).toHaveBeenCalledTimes(1);

        // 若服务端按传统游标连续回放 seq=1..2，则完整保留正文不跳号。
        client.requestStream.mockResolvedValueOnce(streamResponse([
            "event: run_snapshot\ndata: " + JSON.stringify({
                ...snapshot("completed"),
                latestEventSeq: 2,
                projection: { version: 2, eventWatermark: 2, tools: [], waitingCall: null, contextUsage: [] },
            }) + "\n\n",
            "id: 1\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 1, kind: "message_delta", payload: { messageId: "m1", delta: "保留正文" } }) + "\n\n",
            "id: 2\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 2, kind: "run_completed", payload: { text: "保留正文" } }) + "\n\n",
        ]));
        const replayEvents: AgentRunEvent[] = [];
        await subscribeCanvasAgentRunEvents({
            runId: "run-1", after: 0,
            onEvent: (event) => replayEvents.push(event),
        });
        expect(replayEvents.map((item) => item.sequence)).toEqual([1, 2]);
    });

    test("event: agent_delta 经 Zod 校验后触发 onDelta 且绝不推进持久化游标", async () => {
        client.requestStream
            .mockResolvedValueOnce(streamResponse([
                "id: 1\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 1, kind: "message_start", payload: { messageId: "m1", role: "assistant" } }) + "\n\n",
                "event: agent_delta\ndata: " + JSON.stringify({ runId: "run-1", messageId: "m1", kind: "reasoning", delta: "思考中" }) + "\n\n",
                "event: agent_delta\ndata: " + JSON.stringify({ runId: "run-1", messageId: "m1", kind: "text", delta: "半句" }) + "\n\n",
                // 非法/跨 Run 的 agent_delta 必须丢弃且不进入 onDelta
                "event: agent_delta\ndata: " + JSON.stringify({ runId: "run-other", messageId: "m1", kind: "text", delta: "篡改" }) + "\n\n",
                "event: agent_delta\ndata: " + JSON.stringify({ runId: "run-1", messageId: "m1", kind: "invalid_kind", delta: "坏帧" }) + "\n\n",
            ]))
            .mockResolvedValueOnce(streamResponse([
                "id: 2\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 2, kind: "message_end", payload: { messageId: "m1", text: "完整正文", reasoning: "完整思考" } }) + "\n\n",
                "id: 3\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 3, kind: "run_completed", payload: { text: "完整正文" } }) + "\n\n",
            ]));

        const deltas: AgentEphemeralDelta[] = [];
        const events: AgentRunEvent[] = [];
        const issues: CanvasAgentProtocolIssue[] = [];
        await subscribeCanvasAgentRunEvents({
            runId: "run-1",
            after: 0,
            onDelta: (delta) => deltas.push(delta),
            onEvent: (event) => events.push(event),
            onInvalidEvent: (issue) => issues.push(issue),
        });

        expect(deltas).toEqual([
            { runId: "run-1", messageId: "m1", kind: "reasoning", delta: "思考中" },
            { runId: "run-1", messageId: "m1", kind: "text", delta: "半句" },
        ]);
        expect(issues).toEqual([]);
        expect(client.requestStream).toHaveBeenCalledTimes(2);
        // 断线重连仍从持久化游标 1 续放（agent_delta 绝未推进游标）
        expect(String(client.requestStream.mock.calls[1]?.[0])).toContain("?after=1");
        const secondOptions = client.requestStream.mock.calls[1]?.[1] as { headers?: Record<string, string> };
        expect(secondOptions.headers?.["Last-Event-ID"]).toBe("1");
        expect(events.map((item) => item.sequence)).toEqual([1, 2, 3]);
    });

    test("终态后追加的 canvas_undone 事件在快照水位内完整消费不被提前截断", async () => {
        const hash = "d".repeat(64);
        client.requestStream.mockResolvedValueOnce(streamResponse([
            "event: run_snapshot\ndata: " + JSON.stringify({ ...snapshot("completed"), latestEventSeq: 2 }) + "\n\n",
            "id: 1\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 1, kind: "run_completed", payload: { text: "完成" } }) + "\n\n",
            "id: 2\nevent: agent_event\ndata: " + JSON.stringify({ runId: "run-1", sequence: 2, kind: "canvas_undone", payload: { canvasId: "p1", stepId: "c1", snapshotHash: hash, revision: 6 } }) + "\n\n",
        ]));
        const events: AgentRunEvent[] = [];
        await subscribeCanvasAgentRunEvents({
            runId: "run-1",
            after: 0,
            onEvent: (event) => events.push(event),
        });
        expect(events.map((item) => item.kind)).toEqual(["run_completed", "canvas_undone"]);
    });
});
