import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    buildImageTextDetectionMessages,
    buildImageTextEditPrompt,
    changedImageTextLines,
    IMAGE_TEXT_DETECTION_PROMPT,
    imageTextEditAvailability,
    imageTextEditCapability,
    imageTextEditLinesValidationError,
    imageTextSourceIdentity,
    MAX_IMAGE_TEXT_LINES,
    MAX_IMAGE_TEXT_LINE_CHARS,
    normalizeImageTextEditLines,
    parseImageTextDetectionResult,
} from "./image-text-edit";
import { buildImageToolsConfig, LAYER_DEDICATED_MODEL, PLAIN_TEXT_MODEL, VISION_TEXT_MODEL } from "./image-tools-test-fixture";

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

test("文字识图能力要求可用文本模型且配置了图片输入", () => {
    const config = buildImageToolsConfig();
    expect(imageTextEditCapability(config)).toMatchObject({ available: true, model: VISION_TEXT_MODEL });
    expect(imageTextEditCapability(config, PLAIN_TEXT_MODEL)).toMatchObject({ available: false, reason: expect.stringContaining("未配置识图") });
    expect(imageTextEditCapability(config, LAYER_DEDICATED_MODEL)).toMatchObject({ available: false, reason: expect.stringContaining("不是可用的文字模型") });
    expect(imageTextEditCapability(buildImageToolsConfig({ textModel: "", model: "" }))).toMatchObject({ available: false, reason: expect.stringContaining("配置文字模型") });
});

test("来源校验覆盖空媒体、锁定、上传、生成中与非图片节点", () => {
    const config = buildImageToolsConfig();
    expect(imageTextEditAvailability(imageNode(), config)).toEqual({ available: true, reason: "" });
    expect(imageTextEditAvailability(imageNode({ locked: true }), config).reason).toContain("锁定");
    expect(imageTextEditAvailability(imageNode({ fileUpload: "uploading" }), config).reason).toContain("上传");
    expect(imageTextEditAvailability(imageNode({ status: "loading" }), config).reason).toContain("生成中");
    expect(imageTextEditAvailability(imageNode({ content: "", storageKey: "" }), config).reason).toContain("没有可用原件");
    expect(imageTextEditAvailability(imageNode({ content: "", storageKey: "", previewContent: "https://cdn.example/p.png" }), config).reason).toContain("没有可用原件");
    expect(imageTextEditAvailability({ ...imageNode(), type: CanvasNodeType.Text, metadata: { content: "正文" } }, config).reason).toContain("只有图片节点");
    expect(imageTextEditAvailability(imageNode({ content: "https://cdn.example/a.png" }), buildImageToolsConfig({ textModel: PLAIN_TEXT_MODEL })).reason).toContain("未配置识图");
    expect(imageTextSourceIdentity(imageNode().metadata)).not.toBe(imageTextSourceIdentity(imageNode({ content: "https://cdn.example/b.png" }).metadata));
});

test("识别请求携带文字提示与参考图地址", () => {
    const messages = buildImageTextDetectionMessages("https://cdn.example/a.png");
    expect(messages).toEqual([
        {
            role: "user",
            content: [
                { type: "text", text: IMAGE_TEXT_DETECTION_PROMPT },
                { type: "image_url", image_url: { url: "https://cdn.example/a.png" } },
            ],
        },
    ]);
    expect(() => buildImageTextDetectionMessages(" ")).toThrow("缺少用于文字识别的参考图片");
});

test("识别结果解析兼容代码围栏、过滤无效项并限制条数", () => {
    const parsed = parseImageTextDetectionResult("```json\n[{\"original\":\"标题\",\"location\":\"顶部\",\"text\":\"\"},{\"original\":\"\",\"location\":\"x\"},{\"original\":\"副标题\",\"location\":\"底部\",\"text\":\"新标题\"}]\n```");
    expect(parsed).toEqual([
        { original: "标题", location: "顶部", text: "标题" },
        { original: "副标题", location: "底部", text: "新标题" },
    ]);
    const many = Array.from({ length: MAX_IMAGE_TEXT_LINES + 5 }, (_, index) => ({ original: `文字${index}`, location: "画面", text: `文字${index}` }));
    expect(parseImageTextDetectionResult(JSON.stringify(many))).toHaveLength(MAX_IMAGE_TEXT_LINES);
    expect(parseImageTextDetectionResult(JSON.stringify([{ original: "x".repeat(MAX_IMAGE_TEXT_LINE_CHARS + 5), location: "中", text: "" }]))[0].original).toHaveLength(MAX_IMAGE_TEXT_LINE_CHARS);
    expect(() => parseImageTextDetectionResult("不是 JSON")).toThrow("解析失败");
    expect(() => parseImageTextDetectionResult("{}")).toThrow("没有识别到可编辑文字");
    expect(() => parseImageTextDetectionResult("[]")).toThrow("没有识别到可编辑文字");
});

test("文字编辑只提交发生变化的行并校验容量与输入", () => {
    const lines = [
        { original: "旧标题", text: "新标题", location: "顶部" },
        { original: "不变", text: "不变", location: "底部" },
    ];
    expect(changedImageTextLines(lines)).toEqual([{ original: "旧标题", text: "新标题", location: "顶部" }]);
    const prompt = buildImageTextEditPrompt(lines);
    expect(prompt).toContain("仅修改指定位置的文字");
    expect(prompt).toContain("在“顶部”位置，将“旧标题”改为“新标题”。");
    expect(prompt).not.toContain("在“底部”位置");
    expect(() => buildImageTextEditPrompt([{ original: "不变", text: "不变", location: "底部" }])).toThrow("至少修改一行");
    expect(() => normalizeImageTextEditLines([])).toThrow("没有可编辑的文字");
    expect(() => normalizeImageTextEditLines([{ original: "原文", text: "", location: " " }])).toThrow("缺少原文或位置");
    expect(() => normalizeImageTextEditLines(Array.from({ length: MAX_IMAGE_TEXT_LINES + 1 }, (_, index) => ({ original: `${index}`, text: `${index}`, location: "画面" })))).toThrow("最多编辑");
    expect(imageTextEditLinesValidationError(lines)).toBe("");
    expect(imageTextEditLinesValidationError([{ original: "旧", text: "旧", location: "中" }])).toContain("至少修改一行");
});
