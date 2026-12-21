import assert from "node:assert/strict";
import { beforeEach, test, vi } from "vitest";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import type { CanvasAgentContext } from "./canvas-agent-context";
import type { RunCanvasAgentInput } from "./canvas-agent-runtime";

const mocks = vi.hoisted(() => ({
    requestCanvasAgentTurn: vi.fn(),
    requestCanvasAgentCheckpoint: vi.fn(),
}));

vi.mock("@/features/canvas/services/api/canvas-agent", async (importOriginal) => ({
    ...(await importOriginal<typeof import("@/features/canvas/services/api/canvas-agent")>()),
    requestCanvasAgentTurn: mocks.requestCanvasAgentTurn,
    requestCanvasAgentCheckpoint: mocks.requestCanvasAgentCheckpoint,
}));

vi.mock("@/shared/media/image-storage", async (importOriginal) => ({
    ...(await importOriginal<typeof import("@/shared/media/image-storage")>()),
    loadStorageConfig: async () => null,
}));

const { runCanvasAgent } = await import("./canvas-agent-runtime");

function agentContext(): CanvasAgentContext {
    return {
        project: { id: "project-1", title: "测试画布", nodeCount: 0, connectionCount: 0 },
        agentState: { phase: "intake", approvedNodeIds: [], referenceNodeIds: [], pendingTaskIds: [], completedTaskIds: [] },
        selectedNodeIds: [],
        nodes: [],
        connections: [],
        generation: {
            autoGenerateMedia: false,
            textModel: "deepseek",
            imageModel: "",
            videoModel: "happywan",
            audioModel: "",
            imageQuality: "auto",
            imageSize: "1:1",
            vquality: "720p",
            videoSize: "16:9",
            imageCount: "1",
            videoSeconds: "6",
            videoGenerateAudio: "false",
            audioVoice: "alloy",
            audioLanguage: "",
            audioFormat: "mp3",
            audioSpeed: "1",
        },
        tasks: [],
    };
}

function runtimeInput(overrides: Partial<RunCanvasAgentInput> = {}): RunCanvasAgentInput {
    return {
        config: { ...defaultConfig, model: "deepseek", textModel: "deepseek", systemPrompt: "" },
        initialState: { phase: "intake", approvedNodeIds: [], referenceNodeIds: [], pendingTaskIds: [], completedTaskIds: [] },
        protocolMessages: [],
        userText: "请检查后告诉我下一步怎么办",
        references: [],
        getContext: agentContext,
        executeAction: vi.fn(async () => ({ ok: true })),
        ...overrides,
    };
}

beforeEach(() => {
    mocks.requestCanvasAgentTurn.mockReset();
    mocks.requestCanvasAgentCheckpoint.mockReset();
});

test("present_choices 成功后立即结束本轮，不继续调用模型或执行同轮写操作", async () => {
    mocks.requestCanvasAgentTurn.mockResolvedValueOnce({
        content: "先确认一下方向：",
        toolMode: "native",
        toolCalls: [
            { id: "choice-1", name: "present_choices", arguments: { questions: [{ question: "方向？", options: ["A", "B"] }] } },
            { id: "video-1", name: "generate_video", arguments: { prompt: "不应执行", sourceNodeIds: [], title: "不应创建" } },
        ],
    });
    const executeAction = vi.fn(async (action: { name: string }) => {
        assert.equal(action.name, "present_choices");
        return { ok: true };
    });

    const result = await runCanvasAgent(runtimeInput({ executeAction }));

    assert.equal(mocks.requestCanvasAgentTurn.mock.calls.length, 1);
    assert.equal(executeAction.mock.calls.length, 1);
    assert.equal(executeAction.mock.calls[0]?.[0]?.name, "present_choices");
    assert.equal(result.reply, "先确认一下方向：");
    const toolMessage = result.protocolMessages.find((message) => message.role === "tool" && message.name === "present_choices");
    assert.ok(toolMessage);
    assert.equal(result.protocolMessages.some((message) => message.role === "assistant" && message.toolCalls?.some((call) => call.name === "generate_video")), false);
});
