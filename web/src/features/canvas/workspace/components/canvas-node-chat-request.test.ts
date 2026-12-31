import { beforeEach, expect, test, vi } from "vitest";

const runCanvasTextTask = vi.hoisted(() => vi.fn());
vi.mock("@/shared/api/generation-task/generation-task", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/generation-task/generation-task")>("@/shared/api/generation-task/generation-task");
    return { ...actual, runCanvasTextTask };
});

import { requestImageQuestion } from "@/shared/api/image";
import { defaultConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { buildNodeChatMessages, buildNodeGenerationContext } from "../canvas-generation-context";

beforeEach(() => {
    runCanvasTextTask.mockReset();
    runCanvasTextTask.mockResolvedValue({ id: "text-task", text: "完成" });
});

function node(id: string, type: CanvasNodeType, metadata: CanvasNodeData["metadata"]): CanvasNodeData {
    return { id, type, title: id, position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

test("画布文本最终请求中一张图只有一个媒体 part，仅资源键引用不被过滤", async () => {
    const nodes = [
        node("target", CanvasNodeType.Text, { content: "" }),
        node("image", CanvasNodeType.Image, { storageKey: "resource:canvas-image" }),
        node("video", CanvasNodeType.Video, { storageKey: "resource:canvas-video", durationMs: 3000 }),
    ];
    const connections: CanvasConnection[] = [
        { id: "c1", fromNodeId: "image", toNodeId: "target" },
        { id: "c2", fromNodeId: "video", toNodeId: "target" },
    ];
    const context = buildNodeGenerationContext("target", nodes, connections, "描述视频");
    const messages = buildNodeChatMessages(context);
    expect(JSON.stringify(messages)).not.toContain("image_url");
    expect(JSON.stringify(messages)).toContain("[参考视频]");

    await requestImageQuestion(defaultConfig, messages, () => {}, undefined, {
        referenceImages: context.referenceImages,
        referenceVideos: context.referenceVideos,
    });
    const sent = runCanvasTextTask.mock.calls[0][0].messages as Array<{ role: string; content: unknown }>;
    const user = sent.find((message) => message.role === "user");
    const parts = Array.isArray(user?.content) ? (user.content as Array<Record<string, unknown>>) : [];
    expect(parts.filter((part) => part.type === "image_url")).toEqual([{ type: "image_url", image_url: { url: "", storageKey: "resource:canvas-image" } }]);
    expect(parts.filter((part) => part.type === "video_url")).toEqual([{ type: "video_url", video_url: { url: "", storageKey: "resource:canvas-video" } }]);
    expect(parts.filter((part) => part.type === "text").map((part) => part.text)).toEqual(["描述视频", "[参考视频] video-video.mp4"]);
});
