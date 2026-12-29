import { act, renderHook, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import type { CodexRpcEvent } from "@/features/canvas/services/api/codex-agent";
import { createCodexCanvasAgentSession } from "../core/canvas-agent-session";
import { useCodexAgent } from "./use-codex-agent";

const bridge = vi.hoisted(() => ({ rpc: vi.fn<(event: CodexRpcEvent) => void>() }));
vi.mock("@/features/canvas/services/api/codex-agent", () => ({
    normalizeCodexEndpoint: (value: string) => value,
    createCodexAgentClient: (_connection: unknown, _canvas: string, _tools: unknown, handlers: { rpc: typeof bridge.rpc; ready: () => void }) => {
        bridge.rpc = handlers.rpc;
        queueMicrotask(handlers.ready);
        return {
            serviceId: "svc", connected: () => true, close: vi.fn(),
            rpc: async (method: string) => {
                if (method === "model/list") return { data: [], nextCursor: null };
                if (method === "turn/start") return { turn: { id: "turn" } };
                return { thread: { id: "thread" } };
            },
        };
    },
}));
vi.mock("../core/canvas-agent-skills", () => ({ buildCanvasAgentSkillPrompt: () => "" }));
vi.mock("../core/canvas-agent-action-runtime", () => ({ canvasAgentSystemPrompt: () => "" }));

test("Codex 新轮与续轮只采用匹配的成功 turn/completed 参数，失败、中断和异常推荐不会复用上一轮", async () => {
    const { result, unmount } = renderHook(() => useCodexAgent({
        canvasId: "p", executeExternalTool: vi.fn(), readVideo: vi.fn(), onApproval: vi.fn(), onBootstrap: vi.fn(),
    }));
    await act(async () => { await result.current.connect({ endpoint: "http://127.0.0.1:3210", token: "fixture" }); });
    await waitFor(() => expect(result.current.status).toBe("ready"));
    const run = async (status: string, suggestions?: string[], resume = true) => {
        const input = {
            ...(resume ? { threadId: "thread", serviceId: "svc" } : {}),
            config: {}, initialState: createCodexCanvasAgentSession().agentState, references: [], userText: "讨论人物",
            getContext: vi.fn(), executeAction: vi.fn(), onText: vi.fn(),
            onThread: () => {
                const params = { threadId: "thread", turnId: "turn" };
                bridge.rpc({ generation: 1, method: "item/completed", params: { ...params, item: { type: "agentMessage", id: "m", text: "正文" } } });
                bridge.rpc({ generation: 1, method: "turn/completed", params: { ...params, turn: { id: "turn", status }, suggestions } });
            },
        } as Parameters<typeof result.current.run>[0];
        return result.current.run(input);
    };
    const suggestions = ["分析人物关系", "分析人物关系", "太短"];
    await expect(run("completed", suggestions, false)).resolves.toMatchObject({ reply: "正文", suggestions: ["分析人物关系"] });
    await expect(run("completed", ["讨论新的场景"])).resolves.toMatchObject({ reply: "正文", suggestions: ["讨论新的场景"] });
    await expect(run("completed", ["短"])).resolves.toMatchObject({ reply: "正文", suggestions: undefined });
    await expect(run("failed", suggestions)).rejects.toThrow("Codex 执行失败");
    await expect(run("interrupted", suggestions)).rejects.toMatchObject({ name: "AbortError" });
    unmount();
});
