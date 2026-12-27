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

test("思考与工具调用按服务端事件时序交错展示，不按类型重新聚合", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await page.route("**/api/v1/agent/runs/run-e2e/events*", (route) => {
        const events: Array<[number, string, Record<string, unknown>]> = [
            [1, "run_status", { status: "running", revision: 1 }],
            [2, "message_start", { messageId: "msg-order", role: "assistant" }],
            [3, "reasoning_delta", { messageId: "msg-order", delta: "第一段思考" }],
            [4, "tool_started", { callId: "call-order-1", name: "get_canvas_summary" }],
            [5, "tool_completed", { callId: "call-order-1", name: "get_canvas_summary", outcome: "completed", result: { ok: true }, summary: "读取画布完成" }],
            [6, "reasoning_delta", { messageId: "msg-order", delta: "第二段思考" }],
            [7, "tool_started", { callId: "call-order-2", name: "get_node" }],
            [8, "tool_completed", { callId: "call-order-2", name: "get_node", outcome: "completed", result: { ok: true, nodeId: "node-a" }, summary: "读取节点完成" }],
            [9, "message_delta", { messageId: "msg-order", delta: "最终回答" }],
            [10, "run_completed", { text: "最终回答" }],
        ];
        const bodyText = events.map(([sequence, kind, payload]) => `id: ${sequence}\nevent: agent_event\ndata: ${JSON.stringify({ runId: "run-e2e", sequence, kind, payload })}\n\n`).join("");
        return route.fulfill({ status: 200, contentType: "text/event-stream; charset=utf-8", body: bodyText });
    });
    await loginAs(page, "tester");
    await openAgentPanel(page);
    await page.getByRole("button", { name: "选择模型" }).click();
    await expect(page.getByText("GPT 5.5").first()).toBeVisible({ timeout: 10_000 });
    await page.keyboard.press("Escape");
    const input = page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" });
    await input.fill("按顺序执行");
    await page.getByRole("button", { name: "发送" }).click();
    await expect(page.getByText("最终回答")).toBeVisible({ timeout: 15_000 });
    await page.locator('[data-slot="run-activity"] [data-slot="collapsible-trigger"]').first().click();

    const entries = await page.locator('[data-slot="run-activity"] li[data-activity-kind]').allInnerTexts();
    const joined = entries.join("\n");
    const firstThinking = joined.indexOf("第一段思考");
    const firstTool = joined.indexOf("画布摘要");
    const secondThinking = joined.indexOf("第二段思考");
    const secondTool = joined.indexOf("读取节点");
    const tools = page.locator('[data-slot="run-activity"] [data-slot="tool-call"]');
    await expect(tools).toHaveCount(2);
    const trigger = tools.first().getByRole("button", { name: /画布摘要/ });
    await trigger.press("Enter");
    await expect(trigger).toHaveAttribute("aria-expanded", "true");
    await expect(tools.first().getByText("请求", { exact: true })).toBeVisible();
    await expect(tools.first().getByText("读取画布完成")).toBeVisible();
    await expect(tools.first().getByText(/读取当前画布摘要、节点、连线、配置和任务状态。/)).toBeVisible();
    await expect(tools.last().getByRole("button")).toHaveAttribute("aria-expanded", "false");
    await trigger.press("Space");
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(firstThinking).toBeGreaterThanOrEqual(0);
    expect(firstThinking).toBeLessThan(firstTool);
    expect(firstTool).toBeLessThan(secondThinking);
    expect(secondThinking).toBeLessThan(secondTool);
    expect(pageErrors).toEqual([]);
});

test("run_status(completed) 后不提前断流，完整消费紧随其后的 run_completed 正文与推荐", async ({ page }) => {
    await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    let eventsRequests = 0;

    await page.route("**/api/v1/agent/runs/run-e2e/events*", (route) => {
        eventsRequests += 1;
        const events: Array<[number, string, Record<string, unknown>]> = [
            [1, "run_status", { status: "running", revision: 1 }],
            [2, "message_start", { messageId: "msg-terminal-order", role: "assistant" }],
            [3, "reasoning_delta", { messageId: "msg-terminal-order", delta: "先核对画布状态" }],
            [4, "tool_started", { callId: "call-terminal-order", name: "get_canvas_summary" }],
            [5, "tool_completed", {
                callId: "call-terminal-order",
                name: "get_canvas_summary",
                outcome: "completed",
                result: { ok: true },
                summary: "画布摘要已就绪",
            }],
            [6, "message_delta", { messageId: "msg-terminal-order", delta: "阶段性答复" }],
            // 服务端先发 run_status(completed)，随后才发携带最终正文与推荐列表的 run_completed；
            // 若控制器在 run_status(completed) 提前中断 SSE，下方最终正文与推荐按钮均会丢失。
            [7, "run_status", { status: "completed", revision: 2 }],
            [8, "run_completed", {
                text: "最终答复已完整送达",
                suggestions: ["继续优化构图", "导出分镜脚本"],
            }],
        ];
        const bodyText = events
            .map(([sequence, kind, payload]) => `id: ${sequence}\nevent: agent_event\ndata: ${JSON.stringify({ runId: "run-e2e", sequence, kind, payload })}\n\n`)
            .join("");
        return route.fulfill({ status: 200, contentType: "text/event-stream; charset=utf-8", body: bodyText });
    });

    await loginAs(page, "tester");
    await openAgentPanel(page);
    await page.getByRole("button", { name: "选择模型" }).click();
    await expect(page.getByText("GPT 5.5").first()).toBeVisible({ timeout: 10_000 });
    await page.keyboard.press("Escape");

    const input = page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" });
    await input.fill("验证完成态完整事件流");
    await page.getByRole("button", { name: "发送" }).click();

    // 必须消费到 run_completed 携带的最终正文与全部推荐按钮，且不再停留在阶段性答复。
    await expect(page.getByText("最终答复已完整送达", { exact: true })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole("button", { name: "继续优化构图", exact: true })).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole("button", { name: "导出分镜脚本", exact: true })).toBeVisible({ timeout: 10_000 });
    await expect(page.getByText("阶段性答复", { exact: true })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "发送" })).toBeVisible({ timeout: 10_000 });
    expect(eventsRequests).toBe(1);

    // 展开已完成的活动组，核验思考与工具顺序完整保留。
    await page.locator('[data-slot="run-activity"] [data-slot="collapsible-trigger"]').first().click();
    const entries = await page.locator('[data-slot="run-activity"] li[data-activity-kind]').allInnerTexts();
    const joined = entries.join("\n");
    const thinkingIndex = joined.indexOf("先核对画布状态");
    const toolIndex = joined.indexOf("画布摘要");
    expect(thinkingIndex).toBeGreaterThanOrEqual(0);
    expect(toolIndex).toBeGreaterThan(thinkingIndex);
    const toolTrigger = page.locator('[data-slot="run-activity"] [data-slot="tool-call"]').first().getByRole("button", { name: /画布摘要/ });
    await toolTrigger.click();
    await expect(page.locator('[data-slot="run-activity"] [data-slot="tool-call"]').first().getByText("画布摘要已就绪")).toBeVisible();
    expect(pageErrors).toEqual([]);
});
