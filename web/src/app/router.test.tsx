import assert from "node:assert/strict";
import { test, vi } from "vitest";

vi.mock("@/features/layout", () => ({ RootLayout: () => null, RouteErrorPage: () => null }));

import { router } from "./router";
import { isChunkLoadError } from "@/features/layout/components/route-error-page";

type RouteNode = {
    path?: string;
    index?: boolean;
    children?: RouteNode[];
    errorElement?: unknown;
};

function collectPaths(routes: RouteNode[], prefix = ""): string[] {
    const result: string[] = [];
    for (const route of routes) {
        const current = route.path ? (prefix ? `${prefix}/${route.path}` : route.path) : prefix;
        if (route.index) result.push(current || "/");
        if (route.path) result.push(current);
        if (route.children) result.push(...collectPaths(route.children, current));
    }
    return result;
}

test("路由不包含团队入口与被合并的管理端旧日志/财务路由", () => {
    const paths = collectPaths(router.routes as RouteNode[]);

    assert.equal(paths.some((path) => path.includes("team")), false);
    assert.equal(paths.includes("admin/ai-logs"), false);
    assert.equal(paths.includes("admin/sms-logs"), false);
    assert.equal(paths.includes("admin/finance-kpi"), false);
    // 日志已合并为统一入口，存储设置保留独立路由。
    assert.ok(paths.includes("admin/logs"));
    assert.ok(paths.includes("admin/storage-settings"));
    assert.ok(paths.includes("admin/agent/tools"));
    assert.ok(paths.includes("admin/agent/skills"));
    assert.ok(paths.includes("admin/agent/memory"));
    assert.ok(paths.includes("admin/agent/knowledge"));
    assert.equal(paths.includes("admin/skills"), false);
    // 独立个人中心嵌套路由
    assert.ok(paths.includes("account"));
    assert.ok(paths.includes("account/security"));
    assert.ok(paths.includes("account/billing"));
    assert.ok(paths.includes("account/preferences"));
    assert.ok(paths.includes("account/memory"));
    assert.ok(paths.includes("account/version"));
    assert.ok(paths.includes("*"));
});

test("根路由配置了错误边界", () => {
    assert.ok(router.routes[0]?.errorElement);
});


test("识别动态 import chunk 加载失败用于自动恢复", () => {
    assert.equal(isChunkLoadError(new Error("Failed to fetch dynamically imported module: https://example.com/a.js")), true);
    assert.equal(isChunkLoadError(new Error("error loading dynamically imported module")), true);
    assert.equal(isChunkLoadError(new Error("Loading chunk 42 failed.")), true);
    assert.equal(isChunkLoadError(new Error("普通渲染错误")), false);
});
