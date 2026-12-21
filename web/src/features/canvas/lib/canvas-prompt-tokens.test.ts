import assert from "node:assert/strict";
import { test } from "vitest";

import { parsePromptTokens } from "./canvas-prompt-tokens";

test("parsePromptTokens requires @ before slot labels", () => {
    assert.deepEqual(parsePromptTokens("@图片1 一只猫", ["图片1"]), [
        { type: "reference", label: "@图片1" },
        { type: "text", value: " 一只猫" },
    ]);
    assert.deepEqual(parsePromptTokens("图片1 一只猫", ["图片1"]), [{ type: "text", value: "图片1 一只猫" }]);
    assert.deepEqual(parsePromptTokens("图1", ["图片1"]), [{ type: "text", value: "图1" }]);
});
