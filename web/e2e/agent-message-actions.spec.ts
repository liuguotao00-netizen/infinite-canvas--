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

test("消息操作通过官方协议复制正文并按原助手与父消息精确重试，同时保留当前草稿", async ({ page, context }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);

    await loginAs(page, "tester");
    await openAgentPanel(page);
    await page.getByRole("button", { name: "选择模型" }).click();
    await expect(page.getByText("GPT 5.5").first()).toBeVisible({ timeout: 10_000 });
    await page.keyboard.press("Escape");

    const input = page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" });
    await input.fill("请读取画布摘要");
    await page.getByRole("button", { name: "发送" }).click();
    await expect(page.getByText("真实流式正文")).toBeVisible({ timeout: 15_000 });
    expect(fixture.state.agentRunRequests).toHaveLength(1);
    const originalRequest = fixture.state.agentRunRequests[0]!;

    // 当前未发送草稿必须保留；正文复制排除思考/工具内容。
    await input.fill("未发送草稿");
    const copyButton = page.getByRole("button", { name: "复制正文" });
    await expect(copyButton).toBeVisible();
    await copyButton.click();
    await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe("真实流式正文");
    await expect(page.getByRole("button", { name: "已复制正文" })).toBeVisible();
    await expect(page.getByRole("button", { name: "复制正文" })).toBeVisible({ timeout: 5_000 });

    const reloadButton = page.getByRole("button", { name: "重新生成" });
    await expect(reloadButton).toBeEnabled({ timeout: 10_000 });
    await reloadButton.click();
    await expect.poll(() => fixture.state.agentRunRequests.length, { timeout: 10_000 }).toBe(2);
    const retryRequest = fixture.state.agentRunRequests[1]!;
    expect(retryRequest.prompt).toBe("请读取画布摘要");
    expect(retryRequest.idempotencyKey).not.toBe(originalRequest.idempotencyKey);
    expect(retryRequest.textModel).toBe(originalRequest.textModel);
    expect(retryRequest.textThinkingLevel).toBe(originalRequest.textThinkingLevel);
    // 重试不消耗或覆盖当前未发送草稿。
    await expect(input).toContainText("未发送草稿");
    expect(pageErrors).toEqual([]);
});

test("推荐点击只发送按钮全文，保留草稿；下轮无建议时不再显示旧按钮或引导", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const now = new Date().toISOString();
    const prompt = "请分析角色之间的关系";
    fixture.project.activeChatId = "session-suggestions";
    fixture.project.chatSessions = [{
        id: "session-suggestions", provider: "api", uiSchema: 2, title: "推荐测试", createdAt: now, updatedAt: now,
        messages: [
            { id: "u", role: "user", text: "介绍角色", status: "success" },
            { id: "a", role: "assistant", text: "角色介绍", status: "success", suggestions: [prompt] },
        ],
    }];
    await loginAs(page, "tester");
    await openAgentPanel(page);
    const input = page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" });
    await input.fill("未发送草稿");
    const button = page.getByRole("button", { name: prompt, exact: true });
    await button.click();
    await expect(page.getByText("真实流式正文")).toBeVisible({ timeout: 15_000 });
    expect(fixture.state.agentRunRequests.map((request) => request.prompt)).toEqual([prompt]);
    await expect(input).toContainText("未发送草稿");
    await expect(button).toHaveCount(0);
    await expect(page.getByRole("button", { name: "整理当前画布", exact: true })).toHaveCount(0);
});

test("缺少原请求快照的消息重试给出明确错误且零新 Run", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const now = "2026-12-20T00:00:00Z";
    fixture.project.activeChatId = "session-no-snapshot";
    fixture.project.chatSessions = [{
        id: "session-no-snapshot", provider: "api", uiSchema: 2, title: "缺少快照", createdAt: now, updatedAt: now,
        messages: [
            { id: "u-old", role: "user", text: "旧提问", status: "success" },
            { id: "a-old", role: "assistant", text: "旧回答", status: "success" },
        ],
    }];
    await loginAs(page, "tester");
    await openAgentPanel(page);
    await expect(page.getByText("旧回答")).toBeVisible({ timeout: 15_000 });
    const reloadButton = page.getByRole("button", { name: "重新生成" });
    await expect(reloadButton).toBeEnabled();
    await reloadButton.click();
    await expect(page.getByText("缺少原请求信息，无法重新生成")).toBeVisible({ timeout: 5_000 });
    expect(fixture.state.agentRunRequests).toHaveLength(0);
});
