// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { CanvasAssistantSession } from "@/shared/types/canvas";
import { createAssistantPanelStore } from "../agent/hooks/assistant-panel-store";
import {
    createApiCanvasAgentSession,
    normalizeAssistantSessions,
    projectSessionForStorage,
} from "../agent/core/canvas-agent-session";
import {
    applyServerRunEphemeralDelta,
    applyServerRunEvent,
    createServerRunMessageState,
    serverRunStateToMessagePatch,
} from "../agent/core/server-events";
import { useCanvasAssistantSessionActions } from "./use-canvas-assistant-session-actions";

vi.mock("@/features/canvas", () => ({
    flushCanvasStorePersistence: vi.fn().mockResolvedValue(undefined),
}));

describe("useCanvasAssistantSessionActions 流式打字机与落盘零双拼隔离", () => {
    it("agent_delta 推送时内存态保留实时递增 text 与 reasoning，经过 projectSessionForStorage 落盘恢复再收 message_end 零双拼", () => {
        const panelStore = createAssistantPanelStore("api");
        const baseSession = createApiCanvasAgentSession("sess-stream");
        baseSession.runId = "run-1";
        baseSession.messages = [
            { id: "u-1", role: "user", text: "写一段分镜" },
            { id: "a-1", role: "assistant", text: "", committedText: "", committedSegments: [], status: "thinking", runId: "run-1" },
        ];
        const sessionsRef = { current: [baseSession] as CanvasAssistantSession[] };
        const activeSessionIdRef = { current: "sess-stream" as string | null };
        const onSessionsChange = vi.fn((next: CanvasAssistantSession[]) => {
            sessionsRef.current = next;
        });

        const { result } = renderHook(() => useCanvasAssistantSessionActions({
            panelStore,
            appMessage: { warning: vi.fn() },
            mode: "api",
            activeSession: sessionsRef.current[0] || null,
            sessionsRef,
            activeSessionIdRef,
            selectedNodeKey: "",
            onSessionsChange,
        }));

        // 1. 模拟服务端先后推送两条 agent_delta（含思考与正文增量）
        let runState = createServerRunMessageState({ runId: "run-1", status: "thinking" });
        runState = applyServerRunEphemeralDelta(runState, { runId: "run-1", messageId: "m-1", kind: "reasoning", delta: "先构思镜头" });
        runState = applyServerRunEphemeralDelta(runState, { runId: "run-1", messageId: "m-1", kind: "text", delta: "第一镜：" });

        act(() => {
            result.current.updateMessage("sess-stream", "a-1", serverRunStateToMessagePatch(runState));
        });

        const afterFirstDelta = sessionsRef.current[0]!.messages[1]!;
        expect(afterFirstDelta.text).toBe("第一镜：");
        expect(afterFirstDelta.committedText).toBe("");
        expect(afterFirstDelta.activityTimeline?.some((seg) => seg.kind === "reasoning" && seg.text === "先构思镜头")).toBe(true);

        runState = applyServerRunEphemeralDelta(runState, { runId: "run-1", messageId: "m-1", kind: "text", delta: "霓虹雨夜" });
        act(() => {
            result.current.updateMessage("sess-stream", "a-1", serverRunStateToMessagePatch(runState));
        });

        const inMemoryMsg = sessionsRef.current[0]!.messages[1]!;
        expect(inMemoryMsg.text).toBe("第一镜：霓虹雨夜");
        expect(inMemoryMsg.committedText).toBe("");

        // 2. 模拟落盘投影：只存储 committedText（""），隔离未提交的临时打字机文本
        const persisted = projectSessionForStorage(sessionsRef.current[0]!);
        expect(persisted.messages[1]!.text).toBe("");
        expect(persisted.messages[1]!.committedText).toBe("");

        // 3. 模拟页面刷新从本地/云端恢复后再收到权威 message_end：正文精确为一份，绝不双拼
        const [restored] = normalizeAssistantSessions(JSON.parse(JSON.stringify([persisted])));
        const restoredMsg = restored!.messages[1]!;
        let resumedState = createServerRunMessageState({
            runId: "run-1",
            text: restoredMsg.text,
            committedText: restoredMsg.committedText,
            committedSegments: restoredMsg.committedSegments,
            status: "running",
        });
        resumedState = applyServerRunEvent(resumedState, {
            runId: "run-1",
            sequence: 1,
            kind: "message_end",
            payload: { messageId: "m-1", text: "第一镜：霓虹雨夜", reasoning: "先构思镜头" },
        });

        expect(resumedState.text).toBe("第一镜：霓虹雨夜");
        expect(resumedState.committedText).toBe("第一镜：霓虹雨夜");
    });
});
