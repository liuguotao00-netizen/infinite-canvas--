import assert from "node:assert/strict";
import { Suspense, lazy } from "react";
import { render, screen } from "@testing-library/react";
import { createMemoryRouter, Outlet, RouterProvider } from "react-router";
import { test, vi } from "vitest";

import { ErrorBoundary } from "@/shared/components/ui/error-boundary";
import { isChunkLoadError } from "@/shared/lib/chunk-error";
import { RouteErrorPage } from "./route-error-page";

test("ErrorBoundary 只捕获渲染错误", () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => undefined);
    const Broken = () => {
        throw new Error("渲染异常");
    };
    render(
        <ErrorBoundary>
            <Broken />
        </ErrorBoundary>,
    );
    assert.ok(screen.getByText("页面暂时无法显示"));
    assert.ok(screen.getByText("渲染异常"));
    consoleError.mockRestore();
});

test("chunk 加载失败交给路由 errorElement 重载逻辑，不被内层 ErrorBoundary 吞掉", async () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => undefined);
    let rejectLazy: (error: Error) => void = () => undefined;
    const LazyBroken = lazy(
        () =>
            new Promise<{ default: () => null }>((_, reject) => {
                rejectLazy = reject;
            }),
    );
    const router = createMemoryRouter(
        [
            {
                element: (
                    <ErrorBoundary>
                        <Suspense fallback={<div>loading</div>}>
                            <Outlet />
                        </Suspense>
                    </ErrorBoundary>
                ),
                errorElement: <RouteErrorPage />,
                children: [
                    {
                        path: "/",
                        element: (
                            <Suspense fallback={<div>loading</div>}>
                                <LazyBroken />
                            </Suspense>
                        ),
                    },
                ],
            },
        ],
        { initialEntries: ["/"] },
    );
    // 先占用本路径唯一一次自动刷新，再验证刷新后仍失败时的稳定错误页。
    const { claimChunkReloadAttempt } = await import("@/shared/lib/chunk-error");
    const key = window.location.pathname + window.location.search;
    assert.equal(claimChunkReloadAttempt(key), true);
    assert.equal(claimChunkReloadAttempt(key), false);
    render(<RouterProvider router={router} />);
    rejectLazy(new TypeError("Failed to fetch dynamically imported module: /assets/broken.js"));
    assert.ok(await screen.findByRole("heading", { name: "页面加载失败" }));
    assert.ok(screen.getByText(/Failed to fetch dynamically imported module/));
    assert.equal(isChunkLoadError(new Error("Loading chunk 9 failed.")), true);
    consoleError.mockRestore();
});
