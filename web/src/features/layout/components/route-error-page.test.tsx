import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const routeState = vi.hoisted(() => ({ error: null as unknown }));
vi.mock("react-router", () => ({
    isRouteErrorResponse: () => false,
    useRouteError: () => routeState.error,
}));

import { RouteErrorPage, claimChunkReloadAttempt, isChunkLoadError } from "./route-error-page";

describe("RouteErrorPage 错误边界", () => {
    beforeEach(() => {
        routeState.error = null;
        sessionStorage.clear();
    });

    it("普通渲染错误展示页面加载失败与刷新入口", () => {
        routeState.error = new Error("渲染异常");
        render(<RouteErrorPage />);
        expect(screen.getByRole("heading", { name: "页面加载失败" })).toBeInTheDocument();
        expect(screen.getByText("渲染异常")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "刷新页面" })).toBeInTheDocument();
    });

    it("chunk 加载失败同一路径只允许一次自动重载", () => {
        const store = new Map<string, string>();
        const storage = {
            getItem: (key: string) => store.get(key) ?? null,
            setItem: (key: string, value: string) => {
                store.set(key, value);
            },
        };
        expect(isChunkLoadError(new Error("Failed to fetch dynamically imported module: /assets/chunk.js"))).toBe(true);
        expect(isChunkLoadError(new Error("普通错误"))).toBe(false);
        expect(claimChunkReloadAttempt("/canvas/c1", storage)).toBe(true);
        // 重复失败不再触发重载，避免无限刷新。
        expect(claimChunkReloadAttempt("/canvas/c1", storage)).toBe(false);
        expect(claimChunkReloadAttempt("/canvas/c2", storage)).toBe(true);
    });

    it("自动重载已尝试过时展示普通错误页而不再次触发刷新", () => {
        routeState.error = new Error("Loading chunk 42 failed.");
        sessionStorage.setItem("mfncanvas:chunk-reload-path", `${window.location.pathname}${window.location.search}`);
        render(<RouteErrorPage />);
        expect(screen.getByRole("heading", { name: "页面加载失败" })).toBeInTheDocument();
    });
});
