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

test("已完成画布操作不再固定占用输入区上方，撤销入口保留在对应工具行", async ({ page }) => {
    const fixture = await installE2EFixture(page);
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    let conversationId = "";
    let undone = false;
    const decideRequests: Array<Record<string, unknown>> = [];
    const action = () => ({
        intent: {
            projectId: "canvas-e2e", conversationId, runtime: "api", runId: "run-undo", callId: "call-undo",
            tool: "update_node", stage: "canvas", version: 1, digest: "digest-undo", revision: 3,
            command: JSON.stringify({ operations: [{ type: "patch_node", id: "node-a", patch: { title: "新标题" } }] }),
        },
        approval: { approvalId: "ap-undo", state: "approved", expiresAt: "2030-01-01T00:00:00Z" },
        attempt: { state: undone ? "undone" : "completed" },
    });
    await page.route("**/api/v1/agent/work?*", (route) => {
        const url = new URL(route.request().url());
        conversationId = url.searchParams.get("conversationId") || conversationId;
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data: { version: 3 } }) });
    });
    await page.route("**/api/v1/agent/actions?*", (route) => {
        const url = new URL(route.request().url());
        conversationId = url.searchParams.get("conversationId") || conversationId;
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data: [action()] }) });
    });
    await page.route("**/api/v1/agent/actions/decide", (route) => {
        decideRequests.push(route.request().postDataJSON() as Record<string, unknown>);
        undone = true;
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ code: 0, msg: "ok", data: action() }) });
    });

    await loginAs(page, "tester");
    const now = "2026-12-20T00:00:00Z";
    // 通过夹具注入一条已完成画布修改的助手消息，再打开面板。
    fixture.project.activeChatId = "session-undo";
    fixture.project.chatSessions = [{
        id: "session-undo", provider: "api", uiSchema: 2, title: "撤销测试", createdAt: now, updatedAt: now,
        messages: [
            { id: "u-undo", role: "user", text: "把标题改成新标题", status: "success" },
            { id: "a-undo", role: "assistant", text: "已修改标题", status: "success", runId: "run-undo", activityTimeline: [{ kind: "tool", id: "tool-call-undo", callId: "call-undo" }], toolEvents: [{ id: "call-undo", name: "update_node", status: "completed", outcome: "completed", summary: "标题已更新", nodeId: "node-a", approvalId: "ap-undo" }] },
        ],
    }];
    await page.goto("/canvas/canvas-e2e", { waitUntil: "domcontentloaded" });
    const openAgent = page.getByRole("button", { name: "Agent", exact: true });
    await openAgent.waitFor({ state: "visible", timeout: 15_000 }).catch(() => undefined);
    if (await openAgent.isVisible().catch(() => false)) await openAgent.click();
    await expect(page.getByText("已修改标题")).toBeVisible({ timeout: 15_000 });
    // 固定交互区为空，不再固定显示“已完成的画布操作”卡片。
    await expect(page.locator("[data-canvas-interaction-host]")).toHaveCount(0);
    await page.locator('[data-slot="run-activity"] [data-slot="collapsible-trigger"]').first().click();
    const tool = page.locator('[data-slot="tool-call"]');
    await tool.getByRole("button", { name: /更新节点/ }).click();
    await expect(tool.getByText(/已批准/)).toBeVisible();
    const undoButton = tool.getByRole("button", { name: "撤销此次画布修改" });
    await expect(undoButton).toBeVisible();
    await undoButton.click();
    await expect.poll(() => decideRequests.length).toBe(1);
    expect(decideRequests[0]).toMatchObject({ approvalId: "ap-undo", decision: "undo", idempotencyKey: "ap-undo:undo", projectId: "canvas-e2e" });
    await expect(undoButton).toHaveCount(0, { timeout: 10_000 });
    await expect(page.locator("[data-canvas-interaction-host]")).toHaveCount(0);
    expect(pageErrors).toEqual([]);
});
