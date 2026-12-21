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
    await page.mouse.up();
    await expect.poll(async () => node.evaluate((element) => element.style.transform)).not.toBe(beforeTransform);
    const draggedTransform = await node.evaluate((element) => element.style.transform);
    // 等待拖拽操作同步到后端（PATCH operations），确保刷新可恢复最新位置。
    await expect.poll(
        () => fixture.state.operations.some((entry) => entry.operations.some((op) => (op as { type?: string; id?: string }).type === "patch_node" && (op as { id?: string }).id === "node-a")),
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

test("模型缺失时打开配置弹窗进入账户中心 preferences，保存后关闭", async ({ page }) => {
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
    await expect(page.getByText("账户中心")).toBeVisible();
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
    await expect(page.getByText("待同步本地素材（1）")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByText("本地待同步文本").first()).toBeVisible();
    fixture.state.assetUpsertFail = false;
    await page.getByRole("button", { name: "重试同步" }).first().click();
    await expect.poll(() => fixture.state.assetUpserts.length).toBeGreaterThan(0);
    expect(JSON.stringify(fixture.state.assetUpserts[0])).toContain("本地待同步文本");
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
