import { defineConfig } from "@playwright/test";

/**
 * 前端 E2E 最小冒烟配置：
 * - 默认连接已启动的前端（Vite dev/preview 或后端静态产物）与真实后端；
 * - 失败时保留 trace 与截图，便于定位问题；
 * - 本机没有 Playwright 自带浏览器时，可通过 E2E_BROWSER_CHANNEL=chrome 使用系统 Chrome。
 */
export default defineConfig({
    testDir: "./e2e",
    // 忽略 macOS AppleDouble 文件，避免被当作测试用例解析。
    testIgnore: ["**/._*"],
    timeout: 60_000,
    retries: 0,
    fullyParallel: false,
    // 本地系统 Chrome 在 5 worker 并发下会因 CPU 抢占出现交互/滚动断言偶发超时；限制默认并发保持隔离回归稳定。
    workers: process.env.E2E_WORKERS ? Number(process.env.E2E_WORKERS) : 2,
    reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : [["list"]],
    use: {
        baseURL: process.env.E2E_BASE_URL || "http://127.0.0.1:3000",
        channel: (process.env.E2E_BROWSER_CHANNEL as "chrome" | undefined) || undefined,
        headless: true,
        trace: "retain-on-failure",
        screenshot: "only-on-failure",
    },
    // 未显式提供 E2E_BASE_URL 时自动拉起本地 Vite 服务；已有同端口服务时复用，便于本地与 CI 一致执行。
    webServer: process.env.E2E_BASE_URL
        ? undefined
        : {
              command: "bun run dev",
              url: "http://127.0.0.1:3000",
              reuseExistingServer: true,
              timeout: 120_000,
          },
});
