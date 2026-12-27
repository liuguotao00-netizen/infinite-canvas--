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

function makeSession(pairs: number) {
    const now = "2026-12-20T00:00:00Z";
    const messages: Array<Record<string, unknown>> = [];
    for (let index = 0; index < pairs; index += 1) {
        messages.push({ id: `u-${index}`, role: "user", text: `第 ${index} 条提问`, status: "success" });
        messages.push({ id: `a-${index}`, role: "assistant", text: `第 ${index} 条回答：${"较长的正文内容用于撑开滚动区域。".repeat(6)}`, status: "success" });
    }
    return { id: "session-scroll", provider: "api", uiSchema: 2, title: "滚动测试", messages, createdAt: now, updatedAt: now };
}

async function openScrollSession(page: Page, pairs: number) {
    const fixture = await installE2EFixture(page);
    fixture.project.chatSessions = [makeSession(pairs)];
    fixture.project.activeChatId = "session-scroll";
    await loginAs(page, "tester");
    await page.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
    const openAgent = page.getByRole("button", { name: "Agent", exact: true });
    await openAgent.waitFor({ state: "visible", timeout: 15_000 }).catch(() => undefined);
    if (await openAgent.isVisible().catch(() => false)) await openAgent.click();
    await expect(page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText(`第 ${pairs - 1} 条回答`, { exact: false }).last()).toBeVisible({ timeout: 15_000 });
    return fixture;
}

async function scrollContainerMetrics(page: Page) {
    return page.locator("[data-thread-row-key]").last().evaluate((element) => {
        let parent = element.parentElement;
        while (parent) {
            const style = getComputedStyle(parent);
            if (/(auto|scroll)/.test(style.overflowY) && parent.scrollHeight > parent.clientHeight + 20) {
                return { scrollTop: parent.scrollTop, scrollHeight: parent.scrollHeight, clientHeight: parent.clientHeight };
            }
            parent = parent.parentElement;
        }
        return null;
    });
}

async function scrollToTop(page: Page) {
    await page.locator("[data-thread-row-key]").last().evaluate((element) => {
        let parent = element.parentElement;
        while (parent) {
            const style = getComputedStyle(parent);
            if (/(auto|scroll)/.test(style.overflowY) && parent.scrollHeight > parent.clientHeight + 20) {
                parent.scrollTop = 0;
                parent.dispatchEvent(new Event("scroll"));
                return;
            }
            parent = parent.parentElement;
        }
    });
}

for (const scenario of [
    { name: "小列表官方 Viewport", pairs: 12 },
    { name: "大列表虚拟化", pairs: 30 },
] as const) {
    test(`${scenario.name}贴底自动定位，上滑后可一键回到底部`, async ({ page }) => {
        const pageErrors: string[] = [];
        page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
        await openScrollSession(page, scenario.pairs);
        await expect.poll(async () => {
            const metrics = await scrollContainerMetrics(page);
            return metrics ? metrics.scrollHeight - metrics.scrollTop - metrics.clientHeight : 9999;
        }, { timeout: 5_000 }).toBeLessThanOrEqual(8);
        await expect(page.getByRole("button", { name: "回到底部" })).toBeHidden();

        await scrollToTop(page);
        const topButton = page.getByRole("button", { name: "回到底部" });
        await expect(topButton).toBeVisible({ timeout: 5_000 });
        await topButton.click();
        await expect.poll(async () => {
            const metrics = await scrollContainerMetrics(page);
            return metrics ? metrics.scrollHeight - metrics.scrollTop - metrics.clientHeight : 9999;
        }, { timeout: 5_000 }).toBeLessThanOrEqual(8);
        await expect(topButton).toBeHidden();
        await expect(page.getByText(`第 ${scenario.pairs - 1} 条回答`, { exact: false }).last()).toBeVisible();
        expect(pageErrors).toEqual([]);
    });
}

async function visibleAnchor(page: Page) {
    return page.evaluate(() => {
        const rows = Array.from(document.querySelectorAll<HTMLElement>("[data-thread-row-key]"));
        for (const row of rows) {
            let parent = row.parentElement;
            while (parent) {
                const style = getComputedStyle(parent);
                if (/(auto|scroll)/.test(style.overflowY) && parent.scrollHeight > parent.clientHeight + 20) {
                    const viewport = parent.getBoundingClientRect();
                    const rect = row.getBoundingClientRect();
                    if (rect.bottom > viewport.top + 0.5 && rect.top < viewport.bottom - 0.5) {
                        return { key: row.dataset.threadRowKey || "", offset: rect.top - viewport.top, mounted: rows.length };
                    }
                    break;
                }
                parent = parent.parentElement;
            }
        }
        return { key: "", offset: 0, mounted: rows.length };
    });
}

test("80 行以内切换虚拟化时保留上滑阅读锚点", async ({ page }) => {
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    const fixture = await openScrollSession(page, 26);
    const beforeCount = await page.locator("[data-thread-row-key]").count();
    expect(beforeCount).toBeLessThanOrEqual(80);
    expect(beforeCount).toBeGreaterThanOrEqual(76);
    await page.locator("[data-thread-row-key]").last().evaluate((element) => {
        let parent = element.parentElement;
        while (parent) {
            const style = getComputedStyle(parent);
            if (/(auto|scroll)/.test(style.overflowY) && parent.scrollHeight > parent.clientHeight + 20) {
                parent.scrollTop = Math.max(0, parent.scrollTop - 420);
                parent.dispatchEvent(new Event("scroll"));
                return;
            }
            parent = parent.parentElement;
        }
    });
    const before = await visibleAnchor(page);
    expect(before.key).not.toBe("");

    await page.getByRole("button", { name: /选择模型/ }).click();
    await expect(page.getByText("GPT 5.5").first()).toBeVisible({ timeout: 10_000 });
    await page.keyboard.press("Escape");
    const input = page.getByRole("textbox", { name: "描述创作目标，或让我继续操作画布" });
    await input.fill("追加一条消息触发虚拟化");
    const eventsResponse = page.waitForResponse(
        (response) => response.url().includes("/api/v1/agent/runs/run-e2e/events") && response.status() === 200,
        { timeout: 15_000 },
    );
    await page.getByRole("button", { name: "发送" }).click();
    await expect.poll(() => fixture.state.agentRunRequests.length, { timeout: 15_000 }).toBe(1);
    // 用确定性网络与 UI 终态条件替代固定 sleep：等待事件流响应完成、上下文用量已渲染且退出运行态。
    await eventsResponse;
    await expect(page.getByRole("button", { name: "上下文用量" })).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole("button", { name: "发送" })).toBeVisible({ timeout: 10_000 });

    // 行数超过 80 后改为虚拟化托管，但不应拉回底部或丢失原阅读位置。
    await expect.poll(async () => (await visibleAnchor(page)).mounted, { timeout: 5_000 }).toBeLessThan(beforeCount);
    await expect.poll(async () => {
        const after = await visibleAnchor(page);
        return after.key === before.key ? Math.abs(after.offset - before.offset) : 9999;
    }, { timeout: 5_000 }).toBeLessThanOrEqual(2);
    expect(pageErrors).toEqual([]);
});
