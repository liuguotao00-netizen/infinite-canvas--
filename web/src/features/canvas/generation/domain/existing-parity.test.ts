import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { synchronizeGenerationSpec, readNodeGenerationSpec } from "../../lib/generation-contract";
import { inspectLayerAlpha } from "../../lib/canvas-image-layers";
import { resolveGenerationInputs } from "./effective-inputs";

test("01 基线样本：同原件不同预览地址只消费一次，标签不改变输入身份", () => {
    const resolved = resolveGenerationInputs({
        prompt: "使用图片1",
        candidates: [
            { nodeId: "node-a", kind: "image", resourceId: "resource:orig", url: "https://cdn.example/orig.png?preview=1", label: "图片1" },
            { nodeId: "node-a", kind: "image", resourceId: "resource:orig", url: "https://cdn.example/orig.png?preview=2", label: "旧标签" },
        ],
    });
    expect(resolved.issues).toEqual([]);
    expect(resolved.references).toHaveLength(1);
    expect(resolved.references[0]).toMatchObject({ nodeId: "node-a", resourceId: "resource:orig", role: "reference" });
});

test("01 基线样本：同名模型不同渠道保持独立选择，视频含音轨选项往返不丢失", () => {
    const base: CanvasNodeData = { id: "n", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { prompt: "p" } };
    const channelA = synchronizeGenerationSpec(base, { model: "same-model", channelId: "ch-a" });
    const channelB = synchronizeGenerationSpec(base, { model: "same-model", channelId: "ch-b" });
    expect(channelA.metadata?.generationSpec?.modelSelection).toEqual({ kind: "channel", channelId: "ch-a", modelKey: "same-model" });
    expect(channelB.metadata?.generationSpec?.modelSelection).toEqual({ kind: "channel", channelId: "ch-b", modelKey: "same-model" });
    expect(readNodeGenerationSpec(channelA)?.modelSelection).not.toEqual(readNodeGenerationSpec(channelB)?.modelSelection);
    const video: CanvasNodeData = { ...base, type: CanvasNodeType.Video, metadata: { prompt: "视频" } };
    const withAudio = synchronizeGenerationSpec(video, { model: "video-model", channelId: "ch-a", vquality: "1080p", generateAudio: "true" });
    expect(readNodeGenerationSpec(withAudio)?.options).toMatchObject({ resolution: "1080p", generateAudio: true });
});

test("01 基线样本：透明 PNG 与不透明图层按像素 alpha 区分", () => {
    const transparent = inspectLayerAlpha(2, 1, new Uint8ClampedArray([255, 0, 0, 255, 0, 0, 0, 0]));
    expect(transparent).toMatchObject({ transparent: true, nonempty: true, opaque: false, transparentPixels: 1 });
    const opaque = inspectLayerAlpha(2, 1, new Uint8ClampedArray([255, 0, 0, 255, 0, 255, 0, 255]));
    expect(opaque).toMatchObject({ transparent: false, nonempty: true, opaque: true, transparentPixels: 0 });
});
