import { expect, test, type Page } from "@playwright/test";
import { installE2EFixture } from "./fixtures";

async function openCanvas(page: Page) {
    const fixture = await installE2EFixture(page);
    fixture.state.loggedIn = true;
    await page.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
    const source = page.locator('[data-node-id="node-a"]').first();
    await expect(source).toBeVisible({ timeout: 15000 });
    await expect(page.locator('[data-node-id="node-gen"]').first()).toContainText("mock 上游失败", { timeout: 15000 });
    return source;
}

async function sampleUnderlayConnectionPixels(page: Page, fromNodeId: string, toNodeId: string) {
    return page.evaluate(({ fromId, toId }) => {
        const canvas = document.querySelector<HTMLCanvasElement>("[data-canvas-leafer-underlay] canvas");
        const fromEl = document.querySelector<HTMLElement>(`.node-element[data-node-id="${fromId}"]`);
        const toEl = document.querySelector<HTMLElement>(`.node-element[data-node-id="${toId}"]`);
        if (!canvas || !fromEl || !toEl) {
            return { ready: false, paintedPixels: 0, paintedColumns: 0, sampleWidth: 0 };
        }
        const canvasRect = canvas.getBoundingClientRect();
        if (canvas.width <= 0 || canvas.height <= 0 || canvasRect.width <= 0 || canvasRect.height <= 0) {
            return { ready: false, paintedPixels: 0, paintedColumns: 0, sampleWidth: 0 };
        }
        const fromRect = fromEl.getBoundingClientRect();
        const toRect = toEl.getBoundingClientRect();
        const scaleX = canvas.width / canvasRect.width;
        const scaleY = canvas.height / canvasRect.height;

        // 采样源节点右端口到目标节点左端口之间的水平走廊，排除节点本体边界，仅检测 Leafer underlay 静态连线像素。
        const leftCss = Math.min(fromRect.right, toRect.left) + 6;
        const rightCss = Math.max(fromRect.right, toRect.left) - 6;
        const fromCenterY = fromRect.top + fromRect.height / 2;
        const toCenterY = toRect.top + toRect.height / 2;
        const topCss = Math.min(fromCenterY, toCenterY) - 24;
        const bottomCss = Math.max(fromCenterY, toCenterY) + 24;

        const sx = Math.max(0, Math.floor((leftCss - canvasRect.left) * scaleX));
        const sy = Math.max(0, Math.floor((topCss - canvasRect.top) * scaleY));
        const ex = Math.min(canvas.width, Math.ceil((rightCss - canvasRect.left) * scaleX));
        const ey = Math.min(canvas.height, Math.ceil((bottomCss - canvasRect.top) * scaleY));
        const sw = Math.max(0, ex - sx);
        const sh = Math.max(0, ey - sy);
        if (sw === 0 || sh === 0) {
            return { ready: true, paintedPixels: 0, paintedColumns: 0, sampleWidth: 0 };
        }

        const probe = document.createElement("canvas");
        probe.width = sw;
        probe.height = sh;
        const ctx = probe.getContext("2d");
        if (!ctx) return { ready: false, paintedPixels: 0, paintedColumns: 0, sampleWidth: sw };
        ctx.drawImage(canvas, sx, sy, sw, sh, 0, 0, sw, sh);
        const { data } = ctx.getImageData(0, 0, sw, sh);
        let paintedPixels = 0;
        const columns = new Set<number>();
        for (let y = 0; y < sh; y += 1) {
            for (let x = 0; x < sw; x += 1) {
                if ((data[(y * sw + x) * 4 + 3] ?? 0) > 0) {
                    paintedPixels += 1;
                    columns.add(x);
                }
            }
        }
        return { ready: true, paintedPixels, paintedColumns: columns.size, sampleWidth: sw };
    }, { fromId: fromNodeId, toId: toNodeId });
}

test("打开已有含连线项目时，首屏 Leafer 图形层直接渲染可见静态连线", async ({ page }) => {
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));

    // 1. 已有含 conn-1（node-a -> node-b）的项目首屏加载，不做任何拖拽/缩放/点击操作。
    await openCanvas(page);
    await expect(page.locator('[data-node-id="node-b"]').first()).toBeVisible({ timeout: 15_000 });
    await expect(page.locator("[data-canvas-leafer-underlay] canvas")).toHaveCount(1);
    await expect(page.locator('path[data-connection-id="conn-1"]')).toHaveCount(1);

    await expect.poll(async () => {
        const sample = await sampleUnderlayConnectionPixels(page, "node-a", "node-b");
        return sample.ready && sample.sampleWidth > 20 && sample.paintedPixels > 0 && sample.paintedColumns >= Math.floor(sample.sampleWidth * 0.8);
    }, { timeout: 10_000 }).toBe(true);

    // 2. 反向对照：同等坐标但无连线项目，首屏 underlay 同走廊区域像素应完全透明（排除非连线像素假通过）。
    const emptyPage = await page.context().newPage();
    emptyPage.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    const emptyFixture = await installE2EFixture(emptyPage);
    emptyFixture.state.loggedIn = true;
    emptyFixture.project.connections = [];
    await emptyPage.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
    await expect(emptyPage.locator('[data-node-id="node-a"]').first()).toBeVisible({ timeout: 15_000 });
    await expect(emptyPage.locator('[data-node-id="node-b"]').first()).toBeVisible({ timeout: 15_000 });
    await expect(emptyPage.locator("[data-canvas-leafer-underlay] canvas")).toHaveCount(1);
    await expect.poll(async () => {
        const sample = await sampleUnderlayConnectionPixels(emptyPage, "node-a", "node-b");
        return sample.ready && sample.sampleWidth > 20 ? sample.paintedPixels : -1;
    }, { timeout: 10_000 }).toBe(0);
    await emptyPage.close();
    expect(pageErrors).toEqual([]);
});

test("端口点击出菜单，Esc 与点外关闭；重复连线警告且不创建节点", async ({ page }) => {
    const source = await openCanvas(page);
    const handle = source.locator('[data-connection-handle="right"]');
    const menu = page.locator("[data-connection-create-menu]");
    await source.hover();
    await handle.click();
    await expect(menu).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(menu).toHaveCount(0);
    await source.hover();
    await handle.click();
    await expect(menu).toBeVisible();
    await page.mouse.click(870, 370);
    await expect(menu).toHaveCount(0);
    await source.hover();
    await handle.hover();
    await page.mouse.down();
    const target = await page.locator('[data-node-id="node-b"]').first().boundingBox();
    await page.mouse.move(target!.x + 40, target!.y + 40, { steps: 8 });
    await page.mouse.up();
    await expect(page.getByText("这两个节点已连接")).toBeVisible();
    await expect(menu).toHaveCount(0);
    await expect(page.locator(".node-element[data-node-id]")).toHaveCount(3);
});

async function exposedPoint(node: ReturnType<Page["locator"]>) {
    return node.evaluate((element) => {
        const rect = element.getBoundingClientRect();
        const nonDraggable = 'input,textarea,select,button,a[href],[contenteditable]:not([contenteditable="false"]),[role="textbox"],[data-canvas-no-drag],[data-resize-handle],[data-connection-handle]';
        for (let y = rect.top + 20; y < rect.bottom - 20; y += 8) {
            for (let x = rect.left + 20; x < rect.right - 20; x += 8) {
                const hit = document.elementFromPoint(x, y);
                if (hit?.closest("[data-node-id]") === element && !hit.closest(nonDraggable)) return { x, y };
            }
        }
        for (let y = rect.top + 6; y < rect.bottom - 6; y += 6) {
            for (let x = rect.left + 6; x < rect.right - 6; x += 6) {
                const hit = document.elementFromPoint(x, y);
                if (hit?.closest("[data-node-id]") === element && !hit.closest(nonDraggable)) return { x, y };
            }
        }
        return null;
    });
}

for (const [location, y] of [["顶部", 48], ["中部", 320], ["底边", 800]] as const) {
    test(`宽画布${location}文本节点：工具条与编辑面板纵向分离、水平居中`, async ({ page }) => {
        await page.setViewportSize({ width: 2200, height: 1000 });
        const fixture = await installE2EFixture(page);
        fixture.state.loggedIn = true;
        fixture.project.nodes = [{ id: "text-only", type: "text", title: "说明文本", position: { x: 850, y }, width: 500, height: 150, metadata: { content: "说明", prompt: "写一段说明", status: "success" } }];
        fixture.project.connections = [];
        await page.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
        const node = page.locator('.node-element[data-node-id="text-only"]');
        await expect(node).toBeVisible({ timeout: 15000 });
        await node.click();
        const toolbar = page.locator(".canvas-node-hover-toolbar");
        const panel = page.locator("[data-canvas-node-panel]");
        await expect(panel).toBeVisible();
        await expect(toolbar).toBeVisible();
        const verify = async () => {
            const [n, t, p] = await Promise.all([node, toolbar, panel].map((item) => item.boundingBox()));
            if (!n || !t || !p) throw new Error("节点或浮层未显示");
            const coords = JSON.stringify({ n, t, p });
            const center = n.x + n.width / 2;
            expect(Math.abs(t.x + t.width / 2 - center), coords).toBeLessThanOrEqual(2);
            expect(Math.abs(p.x + p.width / 2 - center), coords).toBeLessThanOrEqual(2);
            expect(t.y + t.height <= p.y || p.y + p.height <= t.y, coords).toBe(true);
            expect(Math.abs(p.width - Math.min(920, Math.max(720, n.width * 1.5))), coords).toBeLessThanOrEqual(2);
            return { n, t, p };
        };
        const { n, t, p } = await verify();
        expect(Math.abs(n.y - y)).toBeLessThanOrEqual(2);
        expect(p.x).toBeGreaterThan(t.width + 100);
        if (location === "底边") expect(p.y + p.height).toBeLessThan(n.y);
        else expect(p.y).toBeGreaterThan(n.y + n.height);
        if (location !== "中部") return;
        await page.mouse.move(n.x + n.width / 2, n.y + n.height / 2);
        await page.keyboard.down("Control");
        await page.mouse.wheel(0, -120);
        await page.keyboard.up("Control");
        await expect.poll(async () => (await node.boundingBox())!.width).toBeGreaterThan(n.width);
        await expect(async () => { await verify(); }).toPass({ timeout: 3000 });
    });
}

test("节点拖动期间隐藏悬浮工具条与节点操作面板，拖动结束后恢复", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 1100 });
    const nodeA = await openCanvas(page);
    const nodeB = page.locator('[data-node-id="node-b"]').first();
    await nodeA.click();
    const panel = page.locator("[data-canvas-node-panel]");
    const toolbar = page.locator(".canvas-node-hover-toolbar");
    const selectionToolbar = page.locator("[data-canvas-selection-toolbar]");
    await expect(panel).toBeVisible();
    await expect(toolbar).toBeVisible();
    const before = await nodeA.boundingBox();
    const safeLeft = await page.locator("[data-canvas-viewport]").first().evaluate((canvas) => Math.max(
        canvas.getBoundingClientRect().left,
        ...Array.from(document.querySelectorAll("[data-canvas-floating-nav],[data-canvas-side-panel]"), (item) => item.getBoundingClientRect().right),
    ) + 12);
    const bar = await toolbar.boundingBox();
    expect(Math.abs(bar!.x - Math.max(safeLeft, before!.x + (before!.width - bar!.width) / 2))).toBeLessThanOrEqual(2);

    const point = await exposedPoint(nodeA);
    expect(point).toBeTruthy();
    await page.mouse.move(point!.x, point!.y);
    await page.mouse.down();
    await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => resolve())));
    expect(await panel.count()).toBe(0);
    expect(await toolbar.count()).toBe(0);
    await page.mouse.move(point!.x + 80, point!.y + 60, { steps: 6 });
    await expect(page.locator('[data-canvas-node-dragging="true"]')).toHaveCount(1);
    await expect(panel).toHaveCount(0);
    await expect(toolbar).toHaveCount(0);
    await page.mouse.up();
    await expect(panel).toBeVisible();
    await expect(toolbar).toBeVisible();
    const after = await nodeA.boundingBox();
    expect(after!.x - before!.x).toBeGreaterThan(70);
    expect(Math.abs((await panel.boundingBox())!.y - after!.y - after!.height - 10)).toBeLessThanOrEqual(2);

    // 关闭面板后验证多选工具条在节点移动期间同样隐藏。
    await page.keyboard.press("Escape");
    await expect(panel).toHaveCount(0);
    const canvas = page.locator("[data-canvas-viewport]").first();
    const canvasBox = await canvas.boundingBox();
    const boxA = await nodeA.boundingBox();
    const boxB = await nodeB.boundingBox();
    expect(canvasBox && boxA && boxB).toBeTruthy();
    const startX = Math.max(canvasBox!.x + 16, Math.min(boxA!.x, boxB!.x) - 24);
    const startY = Math.max(canvasBox!.y + 76, Math.min(boxA!.y, boxB!.y) - 24);
    const endX = Math.max(boxA!.x + boxA!.width, boxB!.x + boxB!.width) + 24;
    const endY = Math.max(boxA!.y + boxA!.height, boxB!.y + boxB!.height) + 24;
    await page.mouse.move(startX, startY);
    await page.mouse.down();
    await page.mouse.move(endX, endY, { steps: 6 });
    await page.mouse.up();
    await expect(selectionToolbar).toBeVisible();
    const dragStart = await exposedPoint(nodeA);
    expect(dragStart).toBeTruthy();
    await page.mouse.move(dragStart!.x, dragStart!.y);
    await page.mouse.down();
    await page.mouse.move(dragStart!.x + 60, dragStart!.y + 40, { steps: 6 });
    await expect(selectionToolbar).toHaveCount(0);
    await page.mouse.up();
});

test("resize 只预览，Esc 恢复；空白连线创建节点与边可一次撤销", async ({ page }) => {
    const node = await openCanvas(page);
    const initial = await node.boundingBox();
    await node.hover();
    await node.locator('[data-resize-handle="bottom-right"]').hover();
    await page.mouse.down();
    await page.mouse.move(initial!.x + initial!.width + 90, initial!.y + initial!.height + 80, { steps: 8 });
    await expect.poll(async () => (await node.boundingBox())!.width).toBeGreaterThan(initial!.width);
    await page.keyboard.press("Escape");
    await page.mouse.up();
    await expect.poll(async () => (await node.boundingBox())!.width).toBe(initial!.width);
    await node.hover();
    await node.locator('[data-connection-handle="right"]').hover();
    await page.mouse.down();
    await page.mouse.move(570, 450, { steps: 8 });
    await page.mouse.up();
    const menu = page.locator("[data-connection-create-menu]");
    await expect(menu).toBeVisible();
    await menu.getByText("文本生成", { exact: true }).click();
    await expect(page.locator(".node-element[data-node-id]")).toHaveCount(4);
    await page.keyboard.press("Control+z");
    await expect(page.locator(".node-element[data-node-id]")).toHaveCount(3);
});
