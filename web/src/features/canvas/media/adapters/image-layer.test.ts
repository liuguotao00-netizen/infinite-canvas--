import { beforeEach, expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { planCanvasImageLayers } from "./image-layer";
import { buildImageToolsConfig } from "../domain/image-tools-test-fixture";

const runCanvasTextTask = vi.hoisted(() => vi.fn());
const resolveImageUrl = vi.hoisted(() => vi.fn(async () => "https://cdn.example/resolved.png"));

vi.mock("@/shared/api/generation-task/generation-task", () => ({ runCanvasTextTask }));
vi.mock("@/shared/media/image-storage", () => ({ resolveImageUrl }));
vi.mock("@/shared/lib/image-utils", () => ({ readImageMeta: vi.fn() }));

const source: CanvasNodeData = {
    id: "source",
    type: CanvasNodeType.Image,
    title: "源图",
    position: { x: 0, y: 0 },
    width: 1024,
    height: 768,
    metadata: { storageKey: "resource:source" },
};

beforeEach(() => {
    runCanvasTextTask.mockReset();
    runCanvasTextTask.mockResolvedValue({ id: "plan-task-1", text: "{}" });
});

test("识图规划把源图真实尺寸、区域指令与稳定 clientTaskId 透传给普通 canvas_text 任务", async () => {
    const onTaskCreated = vi.fn();
    const config = buildImageToolsConfig();
    const plannerModel = "vision-text";
    const result = await planCanvasImageLayers({
        projectId: "project-1",
        source,
        config,
        plannerModel,
        prompt: "拆分背景与主体\n重点区域 <bbox>10 20 500 600</bbox>",
        canvas: { width: 1024, height: 768 },
        clientTaskId: "layer-plan-run-1",
        signal: new AbortController().signal,
        onTaskCreated,
    });

    expect(result).toEqual({ text: "{}", taskId: "plan-task-1", model: plannerModel });
    const input = runCanvasTextTask.mock.calls[0][0];
    expect(input.prompt).toContain('imageSize={"width":1024,"height":768}');
    expect(input.prompt).toContain("重点区域 <bbox>10 20 500 600</bbox>");
    expect(input.clientTaskId).toBe("layer-plan-run-1");
    expect(input.onTaskCreated).toBe(onTaskCreated);
});

test("识图规划优先返回服务端任务记录的实际模型名称", async () => {
    runCanvasTextTask.mockResolvedValue({
        id: "plan-task-2",
        text: "{}",
        model: "logical-planner",
    });
    const result = await planCanvasImageLayers({
        projectId: "project-1",
        source,
        config: buildImageToolsConfig(),
        plannerModel: "planner-channel-model",
        prompt: "拆分主体",
        canvas: { width: 1024, height: 768 },
        signal: new AbortController().signal,
    });
    expect(result).toEqual({ text: "{}", taskId: "plan-task-2", model: "logical-planner" });
});

test("[H-D4] 多渠道同名规划模型指定 plannerChannelId 时同步覆写 textChannelId 与 activeChannelId，不被全局渠道劫持", async () => {
    const config = {
        ...buildImageToolsConfig(),
        activeChannelId: "ch-global",
        textChannelId: "ch-global",
    };
    await planCanvasImageLayers({
        projectId: "project-1",
        source,
        config,
        plannerModel: "vision-text",
        plannerChannelId: "ch-planner-b",
        prompt: "拆分主体",
        canvas: { width: 1024, height: 768 },
        signal: new AbortController().signal,
    });
    const input = runCanvasTextTask.mock.calls[0][0];
    expect(input.config.textChannelId).toBe("ch-planner-b");
    expect(input.config.activeChannelId).toBe("ch-planner-b");
});
