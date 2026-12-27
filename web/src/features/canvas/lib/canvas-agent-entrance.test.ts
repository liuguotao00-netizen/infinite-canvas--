import assert from "node:assert/strict";
import { afterEach, test, vi } from "vitest";

import { agentConnectionEntranceDelay, agentNodeEntranceDelay, clearAgentCanvasEntrance, markAgentCanvasEntrance, prefersReducedMotion } from "./canvas-agent-entrance";

afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    clearAgentCanvasEntrance();
});

test("Agent 新建节点与连线按顺序错峰入场，并在 TTL 后过期", () => {
    const now = vi.spyOn(performance, "now").mockReturnValue(1000);
    markAgentCanvasEntrance(["n1", "n2"], ["c1"]);
    assert.equal(agentNodeEntranceDelay("n1"), 0);
    assert.equal(agentNodeEntranceDelay("n2"), 28);
    assert.equal(agentConnectionEntranceDelay("c1"), 216);
    now.mockReturnValue(1100);
    assert.equal(agentNodeEntranceDelay("n2"), 0);
    now.mockReturnValue(6000);
    assert.equal(agentNodeEntranceDelay("n1"), null);
    assert.equal(agentConnectionEntranceDelay("c1"), null);
    assert.equal(agentNodeEntranceDelay("missing"), null);
});

test("reduced-motion 检测", () => {
    vi.stubGlobal("matchMedia", () => ({ matches: true }));
    assert.equal(prefersReducedMotion(), true);
    vi.stubGlobal("matchMedia", () => ({ matches: false }));
    assert.equal(prefersReducedMotion(), false);
});
