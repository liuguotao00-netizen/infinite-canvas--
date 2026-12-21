import assert from "node:assert/strict";
import { test } from "vitest";

import type { CanvasAssistantSession } from "@/shared/types/canvas";
import { hasActiveAssistantRun, pickRestoredChatSessions } from "./canvas-project-restore-helpers";

function session(id: string, status: "success" | "thinking" | "running", updatedAt: string): CanvasAssistantSession {
    return {
        id,
        title: id,
        messages: [{ id: "m1", role: "assistant", text: "", status }],
        agentState: { phase: "intake", approvedNodeIds: [], referenceNodeIds: [], pendingTaskIds: [], completedTaskIds: [] },
        protocolMessages: [],
        createdAt: updatedAt,
        updatedAt,
    };
}

test("Agent 运行中时保留内存会话", () => {
    const live = [session("live", "running", "2026-01-02T00:00:00.000Z")];
    const persisted = [session("persisted", "success", "2026-01-03T00:00:00.000Z")];
    assert.deepEqual(pickRestoredChatSessions(live, persisted), live);
});

test("无运行中 Agent 时选择更新时间更晚的一方", () => {
    const live = [session("live", "success", "2026-01-03T00:00:00.000Z")];
    const persisted = [session("persisted", "success", "2026-01-01T00:00:00.000Z")];
    assert.deepEqual(pickRestoredChatSessions(live, persisted), live);
    assert.deepEqual(pickRestoredChatSessions(persisted, live), live);
});

test("hasActiveAssistantRun 识别 thinking/running", () => {
    assert.equal(hasActiveAssistantRun([session("s", "thinking", "2026-01-01T00:00:00.000Z")]), true);
    assert.equal(hasActiveAssistantRun([session("s", "success", "2026-01-01T00:00:00.000Z")]), false);
});
