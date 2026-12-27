import assert from "node:assert/strict";
import { beforeEach, test } from "vitest";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { normalizeCanvasAgentLimit, normalizeCanvasAgentMaxCredits, resolveCanvasAgentThinkingLevel, writeCanvasAgentThinkingPreference } from "./canvas-agent-config";

function configWithThinking() {
    return {
        ...defaultConfig,
        textModel: "model-a",
        textChannelId: "ch-1",
        publicChannels: [{
            id: "ch-1",
            models: ["model-a", "model-b", "plain"],
            modelCosts: [
                { model: "model-a", capability: "text", capabilityConfig: { version: 1, text: { thinking: { mode: "levels", levels: ["off", "low", "high"], default: "low" } } } },
                { model: "model-b", capability: "text", capabilityConfig: { version: 1, text: { thinking: { mode: "levels", levels: ["off", "medium"], default: "medium" } } } },
                { model: "plain", capability: "text", capabilityConfig: { version: 1, text: {} } },
            ],
        }],
    };
}

test("思考深度按模型能力解析并支持每模型偏好", () => {
    const effectiveConfig = configWithThinking();
    window.localStorage.clear();
    const initial = resolveCanvasAgentThinkingLevel({ agentConfig: { textModel: "model-a", textChannelId: "ch-1" }, effectiveConfig });
    assert.equal(initial.level, "low");
    assert.equal(initial.capability.supports, true);

    writeCanvasAgentThinkingPreference("model-a", "high");
    const preferred = resolveCanvasAgentThinkingLevel({ agentConfig: { textModel: "model-a", textChannelId: "ch-1" }, effectiveConfig });
    assert.equal(preferred.level, "high");

    // 切换到不支持 high 的模型时回退到目标模型默认值/偏好。
    writeCanvasAgentThinkingPreference("model-b", "high");
    const fallback = resolveCanvasAgentThinkingLevel({ agentConfig: { textModel: "model-b", textChannelId: "ch-1", textThinkingLevel: "high" }, effectiveConfig });
    assert.equal(fallback.level, "medium");

    const unsupported = resolveCanvasAgentThinkingLevel({ agentConfig: { textModel: "plain", textChannelId: "ch-1", textThinkingLevel: "high" }, effectiveConfig });
    assert.equal(unsupported.level, "off");
    assert.equal(unsupported.capability.supports, false);
});

test("maxCredits 必填且严格大于 0（默认 200，上限 1,000,000）", () => {
    assert.equal(normalizeCanvasAgentMaxCredits(0), 200);
    assert.equal(normalizeCanvasAgentMaxCredits(-10), 200);
    assert.equal(normalizeCanvasAgentMaxCredits(undefined), 200);
    assert.equal(normalizeCanvasAgentMaxCredits(Number.NaN), 200);
    assert.equal(normalizeCanvasAgentMaxCredits(1), 1);
    assert.equal(normalizeCanvasAgentMaxCredits(350), 350);
    assert.equal(normalizeCanvasAgentMaxCredits(2_000_000), 1_000_000);
});

test("可选上限统一语义（maxSteps/maxGenerationTasks/maxVideoSeconds）：0 表示不限制，正数最多 9999", () => {
    assert.equal(normalizeCanvasAgentLimit(0), 0);
    assert.equal(normalizeCanvasAgentLimit(undefined), 0);
    assert.equal(normalizeCanvasAgentLimit(-5), 0);
    assert.equal(normalizeCanvasAgentLimit(25), 25);
    assert.equal(normalizeCanvasAgentLimit(12000), 9999);
    assert.equal(normalizeCanvasAgentLimit(3.9), 3);
});

beforeEach(() => {
    window.localStorage.clear();
});
