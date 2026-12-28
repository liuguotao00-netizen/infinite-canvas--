import { expect, test } from "@playwright/test";

import { installE2EFixture } from "./fixtures";

/**
 * 前端确定性 E2E 流程（全部 API 由夹具 mock，不依赖真实后端/数据库/Redis）：
 * 1. 登录 → 画布列表 → 画布拖拽/mock 失败任务轮询 → 刷新恢复本地编辑；
 * 2. 分享链接公开只读访问与关联节点高亮；
 * 3. 管理端登录 → 日志合并/失败任务批量恢复 → 存储设置默认关闭内网代理且无手工刷新。
 */
test("登录后可打开画布、拖拽节点并在刷新后恢复", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));

    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByPlaceholder("注册时填写的昵称").fill("tester");
    await page.getByPlaceholder("请输入密码").fill("secret-pass");
    await page.getByText("我已阅读并同意").click();
    await page.locator('button[type="submit"]').first().evaluate((element) => (element as HTMLButtonElement).click());
    await expect(page).not.toHaveURL(/\/login(?:\?|$)/, { timeout: 15_000 });
    expect(fixture.state.loginRequests[0]?.username).toBe("tester");

    await page.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
    const node = page.locator('[data-node-id="node-a"]').first();
    await expect(node).toBeVisible({ timeout: 15_000 });
    await expect(page.locator('[data-node-id="node-b"]').first()).toBeVisible();
    // mock 生成任务轮询：失败终态写回节点（无媒体失败不能永久 loading）并展示重试入口。
    const generationNode = page.locator('[data-node-id="node-gen"]').first();
    await expect(generationNode).toContainText("mock 上游失败", { timeout: 15_000 });
    await expect(generationNode.getByRole("button", { name: "重试" })).toBeVisible();

    const box = await node.boundingBox();
    expect(box).not.toBeNull();
    const beforeTransform = await node.evaluate((element) => element.style.transform);
    await page.mouse.move(box!.x + box!.width / 2, box!.y + box!.height / 2);
    await page.mouse.down();
    await page.mouse.move(box!.x + box!.width / 2 + 120, box!.y + box!.height / 2 + 80, { steps: 8 });
    await expect.poll(() => node.evaluate((element) => element.style.translate)).not.toBe("");
    await expect(page.locator('[data-canvas-node-dragging="true"]')).toHaveCount(1);
    await expect(page.locator("[data-canvas-leafer-underlay] canvas")).toHaveCount(1);
    await page.mouse.up();
    await expect(page.locator('[data-canvas-node-dragging="true"]')).toHaveCount(0);
    await expect.poll(async () => node.evaluate((element) => element.style.transform)).not.toBe(beforeTransform);
    const draggedTransform = await node.evaluate((element) => element.style.transform);
    // 等待拖拽位置操作同步到后端（PATCH operations），确保刷新可恢复最新位置。
    await expect.poll(
        () => fixture.state.operations.some((entry) => entry.operations.some((op) => {
            const record = op as { type?: string; id?: string; patch?: Record<string, unknown> };
            return record.type === "patch_node" && record.id === "node-a" && Boolean(record.patch && ("position.x" in record.patch || "position.y" in record.patch));
        })),
        { timeout: 10_000 },
    ).toBe(true);

    // 刷新后应从本地 durable 文档/远端状态恢复拖拽后的位置，而不是重置。
    await page.reload({ waitUntil: "domcontentloaded" });
    const reloaded = page.locator('[data-node-id="node-a"]').first();
    await expect(reloaded).toBeVisible({ timeout: 15_000 });
    await expect.poll(async () => reloaded.evaluate((element) => element.style.transform), { timeout: 10_000 }).toBe(draggedTransform);
    // 刷新后 mock 生成节点重新轮询失败任务并恢复错误态/重试入口。
    await expect(page.locator('[data-node-id="node-gen"]').first()).toContainText("mock 上游失败", { timeout: 15_000 });
    expect(pageErrors).toEqual([]);
});

test("Agent API 模式消费服务端 Run 事件流并展示思考、工具卡与正文", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));

    await loginAs(page, "tester");
    await page.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
    const openAgent = page.getByRole("button", { name: "Agent", exact: true });
    if (await openAgent.isVisible().catch(() => false)) {
        await openAgent.click();
    } else {
        await openAgent.waitFor({ state: "visible", timeout: 15_000 }).catch(() => undefined);
        if (await openAgent.isVisible().catch(() => false)) await openAgent.click();
    }
    const input = page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" });
    await expect(input).toBeVisible({ timeout: 15_000 });
    const modelButton = page.getByRole("button", { name: "选择模型" });
    await expect(modelButton).toBeVisible();
    await modelButton.click();
    const thinkingSlider = page.getByRole("slider", { name: "推理强度" });
    await expect(thinkingSlider).toBeVisible();
    // 等待 Popover 入场动画结束、滑轨几何尺寸稳定后再点击中点，避免固定延时抖动。
    await expect.poll(async () => thinkingSlider.evaluate((element) => {
        const rect = element.getBoundingClientRect();
        const popover = element.closest<HTMLElement>(".ant-popover");
        const opacity = popover ? Number.parseFloat(getComputedStyle(popover).opacity || "1") : 1;
        const animating = popover ? popover.getAnimations().some((animation) => animation.playState === "running") : false;
        return rect.width > 20 && rect.height > 0 && opacity >= 0.99 && !animating;
    }), { timeout: 5_000 }).toBe(true);
    const sliderBox = await thinkingSlider.boundingBox();
    expect(sliderBox).not.toBeNull();
    await page.mouse.click(sliderBox!.x + sliderBox!.width / 2, sliderBox!.y + sliderBox!.height / 2);
    await expect(thinkingSlider).toHaveAttribute("aria-valuetext", "中");
    await thinkingSlider.focus();
    await page.keyboard.press("End");
    await expect(thinkingSlider).toHaveAttribute("aria-valuetext", "高");
    await page.keyboard.press("Escape");
    await expect(thinkingSlider).toBeHidden();
    await input.fill("请读取画布摘要");
    await page.getByRole("button", { name: "发送" }).click();

    await expect(page.getByText("真实流式正文")).toBeVisible({ timeout: 15_000 });
    // 已完成的活动组默认收起，按实际用户路径展开后检查工具与思考内容。
    await page.locator('[data-slot="run-activity"] [data-slot="collapsible-trigger"]').first().click();
    const tool = page.locator('[data-slot="tool-call"]');
    await expect(tool.getByRole("button", { name: /画布摘要.*已完成/ })).toBeVisible();
    await tool.getByRole("button").click();
    await expect(tool.getByText("结果", { exact: true })).toBeVisible();
    await expect(tool.getByText(/画布「E2E 画布」：2 个节点、1 条连线、选中 0 个节点/)).toBeVisible();
    await expect(tool.getByText(/节点类型：图片 1、文本 1/)).toBeVisible();
    await expect(tool).not.toContainText("project-e2e");
    await expect(tool).not.toContainText("node-e2e-1");
    await expect(page.getByText("先读取画布上下文", { exact: false })).toBeVisible();
    const contextButton = page.getByRole("button", { name: "上下文用量" });
    await contextButton.click();
    await expect(page.getByRole("tooltip").getByRole("meter", { name: /画布与引用素材/ })).toBeVisible();
    await expect(page.getByRole("tooltip")).toContainText("12,000 / 106,496");
    expect(fixture.state.agentRunRequests).toHaveLength(1);
    const request = fixture.state.agentRunRequests[0] || {};
    expect(request.projectId).toBe("canvas-e2e");
    expect(typeof request.expectedRevision).toBe("number");
    expect(Number(request.expectedRevision)).toBeGreaterThanOrEqual(1);
    expect(typeof request.thinkingLevel === "string" || typeof request.textThinkingLevel === "string").toBe(true);
    expect(request.textThinkingLevel).toBe("high");
    expect(pageErrors).toEqual([]);
});

test("Agent 结构化等待表单一次作答且完成后交互区不再常驻", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    const fields = [{ id: "selling_point", label: "主打哪个卖点？", kind: "single", options: ["强力去渍", "长效留香"] }];
    const waitingWork = {
        version: 1,
        form: { id: "form-e2e", version: 1, state: "waiting_input", fields, expires: "2030-01-01T00:00:00Z" },
        waiting: { id: "wait-e2e", runtime: "api", kind: "form", runId: "run-e2e", callId: "call-choice", tool: "present_choices", formId: "form-e2e", formVersion: 1, status: "waiting", canResume: false },
    };
    const answeredWork = {
        version: 2,
        form: { id: "form-e2e", version: 1, state: "answered", fields, answers: { selling_point: "强力去渍" }, expires: "2030-01-01T00:00:00Z" },
        waiting: { id: "wait-e2e", runtime: "api", kind: "form", runId: "run-e2e", callId: "call-choice", tool: "present_choices", formId: "form-e2e", formVersion: 1, status: "resumed", canResume: false },
    };
    let answered = false;
    const answerRequests: Array<Record<string, unknown>> = [];
    await page.route("**/api/v1/agent/work?*", (route) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data: answered ? answeredWork : waitingWork }) }));
    await page.route("**/api/v1/agent/work/answer", (route) => {
        answerRequests.push(route.request().postDataJSON() as Record<string, unknown>);
        answered = true;
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data: answeredWork }) });
    });
    await loginAs(page, "tester");
    await page.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
    const openAgent = page.getByRole("button", { name: "Agent", exact: true });
    await openAgent.waitFor({ state: "visible", timeout: 15_000 }).catch(() => undefined);
    if (await openAgent.isVisible().catch(() => false)) await openAgent.click();
    const input = page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" });
    await expect(input).toBeVisible({ timeout: 15_000 });
    // 等待公共模型目录加载完成，避免发送请求与设置初始化竞态。
    await page.getByRole("button", { name: "选择模型" }).click();
    await expect(page.getByText("GPT 5.5").first()).toBeVisible({ timeout: 10_000 });
    await page.keyboard.press("Escape");
    await input.fill("请读取画布摘要");
    await page.getByRole("button", { name: "发送" }).click();
    await expect(page.getByText("真实流式正文")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("主打哪个卖点？")).toBeVisible({ timeout: 10_000 });
    await page.getByText("强力去渍", { exact: true }).click();
    await expect.poll(() => answerRequests.length).toBe(1);
    expect(answerRequests[0]).toMatchObject({ waitingCallId: "wait-e2e", formId: "form-e2e", formVersion: 1, version: 1 });
    await expect(page.getByRole("button", { name: "提交回答" })).toHaveCount(0);
    await expect(page.locator("[data-canvas-interaction-host]")).toHaveCount(0, { timeout: 10_000 });

    await page.reload({ waitUntil: "domcontentloaded" });
    const openAgentAfterReload = page.getByRole("button", { name: "Agent", exact: true });
    await openAgentAfterReload.waitFor({ state: "visible", timeout: 15_000 }).catch(() => undefined);
    if (await openAgentAfterReload.isVisible().catch(() => false)) await openAgentAfterReload.click();
    await expect(page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole("button", { name: "提交回答" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "拒绝回答" })).toHaveCount(0);
    await expect(page.locator("[data-canvas-interaction-host]")).toHaveCount(0);
    await expect(page.locator("[data-form-state='answered']")).toBeVisible();
    await page.getByText("回答已保存 · 查看回答").click();
    await expect(page.locator("[data-interaction-history]")).toContainText("强力去渍");
    expect(answerRequests).toHaveLength(1);
    expect(pageErrors).toEqual([]);
});

test("选区上下文工具栏支持对齐排列并反馈不可连接目标", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await loginAs(page, "tester");
    await page.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
    const nodeA = page.locator('[data-node-id="node-a"]').first();
    const nodeB = page.locator('[data-node-id="node-b"]').first();
    const canvas = page.locator("[data-canvas-viewport]").first();
    await expect(nodeA).toBeVisible({ timeout: 15_000 });
    await expect(nodeB).toBeVisible();
    const canvasBox = await canvas.boundingBox();
    const boxA = await nodeA.boundingBox();
    const boxB = await nodeB.boundingBox();
    expect(canvasBox && boxA && boxB).toBeTruthy();
    await page.mouse.dblclick(canvasBox!.x + canvasBox!.width - 40, canvasBox!.y + 180);
    const createMenu = page.locator("[data-node-create-menu]");
    await expect(createMenu).toBeVisible();
    const createMenuBox = await createMenu.boundingBox();
    expect(createMenuBox).toBeTruthy();
    expect(createMenuBox!.x + createMenuBox!.width).toBeLessThanOrEqual(canvasBox!.x + canvasBox!.width + 1);
    await createMenu.getByRole("button", { name: /创建节点/ }).first().click();
    const submenu = page.locator("[data-node-submenu]");
    await expect(submenu).toBeVisible();
    const submenuBox = await submenu.boundingBox();
    expect(submenuBox).toBeTruthy();
    expect(submenuBox!.x).toBeGreaterThanOrEqual(canvasBox!.x - 1);
    expect(submenuBox!.x + submenuBox!.width).toBeLessThanOrEqual(canvasBox!.x + canvasBox!.width + 1);
    await page.keyboard.press("Escape");
    await expect(createMenu).toHaveCount(0);
    await page.mouse.move(Math.max(canvasBox!.x + 16, Math.min(boxA!.x, boxB!.x) - 24), Math.max(canvasBox!.y + 76, Math.min(boxA!.y, boxB!.y) - 24));
    await page.mouse.down();
    await page.mouse.move(Math.max(boxA!.x + boxA!.width, boxB!.x + boxB!.width) + 24, Math.max(boxA!.y + boxA!.height, boxB!.y + boxB!.height) + 24, { steps: 8 });
    await page.mouse.up();
    const toolbar = page.locator("[data-canvas-selection-toolbar]");
    await expect(toolbar).toBeVisible();
    const scaleBeforeFit = await canvas.evaluate((element) => Number(element.style.getPropertyValue("--canvas-committed-scale")));
    await page.keyboard.press("Control+3");
    await expect.poll(async () => Number(await canvas.evaluate((element) => element.style.getPropertyValue("--canvas-committed-scale"))), { timeout: 5_000 }).not.toBe(scaleBeforeFit);
    await toolbar.getByRole("button", { name: "左对齐" }).click();
    await expect.poll(async () => Math.abs(((await nodeA.boundingBox())?.x || 0) - ((await nodeB.boundingBox())?.x || 0))).toBeLessThan(2);
    await toolbar.getByRole("button", { name: "横向排列" }).click();
    await expect.poll(async () => Math.abs(((await nodeA.boundingBox())?.y || 0) - ((await nodeB.boundingBox())?.y || 0))).toBeLessThan(2);
    await expect.poll(async () => Math.abs(((await nodeB.boundingBox())?.x || 0) - ((await nodeA.boundingBox())?.x || 0))).toBeGreaterThan(250);

    await toolbar.getByRole("button", { name: "创建组" }).click();
    const group = page.locator('[data-node-id^="group-"]').first();
    await expect(group).toBeVisible();
    const groupBox = await group.boundingBox();
    const freshA = await nodeA.boundingBox();
    expect(groupBox && freshA).toBeTruthy();
    await page.mouse.move(freshA!.x + freshA!.width / 2, freshA!.y + freshA!.height / 2);
    const handle = nodeA.locator('[data-connection-handle="right"]').first();
    const handleBox = await handle.boundingBox();
    expect(handleBox).toBeTruthy();
    await page.mouse.move(handleBox!.x + handleBox!.width / 2, handleBox!.y + handleBox!.height / 2);
    await page.mouse.down();
    await page.mouse.move(groupBox!.x + 8, groupBox!.y + groupBox!.height - 8, { steps: 8 });
    await page.mouse.up();
    await expect(page.getByText("分组节点不能连接").first()).toBeVisible({ timeout: 5_000 });
    await expect(page.locator("[data-connection-create-menu]")).toHaveCount(0);
    expect(pageErrors).toEqual([]);
});

test("分享画布公开只读并正确高亮关联节点与连线", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));

    await page.goto("/share/canvas/e2e-share-token", { waitUntil: "domcontentloaded" });
    await expect(page.getByText("只读分享")).toBeVisible({ timeout: 15_000 });
    const nodeA = page.locator('[data-node-id="node-a"]').first();
    const nodeB = page.locator('[data-node-id="node-b"]').first();
    await expect(nodeA).toBeVisible();
    await expect(nodeB).toBeVisible();

    await nodeA.click();
    const nodeBState = page.locator('[data-node-id="node-b"] [data-node-state]').first();
    const nodeAState = page.locator('[data-node-id="node-a"] [data-node-state]').first();
    await expect.poll(async () => nodeBState.getAttribute("data-node-state")).toBe("related");
    await expect.poll(async () => nodeAState.getAttribute("data-node-state")).toBe("selected");
    // 只读模式不渲染缩放手柄。
    await expect(page.locator('[data-node-id="node-a"] [data-resize-handle]')).toHaveCount(0);
    // 分享页注入媒体运行时：音频播放器与视频节点可渲染且不抛未装配异常。
    await expect(page.locator('[data-node-id="share-audio"]')).toBeVisible();
    await expect(page.locator('[data-node-id="share-video"]')).toBeVisible();
    await expect(page.locator('[data-node-id="share-video"] video')).toHaveCount(1);
    expect(pageErrors).toEqual([]);
});

test("管理端登录后可查看日志、恢复失败任务与存储设置默认值", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));

    await page.goto("/login?redirect=/admin", { waitUntil: "domcontentloaded" });
    await page.getByPlaceholder("注册时填写的昵称").fill("admin");
    await page.getByPlaceholder("请输入密码").fill("admin-pass");
    await page.getByText("我已阅读并同意").click();
    await page.locator('button[type="submit"]').first().evaluate((element) => (element as HTMLButtonElement).click());
    await expect(page).toHaveURL(/\/admin(?:\?|$|\/)/, { timeout: 15_000 });

    await page.goto("/admin/logs", { waitUntil: "domcontentloaded" });
    await expect(page.getByText("日志").first()).toBeVisible({ timeout: 15_000 });
    const logRow = page.locator("tr", { hasText: "/api/v1/tasks" }).first();
    await expect(logRow).toBeVisible({ timeout: 15_000 });
    await logRow.locator('input[type="checkbox"]').check();
    await page.getByRole("button", { name: /批量恢复/ }).click();
    await expect.poll(() => fixture.state.recoverRequests.length).toBeGreaterThan(0);
    await expect(page.locator(".ant-modal-confirm-body", { hasText: "成功 1 条" })).toBeVisible();

    await page.goto("/admin/storage-settings", { waitUntil: "domcontentloaded" });
    await expect(page.getByText("存储设置").first()).toBeVisible({ timeout: 15_000 });
    // 旧手工刷新按钮与 testedAt 假状态已删除。
    await expect(page.getByRole("button", { name: /刷新状态/ })).toHaveCount(0);
    await expect(page.getByRole("button", { name: /保存存储设置/ })).toBeVisible();
    const proxySwitch = page.locator('[id$="private_storage_allowPrivateProxy"]').first();
    if (await proxySwitch.count()) await expect(proxySwitch).not.toBeChecked();
    expect(pageErrors).toEqual([]);
});

async function loginAs(page: import("@playwright/test").Page, username: string, redirect?: string) {
    await page.goto(redirect ? `/login?redirect=${encodeURIComponent(redirect)}` : "/login", { waitUntil: "domcontentloaded" });
    await page.getByPlaceholder("注册时填写的昵称").fill(username);
    await page.getByPlaceholder("请输入密码").fill("secret-pass");
    await page.getByText("我已阅读并同意").click();
    await page.locator('button[type="submit"]').first().evaluate((element) => (element as HTMLButtonElement).click());
    await expect(page).not.toHaveURL(/\/login(?:\?|$)/, { timeout: 15_000 });
}

test("画布框选、右拖交集、resize、连线草稿与缩放 preview 热路径", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await loginAs(page, "tester");
    await page.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
    const nodeA = page.locator('[data-node-id="node-a"]').first();
    const nodeB = page.locator('[data-node-id="node-b"]').first();
    const nodeGen = page.locator('[data-node-id="node-gen"]').first();
    const canvas = page.locator("[data-canvas-viewport]").first();
    await expect(nodeA).toBeVisible({ timeout: 15_000 });
    await expect(nodeB).toBeVisible();
    await expect(nodeGen).toBeVisible();
    const canvasBox = await canvas.boundingBox();
    const boxA = await nodeA.boundingBox();
    const boxB = await nodeB.boundingBox();
    expect(canvasBox && boxA && boxB).toBeTruthy();
    const canvasTop = canvasBox!.y + 76;
    const canvasBottom = canvasBox!.y + canvasBox!.height - 90;

    // 节点提示词/配置面板通过 portal 按 overlay 边界放置，不超出画布且关闭后卸载。
    await page.mouse.click(boxB!.x + boxB!.width / 2, boxB!.y + boxB!.height / 2);
    const nodePanel = page.locator("[data-canvas-node-panel]");
    await expect(nodePanel).toBeVisible();
    const panelBox = await nodePanel.boundingBox();
    expect(panelBox).toBeTruthy();
    expect(panelBox!.x).toBeGreaterThanOrEqual(canvasBox!.x - 1);
    expect(panelBox!.y).toBeGreaterThanOrEqual(canvasBox!.y - 1);
    expect(panelBox!.x + panelBox!.width).toBeLessThanOrEqual(canvasBox!.x + canvasBox!.width + 1);
    expect(panelBox!.y + panelBox!.height).toBeLessThanOrEqual(canvasBox!.y + canvasBox!.height + 1);
    await page.keyboard.press("Escape");
    await expect(nodePanel).toHaveCount(0);
    await expect.poll(async () => (await nodeB.getAttribute("class"))?.includes("z-50")).toBe(false);

    // 左拖 contain 框选同时选中两个完整节点，过程只走 DOM/Leafer 预览。
    const startX = Math.max(canvasBox!.x + 16, Math.min(boxA!.x, boxB!.x) - 24);
    const startY = Math.max(canvasTop, Math.min(boxA!.y, boxB!.y) - 24);
    const endX = Math.min(canvasBox!.x + canvasBox!.width - 16, Math.max(boxA!.x + boxA!.width, boxB!.x + boxB!.width) + 24);
    const endY = Math.min(canvasBottom, Math.max(boxA!.y + boxA!.height, boxB!.y + boxB!.height) + 24);
    await page.mouse.move(startX, startY);
    await page.mouse.down();
    await page.mouse.move(endX, endY, { steps: 8 });
    await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    await expect(page.locator('[data-node-id="node-a"][data-canvas-selection-preview="include"]')).toHaveCount(1);
    await page.keyboard.press("Escape");
    await expect(page.locator('[data-canvas-selection-preview]')).toHaveCount(0);
    await page.mouse.up();
    await expect.poll(async () => (await nodeA.getAttribute("class"))?.includes("z-50")).toBe(false);

    // 左拖 contain 框选同时选中两个完整节点，过程只走 DOM/Leafer 预览。
    await page.mouse.move(startX, startY);
    await page.mouse.down();
    await page.mouse.move(endX, endY, { steps: 8 });
    await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    await expect(page.locator('[data-node-id="node-a"][data-canvas-selection-preview="include"]')).toHaveCount(1);
    await expect(page.locator('[data-node-id="node-b"][data-canvas-selection-preview="include"]')).toHaveCount(1);
    await expect(page.locator("[data-canvas-leafer-overlay] canvas")).toHaveCount(1);
    await page.mouse.up();
    await expect(page.locator('[data-node-id="node-a"][data-canvas-selection-preview]')).toHaveCount(0);
    await expect.poll(async () => (await nodeA.getAttribute("class"))?.includes("z-50")).toBe(true);
    await expect.poll(async () => (await nodeB.getAttribute("class"))?.includes("z-50")).toBe(true);

    // 空白单击取消选择。
    await page.mouse.click(canvasBox!.x + canvasBox!.width - 80, canvasBox!.y + canvasBox!.height - 160);
    await expect.poll(async () => (await nodeA.getAttribute("class"))?.includes("z-50")).toBe(false);

    // 右向左拖动 intersect：只覆盖 node-a 局部也命中，node-b 一起选中。
    const iStartX = canvasBox!.x + canvasBox!.width - 120;
    const iStartY = Math.max(canvasTop, Math.min(boxA!.y, boxB!.y)) + 40;
    const iEndX = boxA!.x + Math.min(60, boxA!.width / 2);
    const iEndY = Math.max(canvasTop, Math.min(boxA!.y, boxB!.y) - 24);
    await page.mouse.move(iStartX, iStartY);
    await page.mouse.down();
    await page.mouse.move(iEndX, iEndY, { steps: 8 });
    await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    await expect(page.locator('[data-node-id="node-a"][data-canvas-selection-preview="include"]')).toHaveCount(1);
    await page.mouse.up();
    await expect.poll(async () => (await nodeA.getAttribute("class"))?.includes("z-50")).toBe(true);
    await expect.poll(async () => (await nodeB.getAttribute("class"))?.includes("z-50")).toBe(true);

    // Alt 点击减去、Ctrl 点击切换加回。
    await page.keyboard.down("Alt");
    await page.mouse.click(boxA!.x + boxA!.width / 2, boxA!.y + boxA!.height / 2);
    await page.keyboard.up("Alt");
    await expect.poll(async () => (await nodeA.getAttribute("class"))?.includes("z-50")).toBe(false);
    await expect.poll(async () => (await nodeB.getAttribute("class"))?.includes("z-50")).toBe(true);
    await page.keyboard.down("Control");
    await page.mouse.click(boxA!.x + boxA!.width / 2, boxA!.y + boxA!.height / 2);
    await page.keyboard.up("Control");
    await expect.poll(async () => (await nodeA.getAttribute("class"))?.includes("z-50")).toBe(true);
    await expect.poll(async () => (await nodeB.getAttribute("class"))?.includes("z-50")).toBe(true);

    // Shift 框选增量：先只选 node-a，再按住 Shift 框选 node-b 累加。
    await page.mouse.click(canvasBox!.x + canvasBox!.width - 80, canvasBox!.y + canvasBox!.height - 160);
    await expect.poll(async () => (await nodeA.getAttribute("class"))?.includes("z-50")).toBe(false);
    await page.mouse.move(Math.max(canvasBox!.x + 16, boxA!.x - 24), Math.max(canvasTop, boxA!.y - 24));
    await page.mouse.down();
    await page.mouse.move(Math.min(canvasBox!.x + canvasBox!.width - 16, boxA!.x + boxA!.width + 24), Math.min(canvasBottom, boxA!.y + boxA!.height + 24), { steps: 6 });
    await page.mouse.up();
    await expect.poll(async () => (await nodeA.getAttribute("class"))?.includes("z-50")).toBe(true);
    await expect.poll(async () => (await nodeB.getAttribute("class"))?.includes("z-50")).toBe(false);
    await page.keyboard.down("Shift");
    await page.mouse.move(Math.min(canvasBox!.x + canvasBox!.width - 16, boxB!.x - 24), Math.max(canvasTop, boxB!.y - 24));
    await page.mouse.down();
    await page.mouse.move(Math.min(canvasBox!.x + canvasBox!.width - 16, boxB!.x + boxB!.width + 24), Math.min(canvasBottom, boxB!.y + boxB!.height + 24), { steps: 6 });
    await page.mouse.up();
    await page.keyboard.up("Shift");
    await expect.poll(async () => (await nodeA.getAttribute("class"))?.includes("z-50")).toBe(true);
    await expect.poll(async () => (await nodeB.getAttribute("class"))?.includes("z-50")).toBe(true);

    // pointer capture resize：拖右下角扩大节点，走 pointer 事件而非 window mousemove 管理。
    const beforeResizeBox = await nodeB.boundingBox();
    const handle = nodeB.locator('[data-resize-handle="bottom-right"]').first();
    const handleBox = await handle.boundingBox();
    expect(beforeResizeBox && handleBox).toBeTruthy();
    await page.mouse.move(handleBox!.x + handleBox!.width / 2, handleBox!.y + handleBox!.height / 2);
    await page.mouse.down();
    await page.mouse.move(handleBox!.x + handleBox!.width / 2 + 90, handleBox!.y + handleBox!.height / 2 + 60, { steps: 6 });
    await page.mouse.up();
    await expect.poll(async () => (await nodeB.boundingBox())?.width || 0).toBeGreaterThan(beforeResizeBox!.width + 40);

    // 连线创建草稿层只在拖动期间出现，目标吸附后松手提交。
    await page.mouse.move(boxA!.x + boxA!.width / 2, boxA!.y + boxA!.height / 2);
    const sourceHandle = nodeA.locator('[data-connection-handle="right"]').first();
    const sourceBox = await sourceHandle.boundingBox();
    const targetBox = await nodeGen.boundingBox();
    expect(sourceBox && targetBox).toBeTruthy();
    await page.mouse.move(sourceBox!.x + sourceBox!.width / 2, sourceBox!.y + sourceBox!.height / 2);
    await page.mouse.down();
    // 默认视口的小地图遮住了目标中心。先验证不会穿透，再移到可见的节点上沿。
    const tilted = page.locator('[data-node-id="node-gen"] [data-connection-tilt="true"]');
    await page.mouse.move(targetBox!.x + targetBox!.width / 2, targetBox!.y + targetBox!.height / 2, { steps: 8 });
    await expect(page.locator("[data-canvas-connection-drafts]")).toBeVisible();
    await expect.poll(() => page.locator("[data-canvas-connection-drafts] path").first().getAttribute("d")).toBeTruthy();
    await expect(tilted).toHaveCount(0);
    await page.mouse.move(targetBox!.x + targetBox!.width / 2, targetBox!.y + 12, { steps: 4 });
    await expect(tilted).toHaveCount(1);
    await page.mouse.up();
    await expect(page.locator("[data-canvas-connection-drafts]")).toHaveCount(0);
    await expect(page.locator('[data-node-id="node-gen"] [data-connection-tilt="true"]')).toHaveCount(0);

    // 缩放交互期间 Leafer 走 CSS raster preview，不逐帧重建场景；提交后清除 preview 并更新 committed scale。
    const preview = await page.evaluate(async () => {
        const element = document.querySelector<HTMLDivElement>("[data-canvas-viewport]");
        if (!element) return null;
        const rect = element.getBoundingClientRect();
        const before = element.style.getPropertyValue("--canvas-committed-scale");
        element.dispatchEvent(new WheelEvent("wheel", { deltaY: -20, ctrlKey: true, clientX: rect.left + rect.width - 120, clientY: rect.top + rect.height / 2, bubbles: true, cancelable: true }));
        await new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve())));
        const host = document.querySelector<HTMLElement>("[data-canvas-leafer-underlay]");
        return { before, preview: host?.dataset.canvasLeaferPreview || "", transform: host?.style.transform || "" };
    });
    expect(preview?.preview).toBe("true");
    expect(preview?.transform).toContain("scale(");
    await expect.poll(async () => canvas.evaluate((element) => Number(element.style.getPropertyValue("--canvas-committed-scale"))), { timeout: 5_000 }).toBeGreaterThan(Number(preview?.before || 1));
    await expect.poll(() => page.locator("[data-canvas-leafer-underlay]").getAttribute("data-canvas-leafer-preview")).toBeNull();

    expect(pageErrors).toEqual([]);
});

test("模型缺失时打开轻量偏好配置弹窗，保存后关闭且可直达账户中心", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    fixture.state.emptyModels = true;
    await loginAs(page, "tester");
    await page.goto("/image", { waitUntil: "domcontentloaded" });
    const picker = page.getByRole("combobox").first();
    await expect(picker).toBeVisible({ timeout: 15_000 });
    await picker.click({ force: true });
    await expect(page.getByText("AI 与偏好").last()).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole("link", { name: /在账户中心打开/ })).toBeVisible();
    await page.getByRole("button", { name: /完\s*成/ }).click();
    await expect(page.locator(".ant-modal")).toHaveCount(0, { timeout: 10_000 });
    expect(pageErrors).toEqual([]);
});

test("插件中心展示已显式注册的内置插件", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await loginAs(page, "tester");
    await page.goto("/plugins", { waitUntil: "domcontentloaded" });
    await expect(page.getByText("Eagle 素材库")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("提示词优化")).toBeVisible();
    await expect(page.getByText("RunningHub 工作流")).toBeVisible();
    expect(pageErrors).toEqual([]);
});

test("管理端编辑用户只提交 strict DTO 白名单字段", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await loginAs(page, "admin", "/admin");
    await page.goto("/admin/users", { waitUntil: "domcontentloaded" });
    const row = page.locator("tr", { hasText: "tester" }).first();
    await expect(row).toBeVisible({ timeout: 15_000 });
    await row.locator("button").nth(1).click();
    await expect(page.getByText("编辑用户")).toBeVisible();
    const usernameInput = page.getByLabel("昵称");
    await usernameInput.fill("tester-renamed");
    await page.getByRole("button", { name: /保\s*存/ }).click();
    await expect.poll(() => fixture.state.saveUserRequests.length).toBeGreaterThan(0);
    const payload = fixture.state.saveUserRequests[0];
    expect(payload).toMatchObject({ id: "user-1", username: "tester-renamed", role: "user", status: "active", userGroup: "default" });
    expect(Object.keys(payload).every((key) => ["id", "username", "phone", "role", "status", "userGroup", "password"].includes(key))).toBe(true);
    await expect(page.getByText("tester-renamed").first()).toBeVisible({ timeout: 10_000 });
    expect(pageErrors).toEqual([]);
});

test("画布列表支持搜索与仅删除明确选中项", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await loginAs(page, "tester");
    await page.goto("/canvas", { waitUntil: "domcontentloaded" });
    await expect(page.getByText("E2E 画布")).toBeVisible({ timeout: 15_000 });
    const search = page.getByPlaceholder("搜索画布");
    await search.fill("不存在");
    await expect(page.getByText("E2E 画布")).toHaveCount(0, { timeout: 10_000 });
    await search.fill("");
    await expect(page.getByText("E2E 画布")).toBeVisible({ timeout: 10_000 });
    await page.getByLabel("选择 E2E 画布").check();
    await page.getByRole("button", { name: "删除选中" }).click();
    await expect(page.getByText("删除画布？")).toBeVisible();
    await page.locator(".ant-modal-footer").getByRole("button", { name: /删\s*除/ }).click();
    await expect.poll(() => fixture.state.deletedCanvasIds.includes("canvas-e2e")).toBe(true);
    await expect(page.getByText("E2E 画布")).toHaveCount(0, { timeout: 10_000 });
    expect(pageErrors).toEqual([]);
});

test("素材库在远端为空时展示并重试同步本地 pending 素材", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await loginAs(page, "tester");
    fixture.state.assetUpsertFail = true;
    await page.goto("/assets", { waitUntil: "domcontentloaded" });
    await page.getByRole("button", { name: "新增素材" }).click();
    await expect(page.locator(".ant-modal")).toBeVisible();
    await page.getByPlaceholder("给素材起一个容易检索的名字").fill("本地待同步文本");
    await page.getByPlaceholder("保存提示词、说明文案、参考描述等文本素材").fill("pending content");
    await page.locator(".ant-modal-footer").getByRole("button", { name: /保\s*存/ }).click();
    await expect(page.getByText("待同步本地素材（2）")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByText("本地待同步文本").first()).toBeVisible();
    await expect(page.getByText("参考图提示").first()).toBeVisible();
    fixture.state.assetUpsertFail = false;
    await page.getByRole("button", { name: "重试同步" }).first().click();
    await expect.poll(() => fixture.state.assetUpserts.length, { timeout: 10_000 }).toBe(2);
    expect(fixture.state.assetUpserts[0]).toMatchObject({
        asset: { title: "本地待同步文本", kind: "text", data: { content: "pending content" } },
    });
    expect(fixture.state.assetUpserts[1]).toMatchObject({
        asset: { title: "参考图提示", kind: "image" },
    });
    expect(pageErrors).toEqual([]);
});

test("管理端支付异常可查看详情并填写备注处理", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await loginAs(page, "admin", "/admin");
    await page.goto("/admin/payments?tab=anomalies", { waitUntil: "domcontentloaded" });
    await expect(page.getByText("merchant-1")).toBeVisible({ timeout: 15_000 });
    await page.getByRole("button", { name: /详\s*情/ }).first().click();
    await expect.poll(() => fixture.state.anomalyDetailRequests.includes("anomaly-1")).toBe(true);
    const drawer = page.getByRole("dialog", { name: "支付异常详情" });
    await expect(drawer).toBeVisible();
    await drawer.getByRole("button", { name: /处\s*理/ }).click();
    await expect(page.locator(".ant-modal-title", { hasText: "处理支付异常" })).toBeVisible();
    await page.getByPlaceholder("例如支付宝退款流水号").fill("ALI-REFUND-001");
    await page.getByPlaceholder("核实情况、退款方式与处理依据").fill("已人工原路退款并核实");
    await page.getByRole("button", { name: "提交处理结果" }).click();
    await expect.poll(() => fixture.state.anomalyResolveRequests.length).toBe(1);
    expect(fixture.state.anomalyResolveRequests[0]).toMatchObject({
        id: "anomaly-1",
        body: { status: "resolved", resolution: "manual_refund", resolutionNote: "已人工原路退款并核实", externalRefundNo: "ALI-REFUND-001" },
    });
    expect(pageErrors).toEqual([]);
});

test("管理端支付渠道插件升级后提示重新保存配置并禁用启用开关", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await loginAs(page, "admin", "/admin");
    await page.goto("/admin/payments?tab=providers", { waitUntil: "domcontentloaded" });

    await expect(page.getByText("插件已升级，需要重新保存配置后启用").first()).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("需重新配置", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: /重新保存配置/ }).click();

    const drawer = page.getByRole("dialog", { name: /支付宝电脑网站支付/ });
    await expect(drawer).toBeVisible({ timeout: 10_000 });
    await expect(drawer.getByText("插件已升级，需要重新保存配置后启用")).toBeVisible();
    // 动态字段已切换为后端新字段 siteOrigin/sellerId/gateway。
    await expect(drawer.getByLabel(/服务器公网地址/)).toHaveValue("https://canvas.example.com");
    await expect(drawer.getByLabel(/支付宝商户 PID/)).toHaveValue("");
    await expect(drawer.getByLabel(/支付宝网关/)).toHaveValue("https://openapi.alipay.com/gateway.do");
    // 重新保存配置前禁止切换启用状态。
    await expect(drawer.getByRole("switch").first()).toBeDisabled();
    await drawer.getByLabel(/支付宝商户 PID/).fill("2088000000000000");
    await drawer.getByRole("button", { name: /保存新版本/ }).click();

    await expect.poll(() => fixture.state.paymentConfigSaves.length).toBe(1);
    const saved = fixture.state.paymentConfigSaves[0]!;
    expect(saved.providerId).toBe("alipay-page-pay");
    expect(saved.body.enabled).toBe(true);
    const values = saved.body.values as Record<string, string>;
    expect(values.siteOrigin).toBe("https://canvas.example.com");
    expect(values.sellerId).toBe("2088000000000000");
    expect(values.gateway).toBe("https://openapi.alipay.com/gateway.do");
    expect(Object.keys(values).sort()).toEqual([
        "alipayPublicKey",
        "appId",
        "gateway",
        "merchantPrivateKey",
        "methods",
        "returnUrl",
        "sandbox",
        "sellerId",
        "settlementCurrency",
        "siteOrigin",
    ]);
    await expect(page.getByText("插件已升级，需要重新保存配置后启用")).toHaveCount(0, { timeout: 10_000 });
    await expect(page.getByText("需重新配置", { exact: true })).toHaveCount(0);
    expect(pageErrors).toEqual([]);
});

test("用户充值页隐藏需要重新配置的支付渠道并展示不可用提示", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await loginAs(page, "tester");
    await page.goto("/recharge", { waitUntil: "domcontentloaded" });

    const notice = page.getByRole("status").filter({ hasText: "支付渠道升级中" });
    await expect(notice).toBeVisible({ timeout: 15_000 });
    await expect(notice).toContainText("支付宝");
    await expect(page.getByRole("button", { name: "微信支付" })).toBeVisible();
    await expect(page.getByRole("button", { name: "支付宝" })).toHaveCount(0);
    await expect(page.getByText("100 算力包")).toBeVisible();
    expect(pageErrors).toEqual([]);
});

test("管理端运营总览展示扩展指标分区错误且不把失败伪装成 0", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    fixture.state.analyticsExtrasError = true;
    await loginAs(page, "admin", "/admin");

    await expect(page.getByText("部分用户扩展指标分区暂不可用，对应列以 -- 显示；核心指标不受影响")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("Agent 消息：消息指标查询失败")).toBeVisible();
    // 核心指标仍正常展示，不被分区错误阻断。
    await expect(page.getByText("活跃用户")).toBeVisible();
    await expect(page.getByText("统计数据读取失败")).toHaveCount(0);

    await page.getByRole("tab", { name: "用户分析" }).click();
    const row = page.locator("tr", { hasText: "tester" }).first();
    await expect(row).toBeVisible({ timeout: 10_000 });
    await expect(row.getByText("--")).toBeVisible();
    // 其余正常分区继续展示真实数值（画布活跃天数 = 1）。
    await expect(row.locator("td").nth(5)).toHaveText("1");
    expect(pageErrors).toEqual([]);
});
