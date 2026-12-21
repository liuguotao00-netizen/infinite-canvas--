import { expect, test } from "@playwright/test";

import { collectPageErrors, loginWithPassword, e2ePassword, e2eUsername } from "./real-helpers";

/**
 * 最小冒烟链路：登录 → 首页 → 画布列表 → 管理端日志 → 管理端存储设置。
 * 断言页面可渲染且无未捕获 pageerror，避免仅检查 HTTP 200 漏掉运行时白屏。
 * 真实后端，不安装 fixtures。
 */
test("登录后可访问首页、画布与管理端日志/存储设置", async ({ page }) => {
    const pageErrors = collectPageErrors(page);

    await loginWithPassword(page, e2eUsername, e2ePassword);
    await expect(page.locator("body")).toContainText("没烦恼创作");

    await page.goto("/canvas", { waitUntil: "domcontentloaded" });
    await expect(page.locator("body")).toContainText("新建画布");

    await page.goto("/admin/logs", { waitUntil: "domcontentloaded" });
    await expect(page).toHaveURL(/\/admin\/logs$/);
    await expect(page.locator("body")).toContainText("日志");

    await page.goto("/admin/storage-settings", { waitUntil: "domcontentloaded" });
    await expect(page).toHaveURL(/\/admin\/storage-settings$/);
    await expect(page.locator("body")).toContainText("存储");

    expect(pageErrors).toEqual([]);
});
