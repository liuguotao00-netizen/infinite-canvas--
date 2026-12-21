import assert from "node:assert/strict";
import { test } from "vitest";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "../../../../shared/types/canvas";
import { buildCanvasAgentContext } from "./canvas-agent-context";

const emptyState = {
    phase: "intake" as const,
    approvedNodeIds: [],
    referenceNodeIds: [],
    pendingTaskIds: [],
    completedTaskIds: [],
};

function build(config: Partial<typeof defaultConfig>, nodes: CanvasNodeData[] = [], connections: CanvasConnection[] = []) {
    return buildCanvasAgentContext({
        projectId: "project-1",
        projectTitle: "测试画布",
        nodes,
        connections,
        selectedNodeIds: [],
        config: { ...defaultConfig, ...config },
        autoGenerateMedia: false,
        agentState: emptyState,
    });
}

test("Agent 上下文只按能力读取模型，不把文本模型回退成图片/视频/音频模型", () => {
    const context = build({ model: "deepseek-v4", textModel: "deepseek-v4", imageModel: "", videoModel: "", audioModel: "" });
    assert.equal(context.generation.textModel, "deepseek-v4");
    assert.equal(context.generation.imageModel, "");
    assert.equal(context.generation.videoModel, "");
    assert.equal(context.generation.audioModel, "");
});

test("Agent 上下文使用各能力已配置的模型", () => {
    const context = build({ model: "deepseek-v4", textModel: "deepseek-v4", imageModel: "qwen-image", videoModel: "happywan", audioModel: "tts-1" });
    assert.equal(context.generation.textModel, "deepseek-v4");
    assert.equal(context.generation.imageModel, "qwen-image");
    assert.equal(context.generation.videoModel, "happywan");
    assert.equal(context.generation.audioModel, "tts-1");
});

test("媒体节点任务 ID 从新的 metadata.taskId 读取", () => {
    const video: CanvasNodeData = {
        id: "video-1",
        type: CanvasNodeType.Video,
        title: "视频",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { status: "loading", taskId: "task-1" },
    };
    const context = build({}, [video]);
    assert.equal(context.nodes[0].taskId, "task-1");
    assert.equal(context.tasks[0].taskId, "task-1");
});
