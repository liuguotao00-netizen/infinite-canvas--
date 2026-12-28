import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { createMediaActions, type MediaPorts } from "./actions";

function fixture() {
    const ports: MediaPorts<string, string> = {
        resolve: vi.fn(async ({ storageKey }) => storageKey === "resource:abc" ? "original" : ""),
        download: vi.fn(async () => {}), audio: vi.fn(async () => "wav"),
        crop: vi.fn(async () => "crop"), split: vi.fn(async () => []), upscale: vi.fn(async () => "large"),
        saveText: vi.fn(async () => {}),
    };
    const node: CanvasNodeData = { id: "v", type: CanvasNodeType.Video, title: "片段", width: 40, height: 40, position: { x: 0, y: 0 }, metadata: { storageKey: "resource:abc" } };
    return { actions: createMediaActions(ports), ports, node };
}

test("仅有资源键的节点下载、提音频、裁剪均解析原件，不写回临时 URL", async () => {
    const { actions, ports, node } = fixture();
    await actions.download(node);
    await actions.audio(node, { start: 0, end: 1 }, 1);
    const crop = { x: 0, y: 0, width: 1, height: 0.5 };
    await actions.crop({ ...node, type: CanvasNodeType.Image }, crop);
    expect(ports.download).toHaveBeenCalledWith("original", expect.objectContaining({ storageKey: "resource:abc" }), "canvas-video-v");
    expect(ports.audio).toHaveBeenCalledWith("original", "片段 截取.wav", { start: 0, end: 1 });
    expect(ports.crop).toHaveBeenCalledWith("original", crop);
    expect(node.metadata).toEqual({ storageKey: "resource:abc" });

    // 节点 ID 已含类型前缀时下载文件名不重复拼接 canvas-image-image-
    await actions.download({ ...node, id: "image-1798031139481-40iel", type: CanvasNodeType.Image });
    expect(ports.download).toHaveBeenLastCalledWith("original", expect.objectContaining({ storageKey: "resource:abc" }), "canvas-image-1798031139481-40iel");
});

test("无效范围与失效原件不执行转码", async () => {
    const { actions, ports, node } = fixture();
    await expect(actions.audio(node, { start: 1, end: 1.1 })).rejects.toThrow("0.5");
    await expect(actions.audio(node, { start: 0, end: 3 }, 2)).rejects.toThrow("时长");
    expect(ports.resolve).not.toHaveBeenCalled();
    await expect(actions.audio({ ...node, metadata: { storageKey: "missing" } })).rejects.toThrow("原件");
    expect(ports.audio).not.toHaveBeenCalled();
});

test("字幕下载只序列化节点已有条目为 SRT，不伪造字幕", async () => {
    const { actions, ports, node } = fixture();
    await expect(actions.downloadSubtitles(node)).rejects.toThrow("没有字幕数据");
    expect(ports.saveText).not.toHaveBeenCalled();
    const withSubtitle = {
        ...node,
        title: "我的视频",
        metadata: { ...node.metadata, subtitleEntries: [{ index: 1, startMs: 0, endMs: 1200, text: "字幕一" }] },
    };
    await actions.downloadSubtitles(withSubtitle);
    expect(ports.saveText).toHaveBeenCalledWith("我的视频.srt", "1\n00:00:00,000 --> 00:00:01,200\n字幕一\n", "application/x-subrip;charset=utf-8");
});
