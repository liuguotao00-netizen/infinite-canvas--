import assert from "node:assert/strict";
import { test } from "vitest";

import { buildApiContextUsageDisplay, buildCodexContextUsageDisplay, contextUsagePercent, CONTEXT_USAGE_CATEGORY_META } from "./context-usage-display";

test("七类分类固定顺序与中文名称完整", () => {
    assert.deepEqual(CONTEXT_USAGE_CATEGORY_META.map((item) => item.key), ["system_prompt", "skills", "tools", "conversation", "canvas_context", "memory", "other"]);
    for (const meta of CONTEXT_USAGE_CATEGORY_META) {
        assert.ok(meta.label.length > 0);
        assert.ok(meta.tint.length > 0);
    }
});

test("优先展示最近模型输入并标注实报与估算，预算取服务端唯一结果", () => {
    const display = buildApiContextUsageDisplay({
        modelInput: {
            sequence: 12,
            payload: {
                schemaVersion: 1, scope: "model_input", state: "available", source: "provider_input",
                step: 2, attempt: 1, tokens: 1000, contextWindow: 128000, maxOutputTokens: 16384, inputBudget: 106496,
                breakdown: [
                    { key: "system_prompt", tokens: 100 }, { key: "skills", tokens: 300 }, { key: "tools", tokens: 200 },
                    { key: "conversation", tokens: 400 }, { key: "canvas_context", tokens: 0 }, { key: "memory", tokens: 0 }, { key: "other", tokens: 0 },
                ],
            },
        },
        session: { sequence: 13, payload: { schemaVersion: 1, scope: "session", state: "available", source: "pi_estimate", tokens: 2000, contextWindow: 128000 } },
    });
    assert.equal(display.mode, "model_input");
    assert.equal(display.tokens, 1000);
    assert.equal(display.limit, 106496);
    assert.equal(display.segments.length, 4);
    assert.match(display.note || "", /模型上报/);
    assert.match(display.note || "", /估算/);
    assert.equal(contextUsagePercent(display), 1);
});

test("无明细时明确分类暂不可用，仅 Pi 可用时注明会话估算，无预算只给数值", () => {
    const noBreakdown = buildApiContextUsageDisplay({
        modelInput: { sequence: 2, payload: { schemaVersion: 1, scope: "model_input", state: "available", source: "gateway_estimate", step: 1, attempt: 1, tokens: 0 } },
    });
    assert.equal(noBreakdown.mode, "model_input");
    assert.equal(noBreakdown.tokens, 0);
    assert.equal(noBreakdown.limit, undefined);
    assert.equal(noBreakdown.statusText, "分类暂不可用");
    assert.equal(contextUsagePercent(noBreakdown), undefined);

    const sessionOnly = buildApiContextUsageDisplay({
        session: { sequence: 3, payload: { schemaVersion: 1, scope: "session", state: "available", source: "pi_estimate", tokens: 1320, contextWindow: 128000 } },
    });
    assert.equal(sessionOnly.mode, "session");
    assert.match(sessionOnly.note || "", /Pi 会话估算/);
    assert.equal(sessionOnly.segments.length, 1);

    const invalidated = buildApiContextUsageDisplay({
        modelInput: { sequence: 4, payload: { schemaVersion: 1, scope: "model_input", state: "invalidated", step: 1, attempt: 1, reason: "compacted" } },
        session: { sequence: 5, payload: { schemaVersion: 1, scope: "session", state: "invalidated", reason: "compacted" } },
    });
    assert.equal(invalidated.mode, "invalidated");
    assert.equal(invalidated.statusText, "等待重新统计");

    assert.equal(buildApiContextUsageDisplay(undefined).statusText, "暂未获取用量");
    const codex = buildCodexContextUsageDisplay({ tokens: 500, contextWindow: 1000, threadId: "t1" });
    assert.equal(codex.mode, "codex");
    assert.equal(contextUsagePercent(codex), 50);
});
