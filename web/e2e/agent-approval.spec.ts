import { expect, test, type Page } from "@playwright/test";

import { installE2EFixture } from "./fixtures";

async function loginAs(page: Page, username: string) {
    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByPlaceholder("注册时填写的昵称").fill(username);
    await page.getByPlaceholder("请输入密码").fill("secret-pass");
    await page.getByText("我已阅读并同意").click();
    await page.locator('button[type="submit"]').first().evaluate((element) => (element as HTMLButtonElement).click());
    await expect(page).not.toHaveURL(/\/login(?:\?|$)/, { timeout: 15_000 });
}

async function openAgentPanel(page: Page) {
    await page.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
    const openAgent = page.getByRole("button", { name: "Agent", exact: true });
    await openAgent.waitFor({ state: "visible", timeout: 15_000 }).catch(() => undefined);
    if (await openAgent.isVisible().catch(() => false)) await openAgent.click();
    await expect(page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" })).toBeVisible({ timeout: 15_000 });
}

test("草稿批准后独立确认付费，拒绝后刷新仅回看两份回执", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    const decisions: Array<Record<string, unknown>> = [];
    let conversationId = "";
    const identity = { projectId: "canvas-e2e", runId: "run-draft", callId: "same-call", runtime: "api", tool: "generate_video" };
    const stage = () => decisions.length === 0 ? "canvas" : "media";
    const pointer = () => ({ ...identity, id: `wait-${stage()}`, formId: `ap-${stage()}`, formVersion: 1, kind: "approval", status: "waiting", canResume: false });
    const card = (name: string) => {
        const decision = decisions.find((item) => item.approvalId === `ap-${name}`);
        const media = name === "media";
        return {
            intent: { ...identity, conversationId, stage: name, version: 1, digest: `digest-${name}`, revision: 2,
                command: JSON.stringify({ operations: [{ type: "create_node", node: { id: "draft", title: "样片" } }],
                    ...(media ? { request: { NodeID: "draft", Prompt: "生成样片" }, price: { model: "video-model", amountMicrocredits: 2_000_000, version: 1 } } : {}) }) },
            approval: { approvalId: `ap-${name}`, state: decision?.decision ?? "pending", expiresAt: "2030-01-01T00:00:00Z", reason: decision?.reason },
            attempt: { state: decision ? media ? "closed" : "completed" : "waiting" },
        };
    };
    const ok = (data: unknown) => ({ json: { code: 0, msg: "ok", data } });
    await page.route("**/api/v1/agent/work?*", (route) => {
        conversationId = new URL(route.request().url()).searchParams.get("conversationId")!;
        return route.fulfill(ok({ version: decisions.length + 1, waiting: decisions.length < 2 ? pointer() : undefined }));
    });
    await page.route("**/api/v1/agent/actions?*", (route) => {
        conversationId = new URL(route.request().url()).searchParams.get("conversationId")!;
        return route.fulfill(ok(decisions.length ? [card("media"), card("canvas")] : [card("canvas")]));
    });
    await page.route("**/api/v1/agent/runs/run-draft", (route) => {
        const { id: waitingCallId, formId, formVersion, tool, callId, runtime, kind, status } = pointer();
        return route.fulfill(ok({ id: identity.runId, projectId: identity.projectId, conversationId, status: "waiting_approval", revision: 2, latestEventSeq: 4,
            projection: { version: 2, eventWatermark: 4, contextUsage: [], waitingCall: { waitingCallId, formId, formVersion, tool, callId, runtime, kind, status },
                tools: [{ kind: "tool_pending", payload: { callId, name: tool, code: "waiting_approval", waitingCallId, approvalId: formId, formId, formVersion, kind } }] } }));
    });
    await page.route("**/api/v1/agent/actions/decide", (route) => {
        const current = stage();
        decisions.push(route.request().postDataJSON());
        return route.fulfill(ok(card(current)));
    });
    await loginAs(page, "tester");
    await openAgentPanel(page);
    const host = page.locator("[data-canvas-interaction-host]");
    await expect(host).toContainText("仅创建节点，暂不提交生成");
    await host.getByRole("button", { name: "创建草稿" }).click();
    await expect(host.getByRole("button", { name: "确认并付费" })).toBeVisible();
    await expect(host).toContainText("本次最多 2 积分");
    expect(decisions).toMatchObject([{ approvalId: "ap-canvas", decision: "approved", digest: "digest-canvas" }]);
    await host.getByRole("button", { name: "拒绝原因" }).click();
    await host.getByLabel("拒绝原因").fill("只保留草稿");
    await host.getByRole("button", { name: "暂不执行" }).click();
    await expect(page.locator("[data-approval-history] summary")).toContainText("审批记录（2）");
    await expect(host).toHaveCount(0);
    await page.reload();
    await openAgentPanel(page);
    await page.locator("[data-approval-history] summary").click();
    await expect(page.locator('[data-approval-receipt="ap-media"]')).toContainText("只保留草稿");
    await expect(page.locator('[data-approval-receipt="ap-canvas"]')).toContainText("已批准");
    await expect(host).toHaveCount(0);
    expect(decisions).toHaveLength(2);
    expect(decisions[1]).toMatchObject({ approvalId: "ap-media", decision: "rejected", digest: "digest-media", idempotencyKey: "ap-media:rejected" });
    expect(pageErrors).toEqual([]);
});

test("服务端待审批记录无需刷新即可展示唯一固定审批卡，批准后立即撤掉且刷新不再可批", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    let conversationId = "";
    let decided = false;
    const decideRequests: Array<Record<string, unknown>> = [];

    const waiting = {
        version: 1,
        waiting: { id: "w-approval", runtime: "api", kind: "approval", runId: "run-approval", callId: "call-approval", tool: "generate_video", formId: "ap-approval", formVersion: 1, status: "waiting", canResume: false },
    };
    const actionCard = () => ({
        intent: {
            projectId: "canvas-e2e", conversationId, runtime: "api", runId: "run-approval", callId: "call-approval",
            tool: "generate_video", stage: "media", version: 1, digest: "digest-approval", revision: 2,
            command: JSON.stringify({
                operations: [{ type: "create_node", node: { id: "draft-e2e", title: "洗衣粉广告" } }],
                request: { NodeID: "draft-e2e", Prompt: "生成一支洗衣粉广告视频", Options: { seconds: 5, size: "720p" } },
                price: { model: "grok-imagine-video", amountMicrocredits: 2_000_000, version: 1, channel: "public-1" },
            }),
        },
        approval: { approvalId: "ap-approval", state: decided ? "approved" : "pending", expiresAt: "2030-01-01T00:00:00Z" },
        attempt: { state: decided ? "completed" : "waiting" },
    });

    await page.route("**/api/v1/agent/work?*", (route) => {
        const url = new URL(route.request().url());
        conversationId = url.searchParams.get("conversationId") || conversationId;
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data: decided ? { version: 2 } : waiting }) });
    });
    await page.route("**/api/v1/agent/actions?*", (route) => {
        const url = new URL(route.request().url());
        conversationId = url.searchParams.get("conversationId") || conversationId;
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data: [actionCard()] }) });
    });
    await page.route("**/api/v1/agent/actions/decide", (route) => {
        decideRequests.push(route.request().postDataJSON() as Record<string, unknown>);
        decided = true;
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data: actionCard() }) });
    });
    await page.route("**/api/v1/agent/runs/run-approval", (route) => route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
            code: 0,
            msg: "ok",
            data: {
                id: "run-approval", projectId: "canvas-e2e", conversationId, status: "waiting_approval", revision: 2, latestEventSeq: 4,
                projection: {
                    version: 2, eventWatermark: 4,
                    waitingCall: { waitingCallId: "w-approval", runtime: "api", kind: "approval", callId: "call-approval", tool: "generate_video", formId: "ap-approval", formVersion: 1, status: "waiting" },
                    tools: [{ kind: "tool_pending", payload: { callId: "call-approval", name: "generate_video", code: "waiting_approval", summary: "待确认付费生成", waitingCallId: "w-approval", approvalId: "ap-approval", formId: "ap-approval", formVersion: 1, kind: "approval" } }],
                    contextUsage: [],
                },
            },
        }),
    }));

    await loginAs(page, "tester");
    await openAgentPanel(page);

    const host = page.locator("[data-canvas-interaction-host]");
    const confirm = page.getByRole("button", { name: "确认并付费" });
    await expect(confirm).toBeVisible({ timeout: 15_000 });
    expect(await confirm.count()).toBe(1);
    expect(await page.getByRole("button", { name: "暂不执行" }).count()).toBe(1);
    expect(await host.getByRole("heading", { name: "生成视频 · 洗衣粉广告" }).count()).toBe(1);
    expect(await host.evaluate((element) => Boolean(element.closest("[data-thread-row-key]")))).toBe(false);
    await expect(host).toContainText("费用上限：本次最多 2 积分");
    await expect(host).toContainText("时长 5 秒");
    await expect(host).toContainText("有效期至");
    // 审批卡固定在交互区，不出现第二套决定按钮。
    expect(await page.getByRole("button", { name: /同意执行|确认删除|创建草稿/ }).count()).toBe(0);

    await confirm.click();
    await expect.poll(() => decideRequests.length).toBe(1);
    expect(decideRequests[0]).toMatchObject({
        projectId: "canvas-e2e", approvalId: "ap-approval", version: 1, digest: "digest-approval",
        idempotencyKey: "ap-approval:approved", decision: "approved",
    });
    await expect(confirm).toHaveCount(0, { timeout: 10_000 });
    await expect(host).toHaveCount(0);

    await openAgentPanel(page);
    await expect(page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole("button", { name: "确认并付费" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "暂不执行" })).toHaveCount(0);
    await expect(host).toHaveCount(0);
    expect(decideRequests).toHaveLength(1);
    expect(pageErrors).toEqual([]);
});

test("运行中等待事件到达后无需刷新或等待轮询即出现一张可操作审批卡", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    let conversationId = "";
    let live = false;
    let decided = false;
    let pushedAt = 0;
    let firstWaitingFetchAt = 0;
    const decideRequests: Array<Record<string, unknown>> = [];

    const waiting = {
        version: 1,
        waiting: { id: "w-live", runtime: "api", kind: "approval", runId: "run-e2e", callId: "call-live", tool: "generate_video", formId: "ap-live", formVersion: 1, status: "waiting", canResume: false },
    };
    const liveCard = () => ({
        intent: {
            projectId: "canvas-e2e", conversationId, runtime: "api", runId: "run-e2e", callId: "call-live",
            tool: "generate_video", stage: "media", version: 1, digest: "digest-live", revision: 2,
            command: JSON.stringify({
                operations: [{ type: "create_node", node: { id: "draft-live", title: "运行中广告" } }],
                request: { NodeID: "draft-live", Prompt: "生成运行中广告视频", Options: { seconds: 5 } },
                price: { model: "grok-imagine-video", amountMicrocredits: 1_500_000, version: 1, channel: "public-1" },
            }),
        },
        approval: { approvalId: "ap-live", state: decided ? "approved" : "pending", expiresAt: "2030-01-01T00:00:00Z" },
        attempt: { state: decided ? "completed" : "waiting" },
    });

    await page.route("**/api/v1/agent/work?*", (route) => {
        const url = new URL(route.request().url());
        conversationId = url.searchParams.get("conversationId") || conversationId;
        // 仅记录 SSE 推送之后触发的新拉取时间，避免推送前旧请求掩盖实时刷新缺失。
        if (pushedAt > 0 && live && !decided) firstWaitingFetchAt ||= Date.now();
        const data = decided ? { version: 2 } : live ? waiting : { version: 0 };
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data }) });
    });
    await page.route("**/api/v1/agent/actions?*", (route) => {
        const url = new URL(route.request().url());
        conversationId = url.searchParams.get("conversationId") || conversationId;
        const data = decided ? [liveCard()] : live ? [liveCard()] : [];
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data }) });
    });
    await page.route("**/api/v1/agent/actions/decide", (route) => {
        decideRequests.push(route.request().postDataJSON() as Record<string, unknown>);
        decided = true;
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data: liveCard() }) });
    });
    await page.route("**/api/v1/agent/runs/run-e2e/events*", (route) => {
        live = true;
        pushedAt = Date.now();
        const events: Array<[number, string, Record<string, unknown>]> = [
            [1, "run_status", { status: "running", revision: 1 }],
            [2, "message_start", { messageId: "msg-live", role: "assistant" }],
            [3, "message_delta", { messageId: "msg-live", delta: "正在准备确认" }],
            [4, "tool_started", { callId: "call-live", name: "generate_video" }],
            [5, "tool_pending", { callId: "call-live", name: "generate_video", code: "waiting_approval", summary: "待确认付费生成", waitingCallId: "w-live", approvalId: "ap-live", formId: "ap-live", formVersion: 1, kind: "approval" }],
            [6, "waiting_call", { waitingCallId: "w-live", runtime: "api", kind: "approval", callId: "call-live", tool: "generate_video", formId: "ap-live", formVersion: 1, status: "waiting" }],
        ];
        const bodyText = events.map(([sequence, kind, payload]) => `id: ${sequence}\nevent: agent_event\ndata: ${JSON.stringify({ runId: "run-e2e", sequence, kind, payload })}\n\n`).join("");
        return route.fulfill({ status: 200, contentType: "text/event-stream; charset=utf-8", body: bodyText });
    });

    await loginAs(page, "tester");
    await openAgentPanel(page);
    // 等待公共模型目录加载完成，避免发送请求与设置初始化竞态。
    await page.getByRole("button", { name: "选择模型" }).click();
    await expect(page.getByText("GPT 5.5").first()).toBeVisible({ timeout: 10_000 });
    await page.keyboard.press("Escape");
    const input = page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" });
    await input.fill("请生成广告视频");
    await page.getByRole("button", { name: "发送" }).click();

    const host = page.locator("[data-canvas-interaction-host]");
    // 先强制确认 SSE 已推送且推送后触发了真实等待查询（firstWaitingFetchAt >= pushedAt），彻底杜绝 0 - pushedAt 负数假通过。
    await expect.poll(() => pushedAt, { timeout: 3000 }).toBeGreaterThan(0);
    await expect.poll(() => firstWaitingFetchAt, { timeout: 3000 }).toBeGreaterThanOrEqual(pushedAt);
    expect(firstWaitingFetchAt).toBeGreaterThanOrEqual(pushedAt);
    expect(firstWaitingFetchAt - pushedAt).toBeLessThan(2500);
    await expect(page.getByRole("button", { name: "确认并付费" })).toBeVisible({ timeout: 3000 });
    expect(Date.now() - pushedAt).toBeLessThan(2500);
    await expect(page.getByText("正在准备确认")).toBeVisible();
    expect(await page.getByRole("button", { name: "确认并付费" }).count()).toBe(1);
    await expect(host).toContainText("生成视频 · 运行中广告");
    // 正文/工具摘要留在消息区，审批操作只在固定交互区出现一次。
    expect(await host.evaluate((element) => Boolean(element.closest("[data-thread-row-key]")))).toBe(false);
    await page.getByRole("button", { name: "确认并付费" }).click();
    await expect.poll(() => decideRequests.length).toBe(1);
    expect(decideRequests[0]).toMatchObject({ approvalId: "ap-live", idempotencyKey: "ap-live:approved", decision: "approved", version: 1, digest: "digest-live" });
    await expect(page.getByRole("button", { name: "确认并付费" })).toHaveCount(0, { timeout: 10_000 });
    expect(pageErrors).toEqual([]);
});
