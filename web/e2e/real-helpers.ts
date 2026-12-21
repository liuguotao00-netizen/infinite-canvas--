import { expect, type BrowserContext, type Page } from "@playwright/test";

/** 真实后端默认管理员账号；本地/CI 可通过 E2E_USER / E2E_PASS 覆盖。 */
export const e2eUsername = process.env.E2E_USER || "admin";
export const e2ePassword = process.env.E2E_PASS || "E2e-Strong-Pass-2026";

export const adminUserSaveKeys = ["id", "username", "phone", "role", "status", "userGroup", "password"] as const;

export type CapturedApiRequest = {
    method: string;
    path: string;
    search: string;
    postData: string | null;
};

/** 只监听真实 /api 请求，不安装 route mock。 */
export function collectApiRequests(page: Page): CapturedApiRequest[] {
    const requests: CapturedApiRequest[] = [];
    page.on("request", (request) => {
        const url = new URL(request.url());
        if (!url.pathname.startsWith("/api/")) return;
        requests.push({
            method: request.method(),
            path: url.pathname,
            search: url.search,
            postData: request.postData(),
        });
    });
    return requests;
}

export function collectPageErrors(page: Page): string[] {
    const pageErrors: string[] = [];
    page.on("pageerror", (error) => pageErrors.push(String(error.message || error)));
    return pageErrors;
}

export async function loginWithPassword(page: Page, username: string, password: string, redirect?: string) {
    await page.goto(redirect ? `/login?redirect=${encodeURIComponent(redirect)}` : "/login", { waitUntil: "domcontentloaded" });
    await expect(page.getByPlaceholder("注册时填写的昵称")).toBeVisible({ timeout: 15_000 });
    await page.getByPlaceholder("注册时填写的昵称").fill(username);
    await page.getByPlaceholder("请输入密码").fill(password);
    await page.getByText("我已阅读并同意").click();
    // Ant Design 登录页有持续背景动画，直接 DOM click 避免等待元素动画稳定导致超时。
    await page.locator('button[type="submit"]').first().evaluate((element) => (element as HTMLButtonElement).click());
    await expect(page).not.toHaveURL(/\/login(?:\?|$)/, { timeout: 20_000 });
}

export async function loginAsAdmin(page: Page, redirect = "/admin") {
    await loginWithPassword(page, e2eUsername, e2ePassword, redirect);
    await expect(page).toHaveURL(/\/admin(?:\?|$|\/)/, { timeout: 20_000 });
}

/** 从页面同源 fetch，自动带 Cookie 与 Origin，满足 CSRF。 */
export async function pageApiJson(page: Page, path: string, init?: { method?: string; body?: unknown }) {
    return page.evaluate(
        async ({ path, method, body }) => {
            const response = await fetch(path, {
                method: method || "GET",
                credentials: "include",
                headers: body === undefined ? undefined : { "Content-Type": "application/json" },
                body: body === undefined ? undefined : JSON.stringify(body),
            });
            const json = (await response.json()) as Record<string, unknown>;
            return { status: response.status, json };
        },
        { path, method: init?.method, body: init?.body },
    );
}

export async function assertHttpOnlySessionCookies(page: Page, context: BrowserContext) {
    const cookies = await context.cookies();
    const access = cookies.find((item) => item.name === "mfncanvas_access");
    const refresh = cookies.find((item) => item.name === "mfncanvas_refresh");
    expect(access, "登录后应写入 mfncanvas_access").toBeTruthy();
    expect(refresh, "登录后应写入 mfncanvas_refresh").toBeTruthy();
    expect(access?.httpOnly).toBe(true);
    expect(refresh?.httpOnly).toBe(true);
    expect(access?.value).toBeTruthy();
    expect(refresh?.value).toBeTruthy();

    const visibleCookie = await page.evaluate(() => document.cookie);
    expect(visibleCookie).not.toContain("mfncanvas_access");
    expect(visibleCookie).not.toContain("mfncanvas_refresh");
    expect(visibleCookie).not.toContain(access!.value);
    expect(visibleCookie).not.toContain(refresh!.value);

    const storageDump = await page.evaluate(() => {
        const dump = (store: Storage) => {
            const entries: Record<string, string> = {};
            for (let index = 0; index < store.length; index += 1) {
                const key = store.key(index);
                if (key) entries[key] = store.getItem(key) || "";
            }
            return entries;
        };
        return { local: dump(window.localStorage), session: dump(window.sessionStorage) };
    });
    const serialized = JSON.stringify(storageDump);
    expect(serialized).not.toContain(access!.value);
    expect(serialized).not.toContain(refresh!.value);
    expect(serialized).not.toMatch(/"accessToken"|"refreshToken"|mfncanvas_access|mfncanvas_refresh/);
}

export function isLegacyBillingResolvePath(path: string) {
    return path === "/api/admin/billing-orders/batch-resolve" || /^\/api\/admin\/billing-orders\/[^/]+\/resolve$/.test(path);
}
