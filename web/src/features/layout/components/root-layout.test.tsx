// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, act } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";

vi.mock("./app-providers", () => ({
    AppProviders: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

import { RootLayout } from "./root-layout";
import { CHUNK_RELOAD_COOLDOWN_MS, claimChunkReloadAttempt } from "@/shared/lib/chunk-error";

describe("RootLayout chunk 冷却窗清理回归", () => {
    beforeEach(() => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date("2026-01-01T00:00:00.000Z"));
        sessionStorage.clear();
    });

    afterEach(() => {
        vi.useRealTimers();
    });

    it("同路径挂载首帧绝不立即清除 chunk 重载标记，仅在度过 30 秒冷却窗后才清理", () => {
        expect(claimChunkReloadAttempt("/canvas/c1?v=1", sessionStorage, Date.now())).toBe(true);

        const router = createMemoryRouter(
            [
                {
                    element: <RootLayout />,
                    children: [{ path: "/canvas/:id", element: <div>canvas-ok</div> }],
                },
            ],
            { initialEntries: ["/canvas/c1?v=1"] },
        );

        render(<RouterProvider router={router} />);

        // 挂载首帧与冷却期内（10 秒）再次发生 chunk 错误必须被拦住，防止死循环刷新。
        expect(claimChunkReloadAttempt("/canvas/c1?v=1", sessionStorage, Date.now())).toBe(false);
        act(() => {
            vi.advanceTimersByTime(10_000);
        });
        expect(claimChunkReloadAttempt("/canvas/c1?v=1", sessionStorage, Date.now())).toBe(false);

        // 路由稳定挂载超过 30 秒冷却窗后才清理标记，允许后续新版本发版再次自动恢复。
        act(() => {
            vi.advanceTimersByTime(CHUNK_RELOAD_COOLDOWN_MS - 10_000);
        });
        expect(sessionStorage.getItem("mfncanvas:chunk-reload-path")).toBeNull();
        expect(claimChunkReloadAttempt("/canvas/c1?v=1", sessionStorage, Date.now())).toBe(true);
    });
});
