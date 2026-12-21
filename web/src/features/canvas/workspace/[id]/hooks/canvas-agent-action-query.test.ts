import assert from "node:assert/strict";
import { test, vi } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType } from "@/shared/types/canvas";
import type { CanvasAgentAction } from "../../agent/canvas-agent-tools";
import { runCanvasAgentQueryAction } from "./canvas-agent-action-query";

const getGenerationTaskMock = vi.hoisted(() => vi.fn());

vi.mock("@/shared/api/generation-task/generation-task", async (importOriginal) => ({
    ...(await importOriginal<typeof import("@/shared/api/generation-task/generation-task")>()),
    getGenerationTask: getGenerationTaskMock,
}));

type QueryDeps = Parameters<typeof runCanvasAgentQueryAction>[0];

function deps(agentEffectiveConfig: Partial<AiConfig>): QueryDeps {
    return {
        projectId: "project-1",
        projectTitle: "测试画布",
        nodesRef: { current: [] },
        connectionsRef: { current: [] },
        selectedNodeIdsRef: { current: new Set<string>() },
        agentEffectiveConfig: { ...defaultConfig, ...agentEffectiveConfig } as AiConfig,
        resolvedAgentConfig: { textApiMode: "chat", autoGenerateMedia: false, imageQuality: "auto", imageSize: "1:1", vquality: "720p", videoSize: "16:9" },
    } as unknown as QueryDeps;
}

test("get_generation_config 未配置视频模型时不回退成文本模型", async () => {
    const result = await runCanvasAgentQueryAction(deps({ model: "deepseek-v4", textModel: "deepseek-v4", imageModel: "", videoModel: "", audioModel: "" }), { id: "call-1", name: "get_generation_config", arguments: {} } as CanvasAgentAction);
    assert.equal(result?.ok, true);
    assert.deepEqual(result?.models, { text: "deepseek-v4", image: "", video: "", audio: "" });
    assert.deepEqual(result?.videoDuration, { values: [], range: "当前未配置视频模型" });
});

test("get_generation_config 按能力返回已配置模型", async () => {
    const result = await runCanvasAgentQueryAction(deps({ model: "deepseek-v4", textModel: "deepseek-v4", imageModel: "qwen-image", videoModel: "happywan", audioModel: "tts-1" }), {
        id: "call-1",
        name: "get_generation_config",
        arguments: {},
    } as CanvasAgentAction);
    assert.equal(result?.ok, true);
    assert.deepEqual(result?.models, { text: "deepseek-v4", image: "qwen-image", video: "happywan", audio: "tts-1" });
});

test("get_media_task_status 优先返回服务端实时进度", async () => {
    const depsWithTask = { ...deps({ videoModel: "happywan" }) };
    depsWithTask.nodesRef = {
        current: [{ id: "video-1", type: CanvasNodeType.Video, title: "视频", position: { x: 0, y: 0 }, width: 320, height: 320, metadata: { status: "loading", progress: 0, taskId: "task-1", clientTaskId: "client-1" } }],
    };
    getGenerationTaskMock.mockResolvedValueOnce({ type: "canvas_video", task: { id: "task-1", status: "running", progress: 64 } });

    const result = await runCanvasAgentQueryAction(depsWithTask, { id: "call-2", name: "get_media_task_status", arguments: { nodeId: "video-1" } } as CanvasAgentAction);

    assert.equal(result?.ok, true);
    assert.equal(result?.status, "loading");
    assert.equal(result?.progress, 64);
    assert.equal(result?.taskId, "task-1");
});
