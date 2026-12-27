import { expect, test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { imageNodeToolReasons } from "./image-tools";
import { buildImageToolsConfig, PLAIN_IMAGE_MODEL, PLAIN_TEXT_MODEL } from "./image-tools-test-fixture";

function imageNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "img",
        type: CanvasNodeType.Image,
        title: "图",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "https://cdn.example/a.png", storageKey: "resource:a", ...metadata },
    };
}

test("图片工具禁用原因由领域能力与节点状态统一产出，供工具栏/右键菜单提前禁用", () => {
    const config = buildImageToolsConfig();
    expect(imageNodeToolReasons(imageNode(), config)).toEqual({});
    expect(imageNodeToolReasons(imageNode(), buildImageToolsConfig({ textModel: PLAIN_TEXT_MODEL }))).toMatchObject({
        textEdit: expect.stringContaining("未配置识图"),
    });
    const noLayerModels = buildImageToolsConfig({
        imageModels: [PLAIN_IMAGE_MODEL],
        textModels: [PLAIN_TEXT_MODEL],
        publicChannels: [{
            ...config.publicChannels[0]!,
            models: [PLAIN_TEXT_MODEL, PLAIN_IMAGE_MODEL],
            modelCosts: config.publicChannels[0]!.modelCosts!.filter((item) => item.model === PLAIN_TEXT_MODEL || item.model === PLAIN_IMAGE_MODEL),
        }],
    });
    expect(imageNodeToolReasons(imageNode(), noLayerModels)).toMatchObject({
        textEdit: expect.stringContaining("文字模型"),
        layerDecomposition: expect.stringContaining("未配置"),
    });
    expect(imageNodeToolReasons(imageNode({ locked: true }), config)).toMatchObject({
        textEdit: expect.stringContaining("锁定"),
        layerDecomposition: expect.stringContaining("锁定"),
    });
    expect(imageNodeToolReasons(null, config)).toEqual({});
});
