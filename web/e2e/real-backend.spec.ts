import { expect, test } from "@playwright/test";

import {
    adminUserSaveKeys,
    assertHttpOnlySessionCookies,
    collectApiRequests,
    collectPageErrors,
    isLegacyBillingResolvePath,
    loginAsAdmin,
    loginWithPassword,
    pageApiJson,
} from "./real-helpers";

/**
 * 真实后端浏览器用例：不安装 fixtures，不 mock /api。
 * 依赖 scripts/run-e2e.sh 启动的临时 SQLite、默认 E2E 管理员与 plugin-packages 挂载。
 */
test.describe("真实后端契约与页面", () => {
    test.describe.configure({ timeout: 90_000 });

    test("管理员登录后算力运营页走 billing-orders 且无旧 resolve 请求", async ({ page }) => {
        const requests = collectApiRequests(page);
        const pageErrors = collectPageErrors(page);

        await loginAsAdmin(page, "/admin/credit-operations");
        const ordersResponse = page.waitForResponse(
            (response) => response.url().includes("/api/admin/billing-orders") && response.request().method() === "GET",
            { timeout: 20_000 },
        );
        await page.goto("/admin/credit-operations", { waitUntil: "domcontentloaded" });
        await expect(page).toHaveURL(/\/admin\/credit-operations$/);
        await expect(page.locator("h4", { hasText: "算力运营" })).toBeVisible({ timeout: 20_000 });
        await expect(page.getByText("异常计费核对、注册与签到赠送管理及人工调账")).toBeVisible();

        const orders = await ordersResponse;
        expect(orders.ok(), `GET /api/admin/billing-orders 应成功，实际 ${orders.status()}`).toBeTruthy();
        const payload = (await orders.json()) as { code?: number; data?: { orders?: unknown[]; total?: number } };
        expect(payload.code).toBe(0);
        expect(Array.isArray(payload.data?.orders)).toBe(true);

        await expect(page.getByPlaceholder("搜索用户、模型、场景或请求号")).toBeVisible();
        await page.getByRole("button", { name: "刷新" }).click();
        await expect(page.getByRole("button", { name: "算力策略" })).toBeVisible();
        await page.getByRole("button", { name: "算力策略" }).click();
        await expect(page.getByText("注册与签到赠送、算力计费倍率")).toBeVisible({ timeout: 10_000 });
        await page.locator(".ant-drawer-open .ant-drawer-close").click();
        await expect(page.getByText("注册与签到赠送、算力计费倍率")).not.toBeVisible({ timeout: 10_000 });

        await page.getByRole("button", { name: "人工调账" }).click();
        await expect(page.getByRole("button", { name: "核对并继续" })).toBeVisible({ timeout: 10_000 });
        await page.locator(".ant-drawer-open .ant-drawer-close").click();
        await expect(page.getByRole("button", { name: "核对并继续" })).not.toBeVisible({ timeout: 10_000 });

        await page.locator(".ant-select").filter({ hasText: /待核对队列|全部历史/ }).first().click();
        await page.locator(".ant-select-item-option", { hasText: "全部历史" }).click();
        await expect.poll(() => requests.some((item) => item.method === "GET" && item.path === "/api/admin/billing-orders" && item.search.includes("status=all")), { timeout: 15_000 }).toBe(true);
        await expect(page.locator(".ant-table-wrapper .ant-spin-spinning")).toHaveCount(0, { timeout: 15_000 });

        const orderRows = page.locator(".ant-table-tbody tr.ant-table-row");
        if ((await orderRows.count()) > 0) {
            const firstCheckbox = orderRows.first().locator('input[type="checkbox"]');
            if (await firstCheckbox.isEnabled()) {
                await firstCheckbox.check();
                await expect(page.getByRole("button", { name: "批量核查" })).toBeVisible({ timeout: 10_000 });
                await page.getByRole("button", { name: "取消选择" }).click();
            }
            const reviewButton = page.getByRole("button", { name: "核查" }).first();
            if (await reviewButton.count()) {
                await reviewButton.click();
                await expect(page.getByText(/核查计费订单|批量核查计费订单/)).toBeVisible({ timeout: 10_000 });
                await page.keyboard.press("Escape");
            }
        } else {
            await expect(page.locator(".ant-table-placeholder")).toBeVisible({ timeout: 10_000 });
        }

        expect(requests.some((item) => item.method === "GET" && item.path === "/api/admin/billing-orders")).toBe(true);
        expect(requests.filter((item) => isLegacyBillingResolvePath(item.path))).toEqual([]);
        expect(pageErrors).toEqual([]);
    });

    test("模型管理页真实读取 bindable-protocols 并渲染", async ({ page }) => {
        const requests = collectApiRequests(page);
        const pageErrors = collectPageErrors(page);

        await loginAsAdmin(page, "/admin/models");
        const protocolsResponse = page.waitForResponse(
            (response) => response.url().includes("/api/admin/channels/models/bindable-protocols") && response.request().method() === "GET",
            { timeout: 20_000 },
        );
        await page.goto("/admin/models", { waitUntil: "domcontentloaded" });
        await expect(page).toHaveURL(/\/admin\/models$/);
        await expect(page.getByText("按渠道管理库存、协议、能力与售价。健康度仅管理端可见。")).toBeVisible({ timeout: 20_000 });
        await expect(page.getByRole("button", { name: "新建模型" })).toBeVisible();

        const protocols = await protocolsResponse;
        if (!protocols.ok()) {
            throw new Error(
                `GET /api/admin/channels/models/bindable-protocols 失败：HTTP ${protocols.status()}。真实环境依赖 scripts/run-e2e.sh 挂载 plugin-packages（CANVAS_OFFICIAL_PLUGIN_DIR）。`,
            );
        }
        const payload = (await protocols.json()) as { code?: number; data?: { protocols?: Array<{ providerId?: string; label?: string }> } };
        expect(payload.code).toBe(0);
        expect(Array.isArray(payload.data?.protocols), "bindable-protocols 应返回 data.protocols 数组").toBe(true);
        expect((payload.data?.protocols || []).length, "plugin-packages 已挂载时应至少返回工作流或插件协议").toBeGreaterThan(0);

        await expect(page.getByText("无法读取调用协议")).toHaveCount(0);
        await page.getByRole("button", { name: "新建模型" }).click();
        await expect(page.getByText("新建模型").last()).toBeVisible({ timeout: 15_000 });
        await expect(page.getByText("调用协议").first()).toBeVisible({ timeout: 15_000 });
        await expect.poll(() => requests.some((item) => item.method === "GET" && item.path === "/api/admin/channels/models/bindable-protocols" && item.search.includes("capability=")), { timeout: 15_000 }).toBe(true);
        await page.keyboard.press("Escape");

        expect(requests.some((item) => item.method === "GET" && item.path === "/api/admin/channels/models/bindable-protocols")).toBe(true);
        expect(pageErrors).toEqual([]);
    });

    test("会话生命周期：刷新保持登录，登出后受保护页要求登录，Cookie 为 HttpOnly", async ({ page, context }) => {
        const pageErrors = collectPageErrors(page);

        await page.goto("/admin/credit-operations", { waitUntil: "domcontentloaded" });
        await expect(page).toHaveURL(/\/login(?:\?|$)/, { timeout: 20_000 });
        await expect(page.getByPlaceholder("注册时填写的昵称")).toBeVisible();

        await loginAsAdmin(page, "/admin");
        await expect(page.getByText("运行总览").first()).toBeVisible({ timeout: 20_000 });
        await assertHttpOnlySessionCookies(page, context);

        await page.reload({ waitUntil: "domcontentloaded" });
        await expect(page).toHaveURL(/\/admin(?:\?|$|\/)/, { timeout: 20_000 });
        await expect(page.getByText("运行总览").first()).toBeVisible({ timeout: 20_000 });
        await assertHttpOnlySessionCookies(page, context);

        await page.getByRole("button", { name: "退出登录" }).click();
        await expect(page).toHaveURL(/\/login(?:\?|$)/, { timeout: 20_000 });

        await page.goto("/admin/users", { waitUntil: "domcontentloaded" });
        await expect(page).toHaveURL(/\/login(?:\?|$)/, { timeout: 20_000 });
        await expect(page.getByPlaceholder("注册时填写的昵称")).toBeVisible();

        await page.goto("/assets", { waitUntil: "domcontentloaded" });
        await expect(page).toHaveURL(/\/login(?:\?|$)/, { timeout: 20_000 });

        const cookiesAfterLogout = await context.cookies();
        expect(cookiesAfterLogout.find((item) => item.name === "mfncanvas_access" && item.value)).toBeFalsy();
        expect(pageErrors).toEqual([]);
    });

    test("管理员可新增用户且保存载荷为 strict DTO，缺参创建任务返回统一错误信封", async ({ page }) => {
        const requests = collectApiRequests(page);
        const pageErrors = collectPageErrors(page);
        const username = `e2euser${Date.now().toString().slice(-6)}`;
        const password = "E2eUser1";

        await loginAsAdmin(page, "/admin/users");
        await page.goto("/admin/users", { waitUntil: "domcontentloaded" });
        await expect(page.getByText("用户列表")).toBeVisible({ timeout: 20_000 });

        await page.getByRole("button", { name: "新增" }).click();
        const createDialog = page.getByRole("dialog", { name: "新增用户" });
        await expect(createDialog).toBeVisible({ timeout: 10_000 });
        await createDialog.getByLabel("昵称").fill(username);
        await createDialog.getByLabel("密码").fill(password);
        await createDialog.getByRole("button", { name: /保\s*存/ }).click();
        await expect(page.getByText("用户已新增")).toBeVisible({ timeout: 15_000 });
        await expect(page.getByText(username).first()).toBeVisible({ timeout: 15_000 });

        const createPayloads = requests
            .filter((item) => item.method === "POST" && item.path === "/api/admin/users" && item.postData)
            .map((item) => JSON.parse(item.postData || "{}") as Record<string, unknown>);
        expect(createPayloads.length).toBeGreaterThan(0);
        const createdBody = createPayloads[createPayloads.length - 1]!;
        expect(createdBody.username).toBe(username);
        expect(Object.keys(createdBody).every((key) => (adminUserSaveKeys as readonly string[]).includes(key))).toBe(true);
        expect(createdBody).not.toHaveProperty("credits");
        expect(createdBody).not.toHaveProperty("previousGroup");
        expect(createdBody).not.toHaveProperty("allowCustomChannel");

        const row = page.locator("tr", { hasText: username }).first();
        await expect(row).toBeVisible();
        await row.locator(".anticon-edit").click();
        const editDialog = page.getByRole("dialog", { name: "编辑用户" });
        await expect(editDialog).toBeVisible({ timeout: 10_000 });
        await editDialog.getByLabel("昵称").fill(`${username}x`);
        await editDialog.getByRole("button", { name: /保\s*存/ }).click();
        await expect(page.getByText("用户已保存")).toBeVisible({ timeout: 15_000 });
        await expect(page.getByText(`${username}x`).first()).toBeVisible({ timeout: 15_000 });

        const savePayloads = requests
            .filter((item) => item.method === "POST" && item.path === "/api/admin/users" && item.postData)
            .map((item) => JSON.parse(item.postData || "{}") as Record<string, unknown>);
        const editedBody = savePayloads[savePayloads.length - 1]!;
        expect(editedBody.username).toBe(`${username}x`);
        expect(typeof editedBody.id).toBe("string");
        expect(Object.keys(editedBody).every((key) => (adminUserSaveKeys as readonly string[]).includes(key))).toBe(true);

        const unknownField = await pageApiJson(page, "/api/admin/users", {
            method: "POST",
            body: { username: "should-not-create", password, credits: 999, allowCustomChannel: true },
        });
        expect(unknownField.status).toBe(400);
        expect(unknownField.json.code).toBe(1);
        expect(typeof unknownField.json.reason).toBe("string");
        expect(unknownField.json.reason).toBeTruthy();
        expect(unknownField.json).not.toHaveProperty("data.reason");

        await page.getByPlaceholder("搜索昵称或手机号").fill("should-not-create");
        await page.getByRole("button", { name: "查询" }).click();
        await expect(page.getByText("should-not-create")).toHaveCount(0, { timeout: 10_000 });

        const missingTask = await pageApiJson(page, "/api/v1/tasks", {
            method: "POST",
            body: { type: "canvas_image", prompt: "缺参不应创建任务" },
        });
        expect(missingTask.status).toBeGreaterThanOrEqual(400);
        expect(missingTask.status).toBeLessThan(500);
        expect(missingTask.json.code).toBe(1);
        expect(typeof missingTask.json.reason).toBe("string");
        expect(missingTask.json.reason).toBeTruthy();
        expect(missingTask.json.msg).toBeTruthy();
        expect(missingTask.json).not.toHaveProperty("data.reason");
        expect(missingTask.json).not.toHaveProperty("data.errorCode");

        const unknownTaskField = await pageApiJson(page, "/api/v1/tasks", {
            method: "POST",
            body: { type: "canvas_image", prompt: "未知字段", idempotencyKey: "e2e-missing", unexpected: true },
        });
        expect(unknownTaskField.status).toBe(400);
        expect(unknownTaskField.json.code).toBe(1);
        expect(unknownTaskField.json.reason).toBeTruthy();

        const listed = await pageApiJson(page, "/api/v1/tasks");
        expect(listed.status).toBe(200);
        expect(listed.json.code).toBe(0);
        expect(Array.isArray(listed.json.data)).toBe(true);
        expect((listed.json.data as unknown[]).length).toBe(0);

        await page.context().clearCookies();
        await loginWithPassword(page, `${username}x`, password);
        await expect(page.locator("body")).toContainText("没烦恼创作");
        expect(pageErrors).toEqual([]);
    });
});
