import assert from "node:assert/strict";
import { test } from "vitest";

import { displayPromptSummary, formatCanvasBrowserTitle } from "./canvas-mention-display";

test("displayPromptSummary replaces skill tokens and trims references", () => {
    assert.equal(displayPromptSummary("画一张 @[skill:abc-123] 风格的图"), "画一张 技能包 风格的图");
    assert.equal(displayPromptSummary("@[node:n1] hello"), "hello");
    assert.equal(displayPromptSummary("   "), "新对话");
});

test("formatCanvasBrowserTitle joins project name and brand", () => {
    assert.equal(formatCanvasBrowserTitle("我的画布", "影策"), "我的画布 · 影策");
    assert.equal(formatCanvasBrowserTitle("  ", "影策"), "未命名画布 · 影策");
});