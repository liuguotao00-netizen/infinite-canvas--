import assert from "node:assert/strict";
import { test } from "vitest";

import {
    autoMentionCanvasResourceReferences,
    extractPromptKnowledgeMentions,
    extractReferencedMediaNodeIds,
    extractSkillMentionIds,
    findCanvasResourceAutoLinkMatch,
    formatKnowledgeMentionToken,
    formatReferenceMentionLabel,
    matchActiveKnowledgeHash,
    matchActiveMention,
    matchActiveSkillSlash,
    normalizeNodeIdMentions,
    parsePromptTokens,
    parseToolMentionTokens,
    stripLeadingAt,
} from "./canvas-prompt-tokens";
import {
    clampPromptFontSize,
    clampPromptInputHeight,
    clampPromptModalSize,
    PROMPT_FONT_SIZE_MAX,
    PROMPT_FONT_SIZE_MIN,
    PROMPT_INPUT_MAX_HEIGHT,
    PROMPT_INPUT_MIN_HEIGHT,
} from "./canvas-prompt-editor-size";

test("stripLeadingAt 与 formatReferenceMentionLabel 标准化前后缀", () => {
    assert.equal(stripLeadingAt("@区域1"), "区域1");
    assert.equal(stripLeadingAt("@@图片2"), "图片2");
    assert.equal(stripLeadingAt(" 视频1 "), "视频1");
    assert.equal(formatReferenceMentionLabel("图片1"), "@图片1");
    assert.equal(formatReferenceMentionLabel("区域1", "@区域1"), "@区域1");
});

test("parsePromptTokens requires @ before slot labels and supports @-prefixed labels", () => {
    assert.deepEqual(parsePromptTokens("@图片1 一只猫", ["图片1"]), [
        { type: "reference", label: "@图片1" },
        { type: "text", value: " 一只猫" },
    ]);
    assert.deepEqual(parsePromptTokens("图片1 一只猫", ["图片1"]), [{ type: "text", value: "图片1 一只猫" }]);
    assert.deepEqual(parsePromptTokens("图1", ["图片1"]), [{ type: "text", value: "图1" }]);
    assert.deepEqual(parsePromptTokens("@区域1 改红裙\n@区域2 改蓝天", ["@区域1", "区域2"]), [
        { type: "reference", label: "@区域1" },
        { type: "text", value: " 改红裙\n" },
        { type: "reference", label: "@区域2" },
        { type: "text", value: " 改蓝天" },
    ]);
});

test("parsePromptTokens 避免数字后缀标签被前缀截断", () => {
    assert.deepEqual(parsePromptTokens("@区域10 不存在", ["区域1"]), [{ type: "text", value: "@区域10 不存在" }]);
    assert.deepEqual(parsePromptTokens("@区域1 换成灯塔\n@区域10 换成帆船", ["区域1", "区域10"]), [
        { type: "reference", label: "@区域1" },
        { type: "text", value: " 换成灯塔\n" },
        { type: "reference", label: "@区域10" },
        { type: "text", value: " 换成帆船" },
    ]);
});

test("parseToolMentionTokens 解析并去重 @[tool:type:ID:label:icon] 令牌", () => {
    assert.deepEqual(
        parseToolMentionTokens("参考 @[tool:nine_grid:1000090:%E4%B9%9D%E5%AE%AB%E6%A0%BC:Clapperboard] 与 @[tool:style:12:风格:Palette]"),
        [
            { type: "nine_grid", toolId: 1000090, label: "九宫格", icon: "Clapperboard" },
            { type: "style", toolId: 12, label: "风格", icon: "Palette" },
        ],
    );
    assert.deepEqual(parseToolMentionTokens("@[tool:nine_grid:bad:x:y]"), []);
});

test("matchActiveMention 支持行首/空格/标点/中文后触发并防止邮箱误触", () => {
    assert.deepEqual(matchActiveMention("@"), { query: "", tokenLength: 1 });
    assert.deepEqual(matchActiveMention("参考 @图"), { query: "图", tokenLength: 2 });
    assert.deepEqual(matchActiveMention("参考@图片1"), { query: "图片1", tokenLength: 4 });
    assert.deepEqual(matchActiveMention("你好，@视频"), { query: "视频", tokenLength: 3 });
    assert.deepEqual(matchActiveMention("（@区域1"), { query: "区域1", tokenLength: 4 });
    assert.equal(matchActiveMention("user@example.com"), null);
    assert.equal(matchActiveMention("foo@"), null);
});

test("normalizeNodeIdMentions 将可解析的 @[node:id] 规范化为统一槽位标签，未匹配项原样保留", () => {
    const refs = [
        { id: "img-1", nodeId: "img-1", label: "图片1" },
        { id: "vid-1", nodeId: "vid-1", label: "视频1" },
        { id: "region-1", nodeId: "region-1", label: "区域1", mentionToken: "@区域1" },
    ];
    assert.equal(
        normalizeNodeIdMentions("参考 @[node:img-1] 和 @[node:vid-1]，局部 @[node:region-1] 与 @[node:missing]", refs),
        "参考 @图片1 和 @视频1，局部 @区域1 与 @[node:missing]",
    );
});

test("extractReferencedMediaNodeIds 同时解析统一槽位标签与 nodeId，排除文本并防数字前缀截断", () => {
    const refs = [
        { id: "图片1", nodeId: "img-1", kind: "image" as const, label: "图片1", active: true },
        { id: "vid-1", nodeId: "vid-1", kind: "video" as const, label: "视频1", active: true },
        { id: "aud-1", nodeId: "aud-1", kind: "audio" as const, label: "音频1", active: true },
        { id: "txt-1", nodeId: "txt-1", kind: "text" as const, label: "文本1", active: true },
    ];
    assert.deepEqual(extractReferencedMediaNodeIds("融合 @图片1、@视频1、@音频1 与 @文本1", refs), [
        "img-1",
        "vid-1",
        "aud-1",
    ]);
    assert.deepEqual(extractReferencedMediaNodeIds("不要截断 @图片10，仅保留文本 @文本1", refs), []);
    assert.deepEqual(extractReferencedMediaNodeIds("混合 @图片1 与 @[node:img-1] 和 @[node:txt-1]", refs), ["img-1"]);
    assert.deepEqual(extractReferencedMediaNodeIds("残留 @[node:detached-media]", refs), ["detached-media"]);
});

test("autoMentionCanvasResourceReferences 一键引用全文：转换图1/图片1/唯一标题，跳过已有 @ 与重名歧义", () => {
    const refs = [
        { id: "r1", nodeId: "n1", kind: "image" as const, label: "图片1", title: "复古红裙", active: true },
        { id: "r2", nodeId: "n2", kind: "image" as const, label: "图片2", title: "重复标题", active: true },
        { id: "r3", nodeId: "n3", kind: "image" as const, label: "图片3", title: "重复标题", active: true },
    ];
    assert.equal(
        autoMentionCanvasResourceReferences("参考图1和复古红裙，保留@图片2，不动重复标题与图片10", refs),
        "参考@图片1 和@图片1，保留@图片2，不动重复标题与图片10",
    );
});

test("findCanvasResourceAutoLinkMatch 识别光标前无歧义素材别名并忽略 @ 输入态", () => {
    const refs = [
        { id: "r1", nodeId: "n1", kind: "image" as const, label: "图片1", title: "女主定妆照", active: true },
    ];
    assert.equal(findCanvasResourceAutoLinkMatch("把图1", refs)?.reference.id, "r1");
    assert.equal(findCanvasResourceAutoLinkMatch("把图1", refs)?.tokenLength, 2);
    assert.equal(findCanvasResourceAutoLinkMatch("采用女主定妆照", refs)?.tokenLength, 5);
    assert.equal(findCanvasResourceAutoLinkMatch("正在输入@图1", refs), null);
});

test("canvas-prompt-editor-size 纯数学钳位保证安全范围", () => {
    assert.equal(clampPromptInputHeight(10), PROMPT_INPUT_MIN_HEIGHT);
    assert.equal(clampPromptInputHeight(999), PROMPT_INPUT_MAX_HEIGHT);
    assert.equal(clampPromptFontSize(6), PROMPT_FONT_SIZE_MIN);
    assert.equal(clampPromptFontSize(36), PROMPT_FONT_SIZE_MAX);
    assert.deepEqual(clampPromptModalSize({ width: 2000, height: 1500 }, { width: 1280, height: 800 }), {
        width: 1248,
        height: 768,
    });
});

test("matchActiveSkillSlash 仅在行首或空白后的 / 与 、 触发，避免 URL 与路径误触", () => {
    assert.deepEqual(matchActiveSkillSlash("/"), { query: "", tokenLength: 1 });
    assert.deepEqual(matchActiveSkillSlash("、分镜"), { query: "分镜", tokenLength: 3 });
    assert.deepEqual(matchActiveSkillSlash("帮我用 /电商"), { query: "电商", tokenLength: 3 });
    assert.equal(matchActiveSkillSlash("https://example.com/a"), null);
    assert.equal(matchActiveSkillSlash("foo/bar"), null);
});

test("extractSkillMentionIds 与 parsePromptTokens 精准提取并混排技能与节点引用", () => {
    const prompt = "先按 @[skill:s-1] 参考 @图片1 再用 @[skill:s-2] 和重复 @[skill:s-1]";
    assert.deepEqual(extractSkillMentionIds(prompt), ["s-1", "s-2"]);
    assert.deepEqual(parsePromptTokens("@[skill:s-1] @图片1 生成", ["图片1"]), [
        { type: "skill", skillId: "s-1", raw: "@[skill:s-1]" },
        { type: "text", value: " " },
        { type: "reference", label: "@图片1" },
        { type: "text", value: " 生成" },
    ]);
});

test("matchActiveKnowledgeHash 仅在行首或空白后的 # 触发，避免 URL 锚点与连写字符误触", () => {
    assert.deepEqual(matchActiveKnowledgeHash("#"), { query: "", tokenLength: 1 });
    assert.deepEqual(matchActiveKnowledgeHash("#品牌"), { query: "品牌", tokenLength: 3 });
    assert.deepEqual(matchActiveKnowledgeHash("按 #声学"), { query: "声学", tokenLength: 3 });
    assert.deepEqual(matchActiveKnowledgeHash("第一行\n#SKU"), { query: "SKU", tokenLength: 4 });
    assert.equal(matchActiveKnowledgeHash("https://example.com/page#section"), null);
    assert.equal(matchActiveKnowledgeHash("color#fff"), null);
});

test("formatKnowledgeMentionToken、extractPromptKnowledgeMentions 与 parsePromptTokens 同构解析知识库点名", () => {
    assert.equal(formatKnowledgeMentionToken("kb-vi"), "@[knowledge:kb-vi]");
    assert.equal(formatKnowledgeMentionToken("  kb-sku  "), "@[knowledge:kb-sku]");
    assert.equal(formatKnowledgeMentionToken("   "), "");

    const prompt = "按 @[knowledge:kb-vi] 和 @[skill:s-1] 参考 @图片1 再看 @[knowledge:kb-sku] 重复 @[knowledge:kb-vi]";
    assert.deepEqual(extractPromptKnowledgeMentions(prompt), ["kb-vi", "kb-sku"]);
    assert.deepEqual(parsePromptTokens("@[knowledge:kb-vi] @[skill:s-1] @图片1 主图", ["图片1"]), [
        { type: "knowledge", sourceId: "kb-vi", raw: "@[knowledge:kb-vi]" },
        { type: "text", value: " " },
        { type: "skill", skillId: "s-1", raw: "@[skill:s-1]" },
        { type: "text", value: " " },
        { type: "reference", label: "@图片1" },
        { type: "text", value: " 主图" },
    ]);
});
