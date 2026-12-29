import { describe, expect, it } from "vitest";

import type { ApiCanvasAssistantSession } from "@/shared/types/canvas";
import { projectSessionForStorage } from "./canvas-agent-session-storage";

describe("projectSessionForStorage", () => {
    it("豁免 status === 'error' 的 API 助手消息并保留错误文案，避免刷新后空白；同时过滤 ephemeral-reasoning-* 临时思考段", () => {
        const session: ApiCanvasAssistantSession = {
            id: "s-1",
            provider: "api",
            uiSchema: 3,
            title: "测试会话",
            createdAt: "2026-01-01T00:00:00Z",
            updatedAt: "2026-01-01T00:00:00Z",
            messages: [
                {
                    id: "m-running",
                    role: "assistant",
                    status: "running",
                    text: "已提交正文 + 临时流式尾巴",
                    committedText: "已提交正文",
                    activityTimeline: [
                        { kind: "reasoning", id: "r-committed", text: "已持久化思考" },
                        { kind: "reasoning", id: "ephemeral-reasoning-msg-1", text: "半截流式思考" },
                        { kind: "tool", id: "t-1", callId: "c-1" },
                    ],
                },
                {
                    id: "m-error",
                    role: "assistant",
                    status: "error",
                    text: "余额不足，请先充值",
                    committedText: "",
                    error: "余额不足，请先充值",
                    activityTimeline: [
                        { kind: "reasoning", id: "ephemeral-reasoning-msg-2", text: "失败前临时思考" },
                    ],
                },
            ],
        };

        const projected = projectSessionForStorage(session);
        expect(projected.provider).toBe("api");
        if (projected.provider !== "api") return;

        // 非错误态消息：text 收敛为 committedText，且剔除 ephemeral-reasoning-*
        expect(projected.messages[0]?.text).toBe("已提交正文");
        expect(projected.messages[0]?.activityTimeline).toEqual([
            { kind: "reasoning", id: "r-committed", text: "已持久化思考" },
            { kind: "tool", id: "t-1", callId: "c-1" },
        ]);

        // 失败态消息：完整保留错误文本与 error 字段，同时剔除 ephemeral-reasoning-*
        expect(projected.messages[1]?.text).toBe("余额不足，请先充值");
        expect(projected.messages[1]?.error).toBe("余额不足，请先充值");
        expect(projected.messages[1]?.activityTimeline).toEqual([]);
    });
});
