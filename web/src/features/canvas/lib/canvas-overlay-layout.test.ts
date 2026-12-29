import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    placeCanvasNodeToolbar,
    canvasBottomRowLayout,
    canvasNodePanelBounds,
    canvasOverlayBounds,
    canvasToolbarLayoutLevel,
    resolveCanvasToolbarLevel,
    nextCanvasOverlayZIndex,
    placeCanvasFloatingToolPanel,
    placeCanvasNodePanel,
    resetCanvasOverlayZIndexForTest,
    resolveCanvasNodePanelWidth,
    subscribeCanvasNodePanelBounds,
    updateCanvasNodePanelBounds,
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
    // 三档折叠带 16px 展开迟滞：临界点不会反复来回折叠。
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

test("节点面板放置与互相避让", () => {
    const bounds = { left: 20, top: 20, right: 1000, bottom: 700 };
    const placed = placeCanvasNodePanel(node({ x: 100, y: 400 }), { x: 0, y: 0, k: 1 }, bounds, { width: 300, height: 200 });
    assert.equal(placed.placement, "above");
    const below = placeCanvasNodePanel(node({ x: 100, y: 40 }), { x: 0, y: 0, k: 1 }, bounds, { width: 300, height: 100 });
    assert.equal(below.placement, "below");
});

const safe = { left: 100, top: 72, right: 2188, bottom: 920 };
const viewport = { x: 0, y: 0, k: 1 };
const toolbar = { width: 540, height: 42 };
const textAt = (y: number) => ({ ...node({ x: 850, y }), width: 500, height: 150 });

test("2200×1000 文本工具条顶部贴安全区，中间留 30，底边面板上翻后留 8", () => {
    for (const [y, top] of [[48, 114], [320, 290], [800, 582]]) {
        const text = textAt(y);
        const { left, top: panelTop } = placeCanvasNodePanel(text, viewport, safe, { width: 750, height: 200 });
        const panel = { left, top: panelTop, right: left + 750, bottom: panelTop + 200 };
        assert.deepEqual(placeCanvasNodeToolbar(text, viewport, safe, toolbar, [panel]), { left: 1100, top });
    }
});

test("平移缩放、左右侧栏挤压和换行只按实测宽度约束中心", () => {
    const place = (x: number, right = safe.right) => placeCanvasNodeToolbar(textAt(320), { x, y: 20, k: 0.5 }, { ...safe, right }, toolbar, []);
    assert.deepEqual(place(0), { left: 550, top: 150 });
    assert.equal(place(-500).left, 370);
    assert.equal(place(1700).left, 1918);
    assert.equal(place(1700, 1400).left, 1130);
    assert.equal(place(0, 500).left, 300);
});

test("面板延迟挂载、增高、卸载均沿同一中心重新定位", async () => {
    const container = document.createElement("div");
    const panel = document.createElement("div");
    const place = () => placeCanvasNodeToolbar(textAt(800), viewport, safe, toolbar, canvasNodePanelBounds(container));
    const results = [place()];
    const stop = subscribeCanvasNodePanelBounds(container, () => results.push(place()));
    for (const top of [600, 450, null]) {
        await Promise.resolve();
        updateCanvasNodePanelBounds(container, panel, top === null ? null : { left: 725, top, right: 1475, bottom: 790 });
    }
    stop();
    assert.deepEqual(results, [770, 592, 442, 770].map((top) => ({ left: 1100, top })));
});

test("上方不足时改在面板下方，两侧都不足时保持安全区顶部和水平中心", () => {
    const place = (bottom: number) => placeCanvasNodeToolbar(textAt(320), viewport, safe, toolbar, [{ left: 725, top: 90, right: 1475, bottom }]);
    assert.deepEqual(place(480), { left: 1100, top: 530 });
    assert.deepEqual(place(900), { left: 1100, top: 114 });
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

test("节点面板边界注册与层级序列", () => {
    const container = document.createElement("div");
    const panel = document.createElement("div");
    container.append(panel);
    document.body.append(container);
    let events = 0;
    const unsubscribe = subscribeCanvasNodePanelBounds(container, () => events++);
    updateCanvasNodePanelBounds(container, panel, { left: 1, top: 2, right: 3, bottom: 4 });
    updateCanvasNodePanelBounds(container, panel, { left: 1, top: 2, right: 3, bottom: 4 });
    assert.equal(events, 1);
    assert.deepEqual(canvasNodePanelBounds(container), [{ left: 1, top: 2, right: 3, bottom: 4 }]);
    updateCanvasNodePanelBounds(container, panel, null);
    assert.equal(events, 2);
    assert.deepEqual(canvasNodePanelBounds(container), []);
    unsubscribe();

    resetCanvasOverlayZIndexForTest();
    const first = nextCanvasOverlayZIndex();
    const second = nextCanvasOverlayZIndex();
    assert.ok(second > first);
    container.remove();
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
