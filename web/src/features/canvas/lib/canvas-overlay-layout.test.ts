import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    placeCanvasNodeToolbar,
    canvasBottomRowLayout,
    canvasOverlayBounds,
    canvasToolbarLayoutLevel,
    resolveCanvasToolbarLevel,
    nextCanvasOverlayZIndex,
    placeCanvasFloatingToolPanel,
    placeCanvasNodePanel,
    resetCanvasOverlayZIndexForTest,
    resolveCanvasNodePanelWidth,
} from "./canvas-overlay-layout";

function node(position: { x: number; y: number }): CanvasNodeData {
    return { id: "n1", type: CanvasNodeType.Text, title: "n", position, width: 200, height: 100 };
}

test("画布浮层边界与底部行布局", () => {
    const bounds = canvasOverlayBounds({ width: 1200, height: 800 }, { left: 100, top: 80, right: 1000, bottom: 700 });
    assert.deepEqual(bounds, { left: 100, top: 80, right: 1000, bottom: 700 });
    const beside = canvasBottomRowLayout({ left: 100, right: 400 }, { left: 100, right: 1000 }, 500, 12);
    assert.equal(beside.stacked, false);
    assert.ok(beside.shift >= 0);
    const stacked = canvasBottomRowLayout({ left: 100, right: 500 }, { left: 100, right: 800 }, 400, 12);
    assert.equal(stacked.stacked, true);
    assert.equal(canvasToolbarLayoutLevel(300, [0, 400, 200], 2), 2);
    assert.equal(canvasToolbarLayoutLevel(350, [0, 400, 300], 2), 2);
    assert.equal(canvasToolbarLayoutLevel(250, [0, 400, 200], 1), 2);
    assert.equal(canvasToolbarLayoutLevel(250, [0, 400, 200], 2), 2);
    assert.equal(canvasToolbarLayoutLevel(250, [0, 200, 200], 2), 1);
    const widths = [420, 320, 220];
    assert.equal(resolveCanvasToolbarLevel(400, widths, 0), 1);
    assert.equal(resolveCanvasToolbarLevel(336, widths, 0), 1);
    assert.equal(resolveCanvasToolbarLevel(336, widths, 1), 1);
    assert.equal(resolveCanvasToolbarLevel(320, widths, 1), 1);
    assert.equal(resolveCanvasToolbarLevel(319, widths, 1), 2);
    assert.equal(resolveCanvasToolbarLevel(236, widths, 1), 2);
    assert.equal(resolveCanvasToolbarLevel(236, widths, 2), 2);
    assert.equal(resolveCanvasToolbarLevel(218, widths, 2), 2);
    assert.equal(resolveCanvasToolbarLevel(336, widths, 2), 1);
});

test("节点面板固定锚定在节点正下方居中，靠底/靠边时不翻转上盖节点", () => {
    const bounds = { left: 20, top: 20, right: 1000, bottom: 700 };
    const nearBottom = placeCanvasNodePanel(node({ x: 100, y: 580 }), { x: 0, y: 0, k: 1 }, bounds, { width: 300, height: 200 });
    assert.deepEqual(nearBottom, { left: 50, top: 690, placement: "below" });
    const below = placeCanvasNodePanel(node({ x: 100, y: 40 }), { x: 0, y: 0, k: 1 }, bounds, { width: 300, height: 100 });
    assert.deepEqual(below, { left: 50, top: 150, placement: "below" });
});

const safe = { left: 100, top: 72, right: 2188, bottom: 920 };
const viewport = { x: 0, y: 0, k: 1 };
const textAt = (y: number) => ({ ...node({ x: 850, y }), width: 500, height: 150 });

test("节点工具条始终固定锚定在节点正上方居中（靠顶边/出顶边时不翻转到下方或侧跳到面板旁）", () => {
    for (const [y, expectedTop] of [
        [-40, -70],
        [48, 18],
        [320, 290],
        [800, 770],
    ] as const) {
        const text = textAt(y);
        assert.deepEqual(placeCanvasNodeToolbar(text, viewport), {
            left: 1100,
            top: expectedTop,
            placement: "above",
        });
    }
});

test("平移缩放、极小缩放隐藏标题与拖拽偏移在工具条和面板上严格同步", () => {
    // k=0.5 >= 0.35 仍有外部标题（屏幕固定 24px + 6px gap）：nodeTop = 20 + 320 * 0.5 = 180 -> top = 150
    assert.deepEqual(placeCanvasNodeToolbar(textAt(320), { x: 0, y: 20, k: 0.5 }), {
        left: 550,
        top: 150,
        placement: "above",
    });
    // k=0.25 < 0.35 无外部标题：gap=10，nodeTop = 20 + 320 * 0.25 = 100 -> top = 90
    assert.deepEqual(placeCanvasNodeToolbar(textAt(320), { x: 0, y: 20, k: 0.25 }), {
        left: 275,
        top: 90,
        placement: "above",
    });
    // 拖拽偏移同步
    const draggedPanel = placeCanvasNodePanel(textAt(320), viewport, safe, { width: 750, height: 200 }, { x: 40, y: 30 });
    assert.equal(draggedPanel.left, 1100 + 40 - 375);
    assert.equal(draggedPanel.top, 320 + 30 + 150 + 10);
    const draggedToolbar = placeCanvasNodeToolbar(textAt(320), viewport, { x: 40, y: 30 });
    assert.deepEqual(draggedToolbar, { left: 1140, top: 320, placement: "above" });
});

test("节点编辑面板宽度与影策一致：文本/媒体最小 720，配置节点 680，最大 920", () => {
    const bounds = { left: 20, top: 20, right: 1600, bottom: 900 };
    const text = node({ x: 100, y: 40 });
    assert.equal(resolveCanvasNodePanelWidth(text, { x: 0, y: 0, k: 1 }), 720);
    assert.equal(resolveCanvasNodePanelWidth({ ...text, type: CanvasNodeType.Config }, { x: 0, y: 0, k: 1 }), 680);
    assert.equal(resolveCanvasNodePanelWidth({ ...text, width: 900 }, { x: 0, y: 0, k: 1 }), 920);
    assert.equal(resolveCanvasNodePanelWidth({ ...text, width: 240 }, { x: 0, y: 0, k: 2 }), 720);
    const placed = placeCanvasNodePanel(text, { x: 500, y: 0, k: 1 }, bounds, { width: 720, height: 200 });
    assert.equal(placed.left, 340);
});

test("轻量浮层层级序列递增", () => {
    resetCanvasOverlayZIndexForTest();
    const first = nextCanvasOverlayZIndex();
    const second = nextCanvasOverlayZIndex();
    assert.ok(second > first);
});

test("placeCanvasFloatingToolPanel 优先锚定节点右侧，右侧不足自动左翻，两侧不足居中钳位并支持手动偏移", () => {
    const bounds = { left: 20, top: 60, right: 1400, bottom: 900 };
    const panelSize = { width: 700, height: 500 };

    const rightPlaced = placeCanvasFloatingToolPanel(node({ x: 100, y: 200 }), viewport, bounds, panelSize);
    assert.equal(rightPlaced.side, "right");
    assert.equal(rightPlaced.left, 100 + 200 + 16);

    const leftPlaced = placeCanvasFloatingToolPanel(node({ x: 960, y: 200 }), viewport, bounds, panelSize);
    assert.equal(leftPlaced.side, "left");
    assert.equal(leftPlaced.left, 960 - 16 - 700);

    const clamped = placeCanvasFloatingToolPanel(node({ x: 560, y: 200 }), viewport, bounds, panelSize, { x: 9999, y: -9999 });
    assert.equal(clamped.side, "center");
    assert.equal(clamped.left, bounds.right - panelSize.width);
    assert.equal(clamped.top, bounds.top);
});
