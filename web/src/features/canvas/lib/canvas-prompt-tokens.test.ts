import assert from "node:assert/strict";
import { test } from "vitest";

import { parsePromptTokens, parseToolMentionTokens } from "./canvas-prompt-tokens";

test("parsePromptTokens requires @ before slot labels", () => {
    assert.deepEqual(parsePromptTokens("@图片1 一只猫", ["图片1"]), [
        { type: "reference", label: "@图片1" },
        { type: "text", value: " 一只猫" },
    ]);
    assert.deepEqual(parsePromptTokens("图片1 一只猫", ["图片1"]), [{ type: "text", value: "图片1 一只猫" }]);
    assert.deepEqual(parsePromptTokens("图1", ["图片1"]), [{ type: "text", value: "图1" }]);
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
