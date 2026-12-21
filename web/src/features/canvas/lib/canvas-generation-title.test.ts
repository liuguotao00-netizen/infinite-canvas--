import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { buildGenerationNodeTitle, manualNodeTitle } from "./canvas-generation-title";
import { commitCanvasGenerationResult } from "./canvas-generation-result";

function node(partial: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return {
        id: "node-1",
        type: CanvasNodeType.Image,
        title: "手改名",
        position: { x: 0, y: 0 },
        width: 100,
        height: 80,
        metadata: { status: "loading", taskId: "task-1" },
        ...partial,
    };
}

test("manualNodeTitle keeps title only when manualTitle is true", () => {
    assert.equal(manualNodeTitle(node({ metadata: { manualTitle: true } })), "手改名");
    assert.equal(manualNodeTitle(node({ metadata: { manualTitle: false } })), undefined);
    assert.equal(manualNodeTitle(node({ metadata: {} })), undefined);
    assert.equal(manualNodeTitle(node({ title: "   ", metadata: { manualTitle: true } })), undefined);
});

test("buildGenerationNodeTitle uses prompt summary", () => {
    assert.equal(buildGenerationNodeTitle("一只猫坐在沙发上喝咖啡看报纸", "Generated Image"), "一只猫坐在沙发上喝咖啡看报纸");
    assert.equal(buildGenerationNodeTitle("风格 @[skill:skill-1] 配图", "Generated Image"), "风格 技能包 配图");
    assert.equal(buildGenerationNodeTitle("", "Generated Image"), "Generated Image");
});

test("generation commit keeps title when manualTitle is true", () => {
    const before = node({ metadata: { status: "loading", taskId: "task-1", manualTitle: true } });
    const live = node({ metadata: { status: "loading", taskId: "task-1", manualTitle: true } });
    const result = node({ title: "提示词摘要", metadata: { status: "success", taskId: "task-1", content: "https://cdn.example/a.png" } });
    const committed = commitCanvasGenerationResult([live], before, result, "task-1");
    assert.equal(committed[0]?.title, "手改名");
});
