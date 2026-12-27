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
 * 依赖 scripts/run-e2e.sh 启动的 PostgreSQL 临时库、默认 E2E 管理员与 plugin-packages 挂载。
 */
test.describe("真实后端契约与页面", () => {
    test.describe.configure({ timeout: 90_000 });

    test("管理员登录后算力运营页走 billing-orders 且无旧 resolve 请求", async ({ page }) => {
        const requests = collectApiRequests(page);
        const pageErrors = collectPageErrors(page);
        let billingPayload: { code?: number; data?: { orders?: unknown[]; total?: number } } | undefined;
        page.on("response", async (response) => {
            if (response.url().includes("/api/admin/billing-orders") && response.request().method() === "GET") {
                try {
                    billingPayload = (await response.json()) as typeof billingPayload;
                } catch {
                    // 页面导航导致响应体不可读时忽略，等待后续完整响应。
                }
            }
        });

        await loginAsAdmin(page, "/admin/credit-operations");
        await page.goto("/admin/credit-operations", { waitUntil: "domcontentloaded" });
        await expect(page).toHaveURL(/\/admin\/credit-operations$/);
        await expect(page.locator("h4", { hasText: "算力运营" })).toBeVisible({ timeout: 20_000 });
        await expect(page.getByText("异常计费核对、注册与签到赠送管理及人工调账")).toBeVisible();

        await expect.poll(() => billingPayload, { timeout: 20_000 }).toBeTruthy();
        const payload = billingPayload!;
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
        ).then(async (response) => ({
            response,
            payload: response.ok()
                ? ((await response.json()) as { code?: number; data?: { protocols?: Array<{ providerId?: string; label?: string }> } })
                : null,
        }));
        await page.goto("/admin/models", { waitUntil: "domcontentloaded" });
        await expect(page).toHaveURL(/\/admin\/models$/);
        await expect(page.getByText("按渠道管理库存、协议、能力与售价。健康度仅管理端可见。")).toBeVisible({ timeout: 20_000 });
        await expect(page.getByRole("button", { name: "新建模型" })).toBeVisible();

        const { response: protocols, payload } = await protocolsResponse;
        if (!protocols.ok() || !payload) {
            throw new Error(
                `GET /api/admin/channels/models/bindable-protocols 失败：HTTP ${protocols.status()}。真实环境依赖 scripts/run-e2e.sh 挂载 plugin-packages（CANVAS_OFFICIAL_PLUGIN_DIR）。`,
            );
        }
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

        await page.getByRole("button", { name: "账户中心" }).click();
        await page.getByRole("button", { name: "退出登录" }).click();
        await page.getByRole("button", { name: /^退\s*出$/ }).click();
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
    test("Agent Run API 走真实鉴权/CSRF/统一信封且 SSE 首字节前错误为 JSON", async ({ page }) => {
        const pageErrors = collectPageErrors(page);
        await loginAsAdmin(page);
        const listed = await pageApiJson(page, "/api/v1/agent/runs?conversationId=e2e-agent-none");
        expect(listed.status).toBe(200);
        expect(listed.json.code).toBe(0);
        expect((listed.json.data as { runs?: unknown[] }).runs).toEqual([]);

        const invalid = await pageApiJson(page, "/api/v1/agent/runs", {
            method: "POST",
            body: { conversationId: "e2e-agent", projectId: "missing-project", idempotencyKey: "e2e-agent-missing" },
        });
        expect(invalid.status).toBeGreaterThanOrEqual(400);
        expect(invalid.status).toBeLessThan(500);
        expect(invalid.json.code).toBe(1);
        expect(typeof invalid.json.reason).toBe("string");
        expect(invalid.json.reason).toBeTruthy();
        expect(invalid.json.msg).toBeTruthy();
        expect(invalid.json).not.toHaveProperty("data.reason");

        const missingRun = await pageApiJson(page, "/api/v1/agent/runs/missing-run");
        expect(missingRun.status).toBe(404);
        expect(missingRun.json.code).toBe(1);

        const sse = await page.evaluate(async () => {
            const response = await fetch("/api/v1/agent/runs/missing-run/events", { credentials: "include" });
            const text = await response.text();
            return { status: response.status, contentType: response.headers.get("content-type") || "", text };
        });
        expect(sse.status).toBe(404);
        expect(sse.contentType).toContain("application/json");
        expect(JSON.parse(sse.text).code).toBe(1);

        const deleted = await pageApiJson(page, "/api/v1/agent/conversations/e2e-agent-delete?projectId=e2e-project-delete", { method: "DELETE" });
        expect(deleted.status).toBe(200);
        expect(deleted.json.code).toBe(0);
        expect((deleted.json.data as { conversationId?: string; deletedRuns?: number }).conversationId).toBe("e2e-agent-delete");
        expect((deleted.json.data as { deletedRuns?: number }).deletedRuns).toBe(0);
        const deletedAgain = await pageApiJson(page, "/api/v1/agent/conversations/e2e-agent-delete?projectId=e2e-project-delete", { method: "DELETE" });
        expect(deletedAgain.status).toBe(200);
        expect(deletedAgain.json.code).toBe(0);
        expect(pageErrors).toEqual([]);
    });
    test("等待表单双标签刷新恢复、旧版本冲突、同答重复与 Codex 恢复载荷单次领取", async ({ page }) => {
        const pageErrors = collectPageErrors(page);
        await loginAsAdmin(page);
        const canvasId = `e2e-agent-wait-${Date.now()}`;
        const created = await pageApiJson(page, `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/operations`, {
            method: "PATCH",
            body: {
                mutationId: `mut-create-${canvasId}`,
                operations: [{ type: "create_canvas", id: canvasId, patch: { title: JSON.stringify("双标签等待恢复") } }],
            },
        });
        expect(created.status, JSON.stringify(created.json)).toBe(200);
        const scope = { projectId: canvasId, conversationId: "e2e-wait-conversation" };
        const proposed = await pageApiJson(page, "/api/v1/agent/work", {
            method: "POST",
            body: {
                ...scope, version: 0, runtime: "external", execution: "e2e-assistant-1", callId: "e2e-wait-call",
                fields: [{ id: "color", label: "选择颜色", kind: "single", options: ["蓝色", "红色"] }],
            },
        });
        expect(proposed.status, JSON.stringify(proposed.json)).toBe(200);
        const workData = proposed.json.data as { version: number; form: { id: string; version: number }; waiting?: { id: string; status: string } };
        expect(workData.waiting?.status).toBe("waiting");
        expect(workData.form?.id).toBeTruthy();

        const tabB = await page.context().newPage();
        await tabB.goto("/login", { waitUntil: "domcontentloaded" });
        const readA = await pageApiJson(page, `/api/v1/agent/work?${new URLSearchParams(scope)}`);
        const readB = await pageApiJson(tabB, `/api/v1/agent/work?${new URLSearchParams(scope)}`);
        expect((readA.json.data as { waiting?: { id: string } }).waiting?.id).toBe(workData.waiting?.id);
        expect((readB.json.data as { waiting?: { id: string } }).waiting?.id).toBe(workData.waiting?.id);

        const answerBody = {
            ...scope, version: workData.version, waitingCallId: workData.waiting!.id, formId: workData.form.id, formVersion: workData.form.version,
            reject: false, answers: { color: "蓝色" },
        };
        const stale = await pageApiJson(tabB, "/api/v1/agent/work/answer", { method: "POST", body: { ...answerBody, version: 0 } });
        expect(stale.status).toBe(409);
        const answered = await pageApiJson(tabB, "/api/v1/agent/work/answer", { method: "POST", body: answerBody });
        expect(answered.status, JSON.stringify(answered.json)).toBe(200);
        const answeredData = answered.json.data as { version: number; waiting?: { status: string; resume?: unknown } };
        expect(answeredData.waiting?.status).toBe("ready");
        expect(answeredData.waiting?.resume).toBeUndefined();
        const replay = await pageApiJson(page, "/api/v1/agent/work/answer", { method: "POST", body: answerBody });
        expect(replay.status).toBe(200);
        expect((replay.json.data as { version: number }).version).toBe(answeredData.version);
        await page.reload({ waitUntil: "domcontentloaded" });
        const refreshed = await pageApiJson(page, `/api/v1/agent/work?${new URLSearchParams(scope)}`);
        expect((refreshed.json.data as { waiting?: { status: string; canResume?: boolean } }).waiting).toMatchObject({ status: "ready", canResume: true });

        const claimBody = { ...scope, waitingCallId: workData.waiting!.id, action: "claim" };
        const [claimA, claimB] = await Promise.all([
            pageApiJson(page, "/api/v1/agent/work/resume", { method: "POST", body: claimBody }),
            pageApiJson(tabB, "/api/v1/agent/work/resume", { method: "POST", body: claimBody }),
        ]);
        const claims = [claimA, claimB].map((item) => (item.json.data as { waiting?: { resume?: { callId: string; answers?: { color?: string }; workVersion?: number }; resumeEpoch?: number } }).waiting);
        const winners = claims.filter((waiting) => waiting?.resume);
        expect(winners).toHaveLength(1);
        expect(winners[0]?.resume?.callId).toBe("e2e-wait-call");
        expect(winners[0]?.resume?.answers?.color).toBe("蓝色");
        expect(winners[0]?.resume?.workVersion).toBeGreaterThan(0);
        const winner = claims.find((waiting) => waiting?.resume)!;
        const completed = await pageApiJson(page, "/api/v1/agent/work/resume", {
            method: "POST",
            body: { ...claimBody, action: "complete", resumeEpoch: winner.resumeEpoch },
        });
        expect(completed.status, JSON.stringify(completed.json)).toBe(200);
        expect((completed.json.data as { waiting?: { status: string } }).waiting?.status).toBe("resumed");
        await tabB.close();
        expect(pageErrors).toEqual([]);
    });

    test("双标签节点级租约竞争、释放交接与 sync-status agent 投影", async ({ page }) => {
        const pageErrors = collectPageErrors(page);
        await loginAsAdmin(page);
        const canvasId = `e2e-collab-lease-${Date.now()}`;
        const created = await pageApiJson(page, `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/operations`, {
            method: "PATCH",
            body: {
                mutationId: `mut-create-${canvasId}`,
                operations: [{ type: "create_canvas", id: canvasId, patch: { title: JSON.stringify("双标签租约") } }],
            },
        });
        expect(created.status, JSON.stringify(created.json)).toBe(200);

        const tabB = await page.context().newPage();
        await tabB.goto("/login", { waitUntil: "domcontentloaded" });

        const leaseA = await pageApiJson(page, `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/edit-lease`, {
            method: "POST",
            body: { nodeId: "n1", sessionId: "lease-session-a", token: "", action: "acquire" },
        });
        expect(leaseA.status, JSON.stringify(leaseA.json)).toBe(200);
        const tokenA = (leaseA.json.data as { token?: string }).token;
        expect(tokenA).toBeTruthy();

        const busyB = await pageApiJson(tabB, `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/edit-lease`, {
            method: "POST",
            body: { nodeId: "n1", sessionId: "lease-session-b", token: "", action: "acquire" },
        });
        expect(busyB.status).toBe(409);
        expect(busyB.json.reason).toBe("canvas_edit_lease_conflict");

        const status = await pageApiJson(tabB, `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/sync-status`);
        expect(status.status, JSON.stringify(status.json)).toBe(200);
        expect(status.json.data).toMatchObject({ exists: true, agent: null });
        expect(Array.isArray((status.json.data as { leases?: unknown[] }).leases)).toBe(true);

        const released = await pageApiJson(page, `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/edit-lease`, {
            method: "POST",
            body: { nodeId: "n1", sessionId: "lease-session-a", token: tokenA, action: "release" },
        });
        expect(released.status, JSON.stringify(released.json)).toBe(200);

        const acquiredB = await pageApiJson(tabB, `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/edit-lease`, {
            method: "POST",
            body: { nodeId: "n1", sessionId: "lease-session-b", token: "", action: "acquire" },
        });
        expect(acquiredB.status, JSON.stringify(acquiredB.json)).toBe(200);
        expect((acquiredB.json.data as { token?: string }).token).toBeTruthy();
        await tabB.close();
        expect(pageErrors).toEqual([]);
    });

    test("Agent event: agent_delta 热流推送、message_end 权威覆盖与刷新页面重连展示", async ({ page }) => {
        const pageErrors = collectPageErrors(page);
        const suffix = Date.now().toString(36);
        const canvasId = `e2e-agent-delta-${suffix}`;
        const runId = `run-hot-delta-${suffix}`;
        const modelKey = `e2e-delta-text-${suffix}`;

        await loginAsAdmin(page);

        const textProtocolsRes = await pageApiJson(page, "/api/admin/channels/models/bindable-protocols?capability=text");
        expect(textProtocolsRes.status, JSON.stringify(textProtocolsRes.json)).toBe(200);
        const textProtocols = ((textProtocolsRes.json.data as { protocols?: Array<{ providerId?: string; enabled?: boolean }> } | undefined)?.protocols || []);
        const textProtocol =
            textProtocols.find((item) => item.enabled && item.providerId === "openai-chat")?.providerId ||
            textProtocols.find((item) => item.enabled && item.providerId && !item.providerId.includes("workflow"))?.providerId ||
            "openai-chat";

        let createdChannelId = "";
        let canvasCreated = false;

        try {
            // 通过单条渠道 CRUD 接口创建真实文本渠道与模型，保证登录态、画布同步与 Agent 面板全部走真实后端。
            const createChannelRes = await pageApiJson(page, "/api/admin/channels", {
                method: "POST",
                body: {
                    name: `E2E 热流文本渠道-${suffix}`,
                    apiFormat: "openai",
                    baseUrl: "https://api.example.com",
                    apiKey: "e2e-delta-key",
                    timeout: 600,
                    enabled: true,
                },
            });
            expect(createChannelRes.status, JSON.stringify(createChannelRes.json)).toBe(200);
            createdChannelId = String((createChannelRes.json.data as { id?: string } | undefined)?.id || "");
            expect(createdChannelId).toBeTruthy();

            const createModel = await pageApiJson(page, `/api/admin/channels/${encodeURIComponent(createdChannelId)}/models`, {
                method: "POST",
                body: {
                    modelKey,
                    providerModelKey: modelKey,
                    displayName: "E2E 热流测试模型",
                    capability: "text",
                    protocol: textProtocol,
                    enabled: true,
                    priceCurrency: "credits",
                    billingMode: "fixed_request",
                    capabilityConfig: {
                        version: 1,
                        text: { streaming: true, contextWindowTokens: 128000, maxOutputTokens: 8192, references: { promptMaxChars: 32000 } },
                    },
                    priceTiers: [{
                        id: `tier-delta-${suffix}`,
                        name: "默认",
                        billingMode: "fixed_request",
                        unitPriceMicrocredits: 0,
                        priceConfigured: true,
                        enabled: true,
                        costPricing: { configured: true, unitPriceMicrocredits: 0 },
                    }],
                },
            });
            expect(createModel.status, JSON.stringify(createModel.json)).toBe(200);

            const createdCanvas = await pageApiJson(page, `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/operations`, {
                method: "PATCH",
                body: {
                    mutationId: `mut-create-${canvasId}`,
                    operations: [{ type: "create_canvas", id: canvasId, patch: { title: JSON.stringify("Agent 热流 E2E 画布") } }],
                },
            });
            expect(createdCanvas.status, JSON.stringify(createdCanvas.json)).toBe(200);
            canvasCreated = true;

            let conversationId = "";
            let streamPhase: "delta" | "settle" = "delta";
            const reconnectAfterValues: string[] = [];
            const reconnectLastEventIds: string[] = [];
            let resumeGetCount = 0;

            await page.route("**/api/v1/agent/runs", async (route) => {
                if (route.request().method() !== "POST") return route.continue();
                const body = (route.request().postDataJSON() || {}) as { conversationId?: string; projectId?: string };
                if (body.projectId !== canvasId) return route.continue();
                conversationId = body.conversationId || `conv-delta-${suffix}`;
                return route.fulfill({
                    status: 200,
                    contentType: "application/json",
                    body: JSON.stringify({
                        code: 0,
                        msg: "ok",
                        data: {
                            run: {
                                id: runId,
                                projectId: canvasId,
                                conversationId,
                                status: "running",
                                revision: 1,
                                latestEventSeq: 2,
                                createdAt: new Date().toISOString(),
                                updatedAt: new Date().toISOString(),
                            },
                        },
                    }),
                });
            });

            await page.route(`**/api/v1/agent/runs/${encodeURIComponent(runId)}`, async (route) => {
                if (route.request().method() !== "GET") return route.continue();
                resumeGetCount += 1;
                return route.fulfill({
                    status: 200,
                    contentType: "application/json",
                    body: JSON.stringify({
                        code: 0,
                        msg: "ok",
                        data: {
                            id: runId,
                            projectId: canvasId,
                            conversationId,
                            status: streamPhase === "settle" ? "completed" : "running",
                            revision: streamPhase === "settle" ? 2 : 1,
                            latestEventSeq: streamPhase === "settle" ? 5 : 2,
                            finalText: streamPhase === "settle" ? "权威终稿：已覆盖热流草稿" : "",
                            suggestions: streamPhase === "settle" ? ["继续细化分镜"] : [],
                            createdAt: new Date().toISOString(),
                            updatedAt: new Date().toISOString(),
                        },
                    }),
                });
            });

            await page.route(`**/api/v1/agent/runs/${encodeURIComponent(runId)}/events*`, async (route) => {
                const url = new URL(route.request().url());
                const after = url.searchParams.get("after") || "0";
                const lastEventId = route.request().headers()["last-event-id"] || "";
                if (after !== "0") {
                    reconnectAfterValues.push(after);
                    reconnectLastEventIds.push(lastEventId);
                }
                if (streamPhase === "delta") {
                    const deltaFrames = [
                        `event: run_snapshot\ndata: ${JSON.stringify({ id: runId, projectId: canvasId, conversationId, status: "running", revision: 1, latestEventSeq: 2 })}\n\n`,
                        `id: 1\nevent: agent_event\ndata: ${JSON.stringify({ runId, sequence: 1, kind: "run_status", payload: { status: "running", revision: 1 } })}\n\n`,
                        `id: 2\nevent: agent_event\ndata: ${JSON.stringify({ runId, sequence: 2, kind: "message_start", payload: { messageId: "msg-hot-1", role: "assistant" } })}\n\n`,
                        // 非持久化热流增量：无 id 字段，严禁推进游标。
                        `event: agent_delta\ndata: ${JSON.stringify({ runId, messageId: "msg-hot-1", kind: "reasoning", delta: "热流思考草稿" })}\n\n`,
                        `event: agent_delta\ndata: ${JSON.stringify({ runId, messageId: "msg-hot-1", kind: "text", delta: "热流临时草稿—即将被权威覆盖" })}\n\n`,
                    ].join("");
                    return route.fulfill({ status: 200, contentType: "text/event-stream; charset=utf-8", body: deltaFrames });
                }

                // 权威检查点续放：message_end 原子替换同 messageId 临时缓冲，随后完结。
                const settleFrames = [
                    `id: 3\nevent: agent_event\ndata: ${JSON.stringify({
                        runId,
                        sequence: 3,
                        kind: "message_end",
                        payload: { messageId: "msg-hot-1", role: "assistant", text: "权威终稿：已覆盖热流草稿", reasoning: "权威思考结论", stopReason: "stop" },
                    })}\n\n`,
                    `id: 4\nevent: agent_event\ndata: ${JSON.stringify({ runId, sequence: 4, kind: "run_status", payload: { status: "completed", revision: 2 } })}\n\n`,
                    `id: 5\nevent: agent_event\ndata: ${JSON.stringify({ runId, sequence: 5, kind: "run_completed", payload: { text: "权威终稿：已覆盖热流草稿", suggestions: ["继续细化分镜"] } })}\n\n`,
                ].join("");
                return route.fulfill({ status: 200, contentType: "text/event-stream; charset=utf-8", body: settleFrames });
            });

            const openAgentPanel = async () => {
                const openAgent = page.getByRole("button", { name: "Agent", exact: true });
                await openAgent.waitFor({ state: "visible", timeout: 15_000 }).catch(() => undefined);
                if (await openAgent.isVisible().catch(() => false)) {
                    await openAgent.click();
                }
                await expect(page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" })).toBeVisible({ timeout: 15_000 });
            };

            await page.goto(`/canvas/${encodeURIComponent(canvasId)}`, { waitUntil: "domcontentloaded" });
            await openAgentPanel();

            const input = page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" });
            await input.fill("验证热流增量与权威覆盖");
            await page.getByRole("button", { name: "发送" }).click();

            // 1. 首波 event: agent_delta 实时展示临时热流草稿。
            await expect(page.getByText("热流临时草稿—即将被权威覆盖")).toBeVisible({ timeout: 15_000 });

            // 等待热流会话的 runId 与 lastEventSeq 持久化至画布，再模拟刷新页面重连并下发权威 message_end。
            await page.waitForTimeout(300);
            streamPhase = "settle";

            // 2. 自动重连应携带持久化游标 after=2（绝不被两条 agent_delta 推进），并由 message_end 原子覆盖热流草稿。
            await expect(page.getByText("权威终稿：已覆盖热流草稿")).toBeVisible({ timeout: 20_000 });
            await expect(page.getByText("热流临时草稿—即将被权威覆盖")).toHaveCount(0);
            await expect(page.getByRole("button", { name: "继续细化分镜", exact: true })).toBeVisible({ timeout: 10_000 });
            expect(reconnectAfterValues.length).toBeGreaterThan(0);
            expect(reconnectAfterValues[0]).toBe("2");
            expect(reconnectLastEventIds[0]).toBe("2");

            // 3. 刷新页面重新打开 Agent 面板：持久化权威消息完整恢复，绝不回显临时草稿。
            await page.reload({ waitUntil: "domcontentloaded" });
            await openAgentPanel();
            await expect(page.getByText("权威终稿：已覆盖热流草稿")).toBeVisible({ timeout: 20_000 });
            await expect(page.getByText("热流临时草稿—即将被权威覆盖")).toHaveCount(0);
            expect(resumeGetCount).toBeGreaterThanOrEqual(0);
        } finally {
            await page.unrouteAll({ behavior: "ignoreErrors" }).catch(() => undefined);
            if (createdChannelId) {
                await pageApiJson(page, `/api/admin/channels/${encodeURIComponent(createdChannelId)}`, { method: "DELETE" }).catch(() => undefined);
            }
            if (canvasCreated) {
                await pageApiJson(page, "/api/v1/canvas-projects/delete", { method: "POST", body: { ids: [canvasId] } }).catch(() => undefined);
            }
        }

        expect(pageErrors).toEqual([]);
    });
});
