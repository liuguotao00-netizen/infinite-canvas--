import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { createCanvasNodeResizeMotion } from "./canvas-node-resize-motion";

function node(id: string, size: string, extra: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 200, height: 200, metadata: { size }, ...extra };
}

test("尺寸比例变化触发临时几何过渡，不写节点文档", () => {
    const handles: { update?: (progress: number) => void; complete?: () => void } = {};
    let stopped = 0;
    const motion = createCanvasNodeResizeMotion((onUpdate, onComplete) => {
        handles.update = onUpdate;
        handles.complete = onComplete;
        return () => {
            stopped += 1;
        };
    });
    let nodeFrames = 0;
    let globalFrames = 0;
    const unsubscribeNode = motion.subscribeNode("n1", () => nodeFrames++);
    const unsubscribe = motion.subscribe(() => globalFrames++);

    const first = node("n1", "1:1");
    motion.sync([first], true);
    const resized = { ...node("n1", "16:9"), width: 300, height: 200 };
    motion.sync([first, resized], true);
    assert.ok(handles.update && handles.complete);
    assert.equal(motion.getGeometry("n1")?.width, 200);
    handles.update!(0.5);
    assert.equal(motion.getGeometry("n1")?.width, 250);
    const resolved = motion.resolveNode(resized);
    assert.equal(resolved.width, 250);
    assert.equal(resolved.height, 200);
    handles.complete!();
    assert.equal(motion.getGeometry("n1"), undefined);
    assert.ok(nodeFrames > 0 && globalFrames > 0);

    motion.sync([first, resized], false);
    motion.reset();
    assert.ok(stopped >= 0);
    unsubscribeNode();
    unsubscribe();
});

test("reduced motion 或锁定/自由缩放节点跳过过渡", () => {
    let starts = 0;
    const motion = createCanvasNodeResizeMotion((_onUpdate, onComplete) => {
        starts += 1;
        onComplete();
        return () => undefined;
    });
    const first = node("n1", "1:1");
    motion.sync([first], true);
    motion.sync([first, node("n1", "16:9")], false);
    assert.equal(starts, 0);
    motion.sync([node("n2", "1:1"), node("n2", "16:9", { metadata: { size: "16:9", locked: true } })], true);
    assert.equal(starts, 0);
    motion.reset();
});
