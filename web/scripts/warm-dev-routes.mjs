#!/usr/bin/env node
/**
 * Pre-hit Next.js dev routes so Turbopack/Webpack compiles them before you click around.
 *
 * Usage (separate terminal, after `npm run dev` shows Ready):
 *   npm run warm:dev
 *   npm run warm:dev -- --admin-only
 *   DEV_WARM_BASE=http://127.0.0.1:3000 npm run warm:dev
 *
 * Notes:
 * - Auth is client-side (localStorage); curl only warms server compilation of route modules.
 * - First run can take several minutes on a large admin surface; later navigations stay fast until .next is cleared.
 */

const baseUrl = (process.env.DEV_WARM_BASE || "http://127.0.0.1:3000").replace(/\/$/, "");
const waitTimeoutMs = Number(process.env.DEV_WARM_WAIT_MS || 120_000);
const perRequestTimeoutMs = Number(process.env.DEV_WARM_REQUEST_MS || 600_000);
const concurrency = Math.max(1, Number(process.env.DEV_WARM_CONCURRENCY || 2));
const adminOnly = process.argv.includes("--admin-only");
const includeUser = process.argv.includes("--user") || !adminOnly;

/** Keep in sync with admin layout menu paths. */
const adminPaths = [
    "/admin",
    "/admin/ai-logs",
    "/admin/security-logs",
    "/admin/sms-logs",
    "/admin/users",
    "/admin/user-groups",
    "/admin/announcements",
    "/admin/home-banners",
    "/admin/credit-operations",
    "/admin/payments",
    "/admin/redeem-codes",
    "/admin/credit-logs",
    "/admin/storage-settings",
    "/admin/user-storage",
    "/admin/storage-resources",
    "/admin/runtime-policy",
    "/admin/offload-jobs",
    "/admin/channels",
    "/admin/models",
    "/admin/logical-models",
    "/admin/plugins",
    "/admin/request-protocols",
    "/admin/public",
    "/admin/prompts",
    "/admin/skills",
    "/admin/workflows",
    "/admin/assets",
    "/admin/settings",
    "/admin/features",
    "/admin/settings",
    "/admin/audit-events",
];

const userPaths = ["/", "/login", "/canvas", "/assets", "/plugins", "/prompts"];

const paths = [...(includeUser ? userPaths : []), ...adminPaths];

async function waitForDevServer() {
    const started = Date.now();
    while (Date.now() - started < waitTimeoutMs) {
        try {
            const res = await fetch(`${baseUrl}/`, {
                signal: AbortSignal.timeout(5_000),
                redirect: "manual",
            });
            if (res.status > 0) {
                console.log(`Dev server reachable at ${baseUrl} (status ${res.status})`);
                return;
            }
        } catch {
            // not ready
        }
        await new Promise((r) => setTimeout(r, 1_000));
    }
    throw new Error(`Timed out after ${waitTimeoutMs}ms waiting for ${baseUrl}`);
}

async function warmPath(path) {
    const url = `${baseUrl}${path}`;
    const started = performance.now();
    try {
        const res = await fetch(url, {
            signal: AbortSignal.timeout(perRequestTimeoutMs),
            redirect: "manual",
            headers: { Accept: "text/html" },
        });
        await res.arrayBuffer();
        const ms = Math.round(performance.now() - started);
        console.log(`  OK ${path}  ${res.status}  ${(ms / 1000).toFixed(1)}s`);
        return { path, ok: true, status: res.status, ms };
    } catch (error) {
        const ms = Math.round(performance.now() - started);
        const message = error instanceof Error ? error.message : String(error);
        console.log(`  FAIL ${path}  ${(ms / 1000).toFixed(1)}s  ${message}`);
        return { path, ok: false, ms, message };
    }
}

async function runPool(items, worker) {
    const results = [];
    let index = 0;
    async function loop() {
        while (index < items.length) {
            const i = index++;
            results[i] = await worker(items[i]);
        }
    }
    await Promise.all(Array.from({ length: concurrency }, () => loop()));
    return results;
}

async function main() {
    console.log(`Warming ${paths.length} routes at ${baseUrl} (concurrency ${concurrency})…`);
    await waitForDevServer();
    const started = performance.now();
    const results = await runPool(paths, warmPath);
    const failed = results.filter((r) => !r.ok);
    const totalSec = ((performance.now() - started) / 1000).toFixed(1);
    console.log(`Done in ${totalSec}s — ${results.length - failed.length}/${results.length} succeeded.`);
    if (failed.length) {
        console.log("Failed paths:", failed.map((f) => f.path).join(", "));
        process.exitCode = 1;
    }
}

main().catch((error) => {
    console.error(error);
    process.exit(1);
});